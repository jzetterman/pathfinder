// pf adds this file. `pf apply` updates it, unless you change it: then it is yours.
//
// Pi has no settings for hooks, so this extension calls the hooks of pf. A hook that fails never stops
// your work. These hooks prevent accidents. They are not a security boundary.
import { spawn } from "node:child_process";
import { homedir } from "node:os";
import { join } from "node:path";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

const program = join(homedir(), ".local/bin/pf");

type Answer = { code: number | null; out: string; err: string };

// run starts one hook. code is null when it did not start, or did not end by itself.
function run(hook: string, seconds: number, event: object, signal?: AbortSignal): Promise<Answer> {
  return new Promise((resolve) => {
    let out = "";
    let err = "";
    try { // an error here would block the call
      const child = spawn(program, ["hook", hook, "--agent", "pi"], { stdio: "pipe" });
      const stop = () => child.kill(); // pf then stops the check that it runs
      const timer = setTimeout(() => {
        stop();
        done(null, `${hook} took longer than ${seconds} seconds`);
      }, seconds * 1000);
      const done = (code: number | null, why = "") => { // only the first one counts
        clearTimeout(timer);
        signal?.removeEventListener("abort", stop);
        resolve({ code, out, err: (why || err).trim() });
      };
      child.stdout.setEncoding("utf8").on("data", (data) => (out += data));
      child.stderr.setEncoding("utf8").on("data", (data) => (err += data));
      child.on("error", (error) => done(null, String(error)));
      child.on("close", (code) => done(code));
      child.stdin.on("error", () => {}); // it can end before it has read the event
      child.stdin.end(JSON.stringify(event));
      signal?.addEventListener("abort", stop);
      if (signal?.aborted) stop();
    } catch (error) {
      resolve({ code: null, out, err: String(error) });
    }
  });
}

export default function (pi: ExtensionAPI) {
  const told = new Set<string>();

  function tell(ctx: ExtensionContext, text: string, level: "info" | "warning") {
    if (ctx.hasUI) ctx.ui.notify(text, level);
    else console.error(text);
  }

  // call runs a hook, and shows the user what that has to say. It gives the text for the agent, and
  // whether the hook says no.
  async function call(hook: string, seconds: number, ctx: ExtensionContext, event: object) {
    const signal = ctx.signal;
    const session = { session_id: ctx.sessionManager.getSessionId(), cwd: ctx.cwd };
    const answer = await run(hook, seconds, { ...session, ...event }, signal);
    if (answer.code === 2) return { no: true, text: answer.err || "pathfinder says no" };
    if (answer.code !== 0 && !signal?.aborted) {
      const why = answer.code === null ? `pathfinder: a hook did not run: ${answer.err}` : answer.err;
      if (why && !told.has(why)) tell(ctx, why, "warning"); // once, since this can be each call
      told.add(why);
    }
    let text = "";
    try {
      const out = JSON.parse(answer.out || "{}");
      if (out.systemMessage) tell(ctx, out.systemMessage, "info");
      text = out.hookSpecificOutput?.additionalContext ?? "";
    } catch {}
    return { no: false, text };
  }

  pi.on("session_start", async (_event, ctx) => {
    await call("session-start", 30, ctx, {});
  });

  pi.on("before_agent_start", async (event, ctx) => {
    await call("turn-start", 30, ctx, { prompt: event.prompt });
  });

  pi.on("tool_call", async (event, ctx) => {
    const { no, text } = await call("guard", 10, ctx, { tool_name: event.toolName, tool_input: event.input });
    if (no) return { block: true, reason: text };
  });

  pi.on("tool_result", async (event, ctx) => {
    const edits = event.toolName === "edit" || event.toolName === "write";
    if (event.isError || (!edits && event.toolName !== "bash")) return;
    const input = { tool_name: event.toolName, tool_input: event.input };
    const { text } = edits ? await call("post-edit", 90, ctx, input) : await call("post-merge", 300, ctx, input);
    if (!text) return;
    return { content: [...event.content, { type: "text", text }], structuredContent: event.structuredContent };
  });

  let checked = false; // since the last turn. The hook counts how often it says no, so it runs once

  async function check(event: { outcome: string; entries: any[] }, ctx: ExtensionContext) {
    checked = true;
    if (event.outcome !== "completed") return;
    if (ctx.hasUI) ctx.ui.setStatus("pathfinder", "pathfinder: run bin/check");
    const { no, text } = await call("stop", 600, ctx, {});
    if (ctx.hasUI) ctx.ui.setStatus("pathfinder", undefined);
    if (!no || ctx.signal?.aborted) return;
    const message = { type: "custom_message" as const, customType: "pathfinder", content: text, display: true };
    return { entries: [...event.entries, message], continue: true };
  }

  // An answer without tool calls ends the work. Here, Esc can still stop the check.
  pi.on("turn_end", async (event, ctx) => {
    checked = false;
    if (event.toolResults.length === 0) return check(event, ctx);
  });

  // A tool can end the work too.
  pi.on("agent_before_settle", async (event, ctx) => {
    if (!checked) return check(event, ctx);
  });
}
