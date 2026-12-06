# agent-desk

A channel from coding agents to the person running them.

When several agents work at once, their questions and reports end up buried in
transcripts, between tool calls, or in a subagent's output that nobody opens.
`agent-desk` gives agents one place to write what is meant for the user,
and gives the user one place to read it and answer.

- **Questions** are filed with their context, options and recommendation.
  They stay on an open list until answered, and the answer is typed back into
  the session that asked.
- **Slots** hold what is true now (an agent's status, a coordinator's velocity, anything
  you want pinned in view) as short named boxes in a tree of project, run and agent.
  Writing a slot replaces it, so the board never accumulates history.
- **Read marks** hide what you have seen. A slot that changes comes back.
- **Attachments**: an agent can show a plot or a screenshot, or leave a voice
  note, with a caption. The desk deletes the copy a month after you read the
  item, unless you pin it.
- Everything is an immutable event in one SQLite file, so nothing is lost.
- **Several machines**: each keeps its own desk and works alone when the
  others are away; their desk servers sync over HTTPS within seconds, through
  a hub or between peers, and `agent-desk host` makes a machine host its own
  dashboard ([docs/usage.md](docs/usage.md), "Several machines").

## Try it

    go install github.com/NightMachinery/agent-desk@latest

    agent-desk join rerun-nov/coord
    agent-desk ask --blocked --title 'Which split for the rerun?' <<'Q'
    ...context, options, recommendation...
    Q
    agent-desk set status 'Seeds 3/5 done. ETA 14:00.'
    agent-desk show
    agent-desk serve      # the dashboard, at http://127.0.0.1:7740/

Agents learn the rules (who writes, how to ask, slot discipline) from the
skill in [skills/agent-desk](skills/agent-desk/SKILL.md). Link or copy that
directory into your agents' skills directory, such as `~/.claude/skills/` or
`~/.agents/skills/`.

Built so far: the store, the agent and user commands, the terminal inbox,
rendered org files, notifications on the desktop and the phone (taken back
once you have read the item; the installed dashboard gets Web Push for
blocked questions and [agents stopped by an error](docs/usage.md#agents-stopped-by-an-error), such as a logged-out
account, with no extra service), deliverables' files sent to your Telegram
chat by a bot ([telegram.toml](docs/usage.md#send-to-telegram); an APK can go
as soon as it is filed), answer delivery and merging stores (by file or
over ssh), done reports filed when a session ends, the agent skill, and a web
dashboard (`agent-desk serve`) that is also usable entirely from the
keyboard. In Emacs, [emacs/agent-desk.el](emacs/agent-desk.el) answers,
marks and pins items from the rendered org files. A [Paseo plugin](paseo-plugin/OVERVIEW.md)
shows what waits on you inside Paseo, and is one command to disable. Agents that ran out of quota can get a
[care-taker](docs/usage.md#care-takers): one agent that covers their urgent and routine work until their quota
returns, then hands each its role back with a log of what it did. From the desk you can message any agent; the message reaches its
session (steered into the running turn, or queued until it ends), and the
agent's response comes back to the desk as part of the conversation. The
dashboard queues sends and retries delivery in the background. When
agent-quotas is available, the desk shows local Paseo agents'
[prompt cache policies](docs/usage.md#paseo-prompt-cache) and warns before
sending to a large context whose cache has probably expired.
An agent that needs a password asks for it on the desk; it goes into the
Keychain of the agent's machine, and the agent uses it through a command
without ever seeing it ([secrets](docs/usage.md#secrets)).
Settings (`agent-desk pref`, or the dashboard) choose how messages are
delivered and where you are notified, per project, run or agent.

- [docs/usage.md](docs/usage.md): how to use it.
- [docs/keyboard.md](docs/keyboard.md): driving the dashboard from the
  keyboard, evil-style (`SPC` leader, which-key, `M-x`, link hints).
- [docs/dashboard.md](docs/dashboard.md): changing the web dashboard.
- Reproduce the CLI, send queue and phone dashboard benchmarks in the
  [performance report](docs/performance.md).
- [docs/spec.md](docs/spec.md): the full design and the build order.

## License

MIT

The dashboard can also record and transcribe voice messages. See [Voice transcription](docs/usage.md#dashboard-voice-transcription).
