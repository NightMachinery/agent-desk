---
name: nohistory
description: Erase the current session, and every agent it started, from this machine once it ends - the desk, Paseo, the Claude Code, Codex or agy transcripts and prompt history, long-run-handoff run folders, and the lines naming it in shared logs - into a recycle bin that empties itself after a week, or for good with --perma. Use only when the user types /nohistory (or $nohistory) or explicitly asks to leave no trace of this session.
---

# /nohistory

The user wants nothing of this session to remain. `agent-desk forget` does
the work. A session cannot erase itself while it runs, because its harness
keeps writing the transcript. So the command queues the erase, and the
desk carries it out a minute or two after this session stops.

## What to do

1. Run `agent-desk forget --dry-run` and read what it would take. Check
   that the agents it lists are this session and the ones it started.
2. Reply to the user in a few lines: how many agents, desk events and
   files go, which run folders it keeps and why, and that it is a **bin
   for `bin.days` (7) days** unless they asked for `--perma`.
3. As your **last action**, run `agent-desk forget`, adding `--perma` only
   if the user's own message had it. Then stop: end the turn with one
   short sentence. Do not write to the desk again (no `tell`, no `done`, no
   task updates, no status), start nothing, and send no message to another
   agent. Everything up to the session's end is erased anyway.

Arguments the user may give:

- `--perma`: pass it on. Without it, everything waits in the bin.
- A session or Paseo id: an agent may forget only itself, so do not run
  it. Give the user the command for their terminal instead:
  `agent-desk forget <id> --dry-run`, then `agent-desk forget <id>`.

## What it erases, and what it cannot

On this machine: the desk events this session and its agents filed (and
everything at nodes only they held), their Paseo agents, Claude Code,
Codex and agy transcripts, subagents and file history, their lines in the prompt
history and in Paseo's, agent-quotas' and the desk's logs, their
auto-continue and care state, and the long-run-handoff run folders of runs
no other agent still works in. The desk's record of the erase names
nothing, so the other Mac drops the same desk events without learning what
they were.

Out of reach, so say so if the user asks: copies the model providers keep
on their servers, commits and pushes, files the session edited, memory
files, backups, and the other Mac's own files if part of the work ran
there.

The user restores it with `agent-desk bin restore <id>` (the id that
`agent-desk bin` lists as "a forgotten session"), or empties the bin
sooner with `agent-desk bin purge <id>`.

If `agent-desk` is missing, say that /nohistory needs it, and do nothing
else.
