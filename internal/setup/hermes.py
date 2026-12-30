"""pf adds this plugin. `pf apply` updates it, unless you change it: then it is yours.

Hermes has no settings for hooks that need no approval, so this plugin calls the hooks of pf. A hook that
fails never stops your work. These hooks prevent accidents. They are not a security boundary.
"""
import json
import logging
import os
import re
import subprocess
import threading

PROGRAM = os.path.expanduser('~/.local/bin/pf')
SOUL = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', '..', 'SOUL.md')
LIMIT = 27  # seconds: Hermes gives up on a plugin after 30, and the guard may not get that far
EDITS = ('write_file', 'patch')

logger = logging.getLogger(__name__)
lock = threading.Lock()
news = {}  # by session: what the user should hear, since a plugin cannot show a message
told = set()


def folder(task):
    """The folder of the session. It runs in a background service with a folder of its own, so ask Hermes. Both
    lookups are internal to Hermes, and can be gone in another version."""
    try:
        import tools.terminal_tool as terminal
    except Exception:
        terminal = None
    for look in (lambda: terminal.tool_session_cwd(task),         # where its last command left it
                 lambda: terminal._get_env_config().get('cwd')):  # where it started
        try:
            cwd = look()
        except Exception:
            continue
        if isinstance(cwd, str) and os.path.isabs(cwd):
            return cwd
    return os.getcwd()


def tell(session, text, once=False):
    with lock:
        if once and text in told:
            return
        told.add(text)
        news.setdefault(session, []).append(text)
    logger.warning('%s', text)


def call(hook, seconds, session, task, **event):
    """Run one hook. It gives the text for the agent, and whether the hook says no. It raises nothing, since
    Hermes blocks a call when its check raises."""
    try:
        event.update(session_id=session or '', cwd=folder(task))
        child = subprocess.Popen([PROGRAM, 'hook', hook, '--agent', 'hermes'], text=True, encoding='utf-8', errors='replace',
                                 stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            out, err = child.communicate(json.dumps(event, default=str), timeout=seconds)
        except subprocess.TimeoutExpired:
            if hook == 'post-merge':  # git can take long to fetch, and pf goes on with it
                return 'pathfinder still syncs the default branch after this merge. Look at its state before you build on it.', False
            child.terminate()  # pf then stops the check that it runs
            raise
        if child.returncode == 2:
            return err.strip() or 'pathfinder says no', True
        if child.returncode != 0:
            tell(session, err.strip() or 'pathfinder: %s failed' % hook, once=True)
        answer = json.loads(out or '{}')
        if answer.get('systemMessage'):
            tell(session, answer['systemMessage'])
        return (answer.get('hookSpecificOutput') or {}).get('additionalContext') or '', False
    except Exception as error:
        tell(session, 'pathfinder: a hook did not run: %s' % error, once=True)
        return '', False


def before_tool(tool_name=None, args=None, task_id=None, session_id=None, **_):
    text, no = call('guard', 10, session_id, task_id, tool_name=tool_name, tool_input=args)
    return {'action': 'block', 'message': text} if no else None


def after_tool(tool_name=None, args=None, result=None, task_id=None, session_id=None, status=None, **_):
    if tool_name in EDITS and status != 'error':
        text, _ = call('post-edit', LIMIT, session_id, task_id, tool_name=tool_name, tool_input=args)
    elif tool_name == 'terminal':
        text, _ = call('post-merge', LIMIT, session_id, task_id, tool_name=tool_name, tool_input=args)
    else:
        return None
    if not text or not isinstance(result, str):
        return None
    try:  # Hermes reads in the JSON of a result which files changed, so it has to stay JSON
        return json.dumps({**json.loads(result), 'pathfinder': text}, ensure_ascii=False)
    except (TypeError, ValueError):
        return '%s\n\n%s' % (result, text)


def before_turn(user_message=None, platform=None, is_first_turn=False, task_id=None, session_id=None, **_):
    if platform == 'subagent':  # Hermes gives it no SOUL.md, and its work is checked with that of the agent that started it
        return {'context': rules()}
    if is_first_turn:
        call('session-start', 10, session_id, task_id)
    call('turn-start', 15, session_id, task_id, prompt=user_message if isinstance(user_message, str) else '')
    with lock:
        texts = news.pop(session_id, [])
    if texts:
        return {'context': 'Tell the user this before you go on:\n' + '\n'.join(texts)}
    return None


def rules():
    """The instructions that pf keeps in SOUL.md."""
    try:
        with open(SOUL, encoding='utf-8') as file:
            block = re.search(r'^<!-- pathfinder:begin.*?^<!-- pathfinder:end[^\n]*', file.read(), re.M | re.S)
        return block.group() if block else ''
    except (OSError, ValueError):
        return ''


def before_end(platform=None, task_id=None, session_id=None, **_):
    if platform == 'subagent':
        return None
    text, no = call('stop', LIMIT, session_id, task_id)
    return {'action': 'continue', 'message': text} if no else None


def register(ctx):
    ctx.register_hook('pre_tool_call', before_tool)
    ctx.register_hook('transform_tool_result', after_tool)
    ctx.register_hook('pre_llm_call', before_turn)
    ctx.register_hook('pre_verify', before_end)
