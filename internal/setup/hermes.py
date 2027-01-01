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
EDITS = ('write_file', 'patch')

logger = logging.getLogger(__name__)
lock = threading.Lock()
news = {}  # by session: what the user should hear, since a plugin cannot show a message
told = set()


def place(task):
    """The folder of the session, and whether it is on this machine. A session runs in a background service with a
    folder of its own, so ask Hermes. These lookups are internal to Hermes, and can be gone in another version."""
    recorded, config, backend = None, {}, ''
    try:
        import tools.terminal_tool as terminal
        config = terminal._get_env_config()
        backend = config.get('env_type')
        recorded = terminal.tool_session_cwd(task)  # where its last command left it
        from terminal_backends.workspace_paths import _terminal_env_type_for_task
        backend = _terminal_env_type_for_task(task or 'default')  # a task can have another one than the settings say
    except Exception:
        pass
    here = backend in ('local', '', None)
    for cwd in (recorded, config.get('cwd')):  # the second one is where the session started
        if isinstance(cwd, str) and os.path.isabs(cwd):
            return cwd, here
    return os.getcwd(), here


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
        cwd, here = place(task)
        if not here and hook not in ('guard', 'session-start'):
            return '', False  # the files are in a container or on another machine, and the same path here is another checkout
        if not here and hook == 'session-start':
            cwd = '/'  # so it updates no repo of this machine
        event.update(session_id=session or '', cwd=cwd)
        child = subprocess.Popen([PROGRAM, 'hook', hook, '--agent', 'hermes'], text=True, encoding='utf-8', errors='replace',
                                 stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            out, err = child.communicate(json.dumps(event, default=str), timeout=seconds)
        except subprocess.TimeoutExpired:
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


def around_tool(tool_name=None, args=None, next_call=None, task_id=None, session_id=None, **_):
    """Runs the tool, and adds what a hook says to its result. What another plugin changed in the result stays."""
    result = next_call(args)
    if not isinstance(result, str) or not isinstance(args, dict) or args.get('device') == 'user':  # that is another computer
        return result
    try:
        data = json.loads(result)
    except ValueError:
        data = None
    if isinstance(data, dict) and data.get('error'):  # it failed, or was refused and never ran
        return result
    if tool_name in EDITS:
        text, _ = call('post-edit', 90, session_id, task_id, tool_name=tool_name, tool_input=args)
    elif tool_name == 'terminal':
        text, _ = call('post-merge', 300, session_id, task_id, tool_name=tool_name, tool_input=args)
    else:
        return result
    if not text:
        return result
    if isinstance(data, dict):  # Hermes reads in it which files changed, so it has to stay JSON
        return json.dumps({**data, 'pathfinder': text}, ensure_ascii=False)
    return '%s\n\n%s' % (result, text)


def before_turn(user_message=None, platform=None, is_first_turn=False, task_id=None, session_id=None, **_):
    if platform == 'subagent':  # Hermes gives it no SOUL.md, and its work is checked with that of the agent that started it
        return {'context': rules()}
    if is_first_turn:
        call('session-start', 14, session_id, task_id)  # with turn-start below 30, after which Hermes drops both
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
    text, no = call('stop', 28, session_id, task_id)  # Hermes gives up after 30, and pf after 25
    return {'action': 'continue', 'message': text} if no else None


def register(ctx):
    ctx.register_hook('pre_tool_call', before_tool)
    ctx.register_middleware('tool_execution', around_tool)
    ctx.register_hook('pre_llm_call', before_turn)
    ctx.register_hook('pre_verify', before_end)
