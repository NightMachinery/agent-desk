# Using agent-desk

All example values here are made up.

## Install

    go install github.com/NightMachinery/agent-desk@latest

or, from a clone, `go install .`. The binary lands in `$(go env GOBIN)`, or in
`~/go/bin` when that is unset; make sure that directory is on `PATH` for the
shells your agents run.

The store lives in `${AGENT_DESK_HOME:-~/.agents/desk}`: the database
`desk.db` and the rendered files under `render/`. It must be on a local
filesystem; the tool refuses a network one, because SQLite's WAL mode does not
work there. To combine machines, merge their stores (below).

`agent-desk help` lists every command. `agent-desk <command> --help` prints the
part about one command, with the notes that name it, and runs nothing.

## Words

- **Event**: one immutable row. Everything is an event; nothing is changed or
  deleted, and the database itself refuses `UPDATE` and `DELETE`.
- **Path**: where an event belongs, `project/run/role[/role...]`, such as
  `example-proj/rerun-nov/coord/eval-lead`.
- **Node**: a path prefix: a project, a run, or an agent in a run.
- **Slot**: a named box of current-state text at a node, such as `status`.
  Writing it replaces the text shown; the old text stays as an older event.
- **Display id**: the short id printed by every write, such as `q-7f3a`. The
  letter is the kind (`q` question, `a` answer, `t` notice, `d` done report,
  `b` deliverable, `s` slot text, `l` linked slot, `c` cleared slot, `j` join, `o` leave,
  `r` read mark).
  Commands accept the display id, its part after the dash, any unique prefix of
  that part, or a full id.

## Agent side

Agents learn this part from the skill, [skills/agent-desk](../skills/agent-desk/SKILL.md).

Only coordinators write. A coordinator first joins a node:

    agent-desk join rerun-nov/coord              # first coordinator of a run
    agent-desk join rerun-nov/coord/eval-lead    # nested, under its parent
    agent-desk join rerun-nov/coord --takeover   # replacing a coordinator
    agent-desk takeover <paseo-id|session-id>    # every node a stopped agent held

The project is the repository the working directory is in (`--project` to
override). A node already held by another session refuses `join` unless
`--takeover` is given, and the session it was taken from can no longer write
there. A nested coordinator can only join under a node someone has joined.
`takeover` does that for every node another agent holds on this machine, in
one step: name it by its Paseo id (any session it ran as counts) or its
session id. That is how a replacement inherits a stopped agent's whole role.

A session **holds** every node it joined, until it leaves the node or another
session takes it over. One session can coordinate two unrelated runs this way:

    agent-desk join rerun-nov/coord
    agent-desk join ablation-dec/coord
    agent-desk whoami                       # both, one per line
    agent-desk set status 'x'               # refused: which node?
    agent-desk set status 'seeds 3/5' --node rerun-nov/coord
    agent-desk ask --blocked --title T --node ablation-dec/coord <<'Q' ... Q
    agent-desk done --title 'Ablation finished' --node ablation-dec/coord
    agent-desk leave ablation-dec/coord     # back to one node: no --node needed

While a session holds one node, nothing changes. While it holds several, `ask`,
`tell`, `set`, `clear`, `link`, `done` and `task add` (and `get`,
`show --mine` and `instructions`) refuse without `--node PATH`, listing the
held nodes; there is no default. (`tell --re` and `ask --re` need no `--node`: the message
it responds to names the node.) `--node` takes the full path
(`project/run/role`) or one relative to the project, and only a node the
session holds. `leave` drops a node; a node its holder left is free for
another session to join. Messages and answers to any held node reach the
session.

A session that switched nodes by joining again, before a session could hold
several, now holds all the nodes it still owns. It gets the refusal until it
passes `--node`, or runs `agent-desk leave` on the nodes it has finished with.

A session that never joined and has no parent agent is joined automatically to
`<project>/adhoc/<slug>` on its first write. A session with a parent agent (a
Paseo agent's child, a tmux subagent) is refused: workers report to their
parent, which can give one a node if it should write.

Questions, with the context, options and recommendation on stdin:

    agent-desk ask --blocked --title 'Which split for the rerun?' <<'Q'
    The rerun needs a train/test split.
    A. Reuse the cached split: fast, but it predates the fix.
    B. Regenerate: an hour longer, consistent with the fix.
    I recommend B.
    Q

`--blocked` means the agent stops until answered. `--default 'A: reuse the
cache'` means it continues on that choice unless told otherwise.

**A question each run asks again.** A recurring job (a nightly merge, say)
whose every run files the same question takes `--key K`:

    agent-desk ask --blocked --title 'Merge report: 3 conflicts' --key ypaseo-merge <<'Q' ... Q

The newest question of a key in the project supersedes the older
unanswered ones, whichever node filed them (each run may join a new node).
A superseded question is closed: it leaves Needs you, the counts and the
notifications, and stays readable, marked superseded (the **Superseded →**
pill opens the newer one) and naming the newer one, which links back to it
("Replaces q-ex52"). Nothing is delivered to its session any more: `agent-desk answer` and
messages about it are refused with the newer question's id, and only
`answer --from-chat` (an answer given in chat, never delivered) is
recorded. A question already answered keeps its answer.

What you had started on the dashboard (picks, notes, the answer and message
boxes) moves into the newer question, into whichever of its boxes are
empty: picks by their option's label and notes by their question's text,
so a reworded set still lines up. Nothing you typed into the newer question
is overwritten. What could not move (a pick the newer question has no
option for, a note on a question it dropped, or a box already filled
there) stays on the old question, frozen in place: its options show as
they were, locked, each note copies on a tap, and under "Your unsent
answer" **Copy all** (`SPC b c`) copies the answer as it would have gone
and **Discard** drops it, after which the question can leave the list.
The command prints
what it retired:

    agent-desk: retires q-ex52 (same key ypaseo-merge)

**A revised question.** When you rewrite a question that is still open
(the user's message changed it, say), name the old one with
`--replaces q-ID` (repeat it, or give `q-a,q-b`). The old question is
superseded by the new one exactly as with `--key`: closed, its
notifications taken back, marked superseded, and `answer` and messages to
it refused. Writing "this replaces q-ID" in the body does nothing; only the
flag does. You may replace only your own nodes' questions (a node you took
over counts); another node's is refused. A question already answered keeps
its answer, and the command says so:

    agent-desk ask --blocked --re m-57kd --title 'Plan, revised' --replaces q-krm3 <<'Q' ... Q
    agent-desk: replaces q-krm3

**Several decisions at once.** `--choices FILE` adds multiple-choice
questions, as many as needed (up to 30), each with 2 to 12 options:

    {"questions": [
      {"text": "Which split?", "options": ["Reuse the cached split",
        {"key": "B", "label": "Regenerate", "detail": "an hour longer"}],
       "recommended": "B"},
      {"text": "Which seeds rerun?", "options": ["1-3", "4-5", "all"], "multi": true}]}

An option is a label or `{key, label, detail}`; keys default to A, B, C.
`multi` lets the user pick several. For each question the dashboard shows the
options and one text field: a note on the pick, or the user's own answer when
nothing is picked; clicking a pick again unpicks it. ⌘/Ctrl+Enter in a
question (after clicking an option, or in its text field) moves to the next
question still unanswered, coming back round to any you skipped, and sends
the answer once no other is open. Below them, one message box takes
anything that is not about a single question, and sends it with the picks. The answer arrives as text, one line per question (unanswered ones say so), then the general message if any:

    1. B: Regenerate. Note: keep the old cache
    2. Other: only seed 7
    3. (no answer)

    And rerun the sync tonight.

**Options beside their context.** A line `[[choice N]]` on its own in the
body places question N there, so the user reads one question's context and
picks right after it:

    The cached split predates the leakage fix.
    [[choice 1]]
    Seeds 4 and 5 drew the bad shard.
    [[choice 2]]

Questions without a marker follow the message as before. A marker inside a
code fence, naming no question, or naming one already placed stays text.
When the question sits in a conversation, its options show under its own
message, not after later ones; the answer box stays at the bottom, with
**Back to the options** (`g q`) while none is on screen. Where the options
are not shown beside it (the org files, `agent-desk show`, an answered
question), a marker reads "→ Question N: its text".

**Edits inside the options.** An option's label and detail are literal text,
so paths and globs show as written. `"markdown": true` on a question, or
beside `"questions"` for all of them, renders its options as Markdown
instead, so the user reads an edit right beside its radio button:

    {"markdown": true, "questions": [
      {"text": "Which first sentence?", "options": [
        {"label": "Keep it", "detail": "We ran it on five seeds."},
        {"label": "Tighten it", "detail": "We ran it on ~~five~~ **six** seeds**,** twice."}]}]}

- `~~cut~~` shows struck and grey, `**added**` bold; what has no marks is
  unchanged. *Emphasis*, `code`, links, lists and paragraphs work in a
  detail. A label stays on one line. Raw HTML stays text, and an image can
  only be one of the item's own files, as in a body.
- Put the marks right against the text, `~~cut~~` and not `~~cut ~~`, also
  beside punctuation (`word**,** next`) and inside a word. Mark each
  paragraph of a longer rewrite on its own: the old one struck, the new one
  bold under it.
- Put literal paths, globs and stars in backticks. `ask` refuses a `~~` or
  `**` that marks nothing, since it would show as written.
- The answer names the option as it reads with the edits made: the label
  `Say ~~five~~ **six**` comes back as `1. B: Say six`. The terminal and the
  org files show the marks as typed.
- A label and its detail may take 12,000 bytes together.

**A script that acts on the answer itself.** `--on-answer CMD` stores a
command with the question. The question is still filed from an agent
session (a script the agent runs, as daily-sync does), but the answer need
not cost that agent a turn. When the user answers, the desk runs it on the
machine that asked, before it reaches any session:

    agent-desk ask --blocked --title 'Conflict in notes/private' \
      --choices /tmp/picks.json \
      --on-answer 'daily-sync apply-answer notes/private' <<'Q'
    ...
    Q

- The answer's text is on its standard input, in the format above.
- `AGENT_DESK_QUESTION` and `AGENT_DESK_ANSWER` hold the display ids
  (`q-7f3a`, `a-2c9d`), `AGENT_DESK_QUESTION_ID` and `AGENT_DESK_ANSWER_ID`
  the event ids, `AGENT_DESK_PATH` and `AGENT_DESK_TITLE` the question's node
  and title.
- It runs under `sh -c` in the asker's working directory, for at most 10
  minutes. The dashboard and the other answer paths do not wait for it: it
  runs in a background `agent-desk deliver`, whose output goes to
  `hooks.log` in the desk directory.
- **Exit 0** means it handled the answer. The answer counts as delivered and
  no session is woken. The dashboard shows "handled by its command", with the
  command's last 4,000 bytes of output on hover.
- **Any other exit** passes the answer to the asking session as usual, with
  the exit status and output after it. That is the way to hand an agent what
  the script cannot decide alone (an "Other" answer, say).
- It runs once per answer. If the session cannot be reached afterwards,
  `agent-desk deliver` retries the session, not the command.
- Only the machine that asked runs it, like any delivery. Anyone who can
  write events into your desk (your own machines, through merge) can file a
  question with a command, so merge only with machines you trust.

Mention the printed id (`q-7f3a`) when raising the question in chat. When the
user answers in chat, record it, or the question stays open in the inbox:

    agent-desk answer q-7f3a --from-chat 'B, keep the old cache'

Notices and reports:

    agent-desk tell --title 'Deploy finished' <<'R'
    The site is live; the old feed is gone.
    R

`--notify` asks for a notification.

A message from the user arrives in your session as

    Message m-4c2d from the user via agent-desk, about t-k2m9 "Deploy finished": check the old feed too
    (Respond on the desk: agent-desk tell --re m-4c2d)

The user may not be watching the chat, so act on it and respond on the desk,
even with one line:

    agent-desk tell --re m-4c2d <<'R'
    Done; the old feed is fine.
    R

The response is a notice titled "Re: Deploy finished" (`--title` overrides
it) that sits in the item's thread. `--quiet` marks a bare acknowledgement.
You may respond to a message sent to your node, or to an answer to one of
your questions (`--re` takes the answer's id or the question's, which names
its answer); anything else is refused. A message with no response 15
minutes after it was delivered is flagged "no response yet", and
`show --mine` lists every message still awaiting your response.
`agent-desk whoami` prints the nodes this session holds, one per line, and
exits 1 when it holds none. `agent-desk whoami --paseo-id` prints the
Paseo agent this session is, or exits 1 outside Paseo: `PASEO_AGENT_ID`,
else (an OpenCode agent, whose shell has none) the agent whose record runs
its `OPENCODE_SESSION_ID`. agent-quotas and the shell's
`agent-auto-continue-on` ask it rather than read the variable, so cache,
standby and auto-continue work in OpenCode agents too.

A substantive answer to something the user asked in chat is filed the same
way, with the question in one line instead of an id:

    agent-desk tell --re-chat 'Why is seed 2 slow?' <<'R'
    Seed 2 drew shard 17, which has duplicated rows.
    R

Responses of both kinds are listed in their own section, **Responses to
you**, between Needs you and New, and notify unless sent with `--quiet`.

**Every kind can respond.** A notice, a question, a done report and a
deliverable all take `--re` or `--re-chat`, and then sit in that message's
thread. Each is still listed where its kind belongs: a question response in
Needs you, a deliverable in Deliverables, a notice or a done report in
Responses to you.

When the agent needs a decision before it can act on a message, it responds
with a question instead, a **question response**:

    agent-desk ask --re m-4c2d --blocked --title 'Which feed?' <<'Q'
    There are two old feeds: v1 and v2-legacy. Which one?
    Q

It takes `--blocked` or `--default`, and `--choices`, like any question, and
`--re-chat` for a chat question. It counts as the message's response, is
listed in Needs you (not Responses) and in the message's thread, notifies as
a question, and your answer goes back to the agent like any other. A
message's own notify setting can make it louder, never silence it, and
reading the item the message was about does not dismiss it.

When a session ends, its summary goes on stdin:

    agent-desk done --title 'Rerun finished' --report ~/reports/rerun.org <<'S'
    All five seeds done; the fix holds.
    S

This files a done report and sets the node's `status` to "Finished." (or
"Finished; see report."). `--re` makes it the response to a message.
`--key K` works as for questions: a newer done report of the same key in
the project supersedes the older one, which counts as read and names its
replacement. `--replaces d-ID` supersedes a done report of your own by
hand, as for questions.

**Deliverables.** When something is ready for the user to open or install
(a deployment, an Android APK, a release), file a deliverable instead of a
notice:

    agent-desk deliverable --title 'Android APK 1.4.2' --key android-apk \
      --attach build/app-release.apk --caption 'Release build' <<'D'
    Install it over 1.4.1; your data stays. Checked on the emulator: login and sync.
    D
    agent-desk deliverable --title 'Site on staging' --url https://staging.example.org/ <<'D'
    The comparison table is live.
    D

It needs `--url`, `--attach`, or both. `--url` is an http or https address,
or an app link: any absolute URL whose scheme a program on the user's
machine has registered, such as `myapp://open?path=~/report.pdf&page=3`.
`javascript:`, `vbscript:`, `file:`, `data:` and relative paths are refused. The body says what it
is, how to try it and what you checked. `--key` names what it is a version
of: a newer deliverable with the same key in the same project supersedes the
older one, which leaves the Deliverables section and counts as read (it
stays in its thread, and the section's All lists it). `--replaces b-ID`
does the same for a deliverable of your own nodes without a key. `--re` and `--re-chat`
work as for `tell`. Android packages (`.apk`) may be up to 256 MB.

The dashboard lists deliverables in their own section, **Deliverables**,
below Needs you and above Pinned and Responses to you. The menu in its
heading picks what it lists, per device: **Unread latest** (the default: the
newest of each key, while unread), **Latest** (the newest of each key, read
or not) or **All** (every one, replaced ones too); `SPC t d` switches, and
`agent-desk show --deliverables unread|latest|all` does the same in the
terminal. The item page shows a large **Open** button for the link, one for
each HTML file, and a download button per file. A web link opens in a new tab; an app link opens
in place, so the browser hands it to its app on the machine you are at (on a
phone without that app, use the download button). The dashboard checks the
scheme again before it shows the button, as items can come from other hosts
and older versions. Notifications always open the item's dashboard page,
never the link. In the org render the link is `Open: [[URL][Open]]`, which
Emacs follows by its link type (an app link needs an `org-link` type for its
scheme that hands the URL to the system opener). Beside its message box's Send, **Works** sends
the message with "This worked." in front (with the box empty, just that),
and marks the deliverable read: the desk writes the read with the message,
so a message it refuses leaves the deliverable unread. Any other message
on an unread deliverable (its Send) marks it read the same way: answering
it is done with it. **Dismiss**, beside
Open at the top of the page, is for a deliverable you are done with but
have nothing to tell the agent about: it marks it read and sends nothing,
with Undo in its toast. It does not defer the deliverable as well: read, it
already leaves the Deliverables section's default view and auto-navigation,
and Defer (its own button) is for what you mean to come back to.
On the keyboard: `, o` opens the link or the HTML report, `, g` downloads the file, `, d` is
Dismiss (so is `d`), `, w` is
Works (`,` or `SPC m` starts the keys only the open item has). Their notify class is `deliverable` (desktop: the
machine it came from; phone when away), set in Settings like any other. A done report from a run's root coordinator marks
the run finished. `agent-done` does this for you where it is installed.
`agent-desk show --mine` shows only the calling session's own node.

**Attachments.** `ask`, `tell` and `done` take any file: a plot, a
screenshot, a voice note, a screen recording, a PDF, a CSV. Each `--attach`
needs a `--caption` right after it, saying what the file shows and why it
matters, since the caption is what the user reads first and what a terminal
shows:

    agent-desk tell --title 'Seed 2 diverges' \
      --attach plots/loss.png --caption 'Seed 2 (orange) leaves the others at step 400' <<'R'
    Shard 17 has duplicated rows; seed 2 drew it.
    R

Up to 8 files per item. Images may be 10 MB, audio 50 MB, video 100 MB and
anything else 25 MB. The dashboard shows images and plays audio and video
(mp4, webm, mov), and opens an HTML file as a page (see HTML reports,
below); every other file is a download under its own name. A file of a type
the desk does not know is kept as `application/octet-stream`. The desk copies each file into `<store>/media/`,
named by its content hash, so the agent may delete its own copy. The inbox,
`show` and the ledger list each file with its caption and path.

**HTML reports.** An attached `.html` or `.htm` file has an **Open** link
(on a deliverable, the large Open button) that shows it as a page in a new
tab, at an address of the desk you can bookmark, for as long as the desk
keeps the file. A Download link sits beside it. The page runs in an origin of its own and
loads nothing from the network, so a report's scripts cannot read the desk
or act on it as you. For whoever writes one:

- The file must be **self-contained**: scripts and styles inline, images as
  `data:` addresses. Anything from a CDN or from a file beside it is
  blocked, and attaching such a file prints a warning naming what will be
  missing.
- Scripts, charts, dialogs, in-page links, downloads made by the page, and
  links to other sites work. Give links to other sites
  `target="_blank"`, so the report stays open.
- There are no cookies and no storage: `localStorage` throws, so wrap it in
  `try`.

A report of several files, or one that needs a server, belongs on a web
server of its own; file it with `--url`.

**Files inline.** The text can show a file where it discusses it:
`![the portrait layout](att:1)` names the first file attached, and
`![...](att:layouts-portrait.png)` names one by its file name. This works in
the body and in a choice's question text, option label and detail, also for
a response shown inside a conversation and a task's brief. The
dashboard puts the image (which opens in the viewer), the audio or video
player, a link that opens an HTML report, or a download link at that place, and leaves that file out of the
list under the text. Any other image source, and an `att:` reference to no
file, shows as its text in brackets, so an item never loads an image from
elsewhere. An image the text does not place goes, with its caption, after the
paragraph that names its file, else after the first one that mentions a
picture (or image, screenshot, figure, diagram, chart and so on), unless
another image is placed by hand; an image no text speaks of stays in the
list. The command that filed it reminds the agent to place it. In the viewer, the caption wraps on a line of its own above the
buttons.

**The user's files.** The answer and message boxes in the dashboard have an
Attach button, and take pasted or dropped files too. Each file is uploaded
when it is added and goes out with the answer or message; a message may be
files alone. The other text boxes take files the same way:

- **New task:** Attach sits right under the details; the files stay on the
  task and go with the message to its agent.
- **Reopen:** a screenshot of what is still wrong stays on the reopen and
  goes with the message telling the task's agent.
- **A choices question's notes:** a file pasted or dropped into a note joins
  the answer box's files, so the answer carries it.
- **Care-taker…** instructions: the care-taker gets the files' paths. For
  another machine's agents, the files go along with the request (to the
  desk it is posted to, and from there to the machine that fetches it), so
  the paths are on the care-taker's own machine.

From the CLI, `answer` and `reply` take `--attach FILE`, with
`--caption` optional. The session gets the message followed by the files'
paths on its machine, one per line with type, size and caption, so the
agent reads them as files. An answer for a session on another machine waits
there until its files have arrived with the merge.

The files are not part of the event history: the events hold only a
reference, and old files are deleted (see Attachments are temporary, below).

Slots hold what is true now, not history:

    agent-desk set status $'Seeds 3/5 done. ETA 14:00.\nWaiting: CI on a0be15b.'
    agent-desk set findings < findings.txt
    agent-desk clear findings
    agent-desk link tasks TASKS.org

A linked slot shows the file as it is when read. Views show at most its first
64 KB, cut at a line end, and only a note with the size for a binary file
(link an APK and the board says so, without copying 40 MB into it).

Every agent on a task of more than a few turns keeps `status`: what it is
doing now, and on the second line a **wait**, anything it is blocked on that
is not its own task (CI, a deploy, a quota reset, your answer to a question).
What comes next is its open and started tasks, and what is finished is its
finished tasks with their notes, so the `next` and `done` slots are retired:
`set next` and `set done` still write, and say so. A coordinator also keeps
`velocity`: its recent pace, where its tokens went, and one to three
suggestions to improve either. Any other slot is a **pin**: something you
asked an agent to keep in view, such as a results table or the numbers you
are watching. The board shows `status` and `velocity` first, so every node
reads the same.
On the dashboard a `velocity` slot has an **Ask for a velocity report**
button (`SPC n v`): it messages the agent with a prepared prompt asking for a
short executive report on its pace and whether the work is progressing well
(`reply --prompt velocity-report`; edit it by copying
`internal/prompts/velocity-report.md` into `~/.config/agent-desk/prompts/`).

Caps: `status` 2 lines, everything else 15 (an old `next` slot, 5). A `set` over its cap
fails, says by how much, and writes nothing. `tasks`, `user-verbatim` and
`state` only take `link`: the board shows the linked file's current content.

### Under an agent's sandbox

A sandboxed Codex session may write only its workspace, and SQLite in WAL mode
must write even to read, so every `agent-desk` command fails there; the error
says so. Either the agent reruns the command with escalated permissions, or
you allow the store once, in Codex's `config.toml`:

    [sandbox_workspace_write]
    writable_roots = ["/Users/you/.agents/desk"]

Antigravity's sandbox lets shell commands write only temporary directories
and has no setting to widen it, so there the agent requests a sandbox bypass
for each `agent-desk` command. A sandboxed agy subagent is a worker and does
not write anyway.

## User side

    agent-desk inbox                         # interactive dashboard (needs fzf)
    agent-desk inbox example-proj/rerun-nov  # scoped to one subtree
    agent-desk show                          # needs you, new, runs
    agent-desk show example-proj/rerun-nov   # one subtree
    agent-desk show --all --format md        # include read items and finished runs
    agent-desk show --format json
    agent-desk show --session 1f0c...       # what one session wrote (native or Paseo id)
    agent-desk answer q-7f3a 'B'             # record it and type it into the asking session
    agent-desk reply t-k2m9 'Check the old feed too'      # message the session behind an item
    agent-desk reply example-proj/rerun-nov/coord 'Pause after seed 4'   # or a node's coordinator
    agent-desk reply example-proj 'Wrap up by Friday'   # a project or run: the coordinator working under it
    agent-desk reply t-k2m9 --notify-remote always 'Tell me on the phone when done'
                                             # route the notification of the response
    agent-desk reply s-v4lc --prompt velocity-report   # ask for an executive report on velocity
    agent-desk reply w-3k9d --prompt task-status       # ask whoever works on a task where it stands
    agent-desk answer q-7f3a --notify-desktop none --notify-remote always 'B'   # answers take them too
    agent-desk read t-k2m9                   # mark one item read, with the responses in its thread
    agent-desk read example-proj/rerun-nov   # mark everything under a node read
    agent-desk read q-7f3a                   # dismiss a question without answering it
    agent-desk read t-k2m9 s-p4d1            # several at once
    agent-desk read m-4c2d                   # clear a message's "no response yet" flag
    agent-desk unread t-k2m9                 # undo a read mark or a dismissal
    agent-desk pin t-k2m9 s-p4d1             # keep under Pinned, and in its section read; unpin to undo
    agent-desk defer q-7f3a b-3p7m           # fold under Deferred in their sections; undefer to undo
    agent-desk search cache
    agent-desk sets define work agent-desk private/linear-finetune   # a project set
    agent-desk focus work                    # show and notify only for it; focus off ends it
    agent-desk show --unfocused              # everything, whatever the focus

### Answers reach the agent

`agent-desk answer` (and the inbox) records the answer, then types this into
the session that asked:

    Answer to q-7f3a "Which split for the rerun?": B

How it lands on a busy agent is its **behaviour**, chosen per message with
`--behavior` (on `answer` and `reply`, or in the dashboard):

- `steer` (the default, unless the `deliver.behavior` setting says
  otherwise; see Settings below): the agent reads it within its current
  turn, which carries on uninterrupted.
- `queue`: it waits until the turn ends. Only a Paseo that lists `queue`
  among `paseo send --behavior` choices can do this (the desk reads its
  help once per Paseo binary); elsewhere it is sent as steer, and the
  delivery records why.
- `interrupt`: the running turn is cancelled first. Use it only to stop
  work that is going wrong. Only Paseo agents can be interrupted; a tmux
  pane gets the message as a steer, and the delivery records why.

A Paseo agent gets it through `paseo send` with the behaviour named. An agent in a tmux pane gets it pasted into that pane, but only while the
pane still runs the same process and session. Anything else goes to
`deliver_command` if you configured one. A reply travels the same way, as
`Message m-4c2d from the user via agent-desk, about t-k2m9 "Deploy finished": ...`,
followed by the command that responds to it (see the agent side above).
When the session cannot be reached,
the answer stays recorded and undelivered, the command prints how to resume
the session, and `agent-desk deliver` tries again later. The reason is kept
on the desk: the dashboard shows it under the answer, with the resume command
and a **Retry** button, and the inbox and the org ledger show it too. Every
attempt, delivered or not, adds a line to `deliver.log` in the desk
directory. A question asked on another machine is answered there after the
next merge.

### Sending from the dashboard

Pressing Send or Answer shows **queued** immediately. The browser keeps the
message in local storage until the desk records it. If the request fails
because the phone goes offline or the server is unavailable, the dashboard
retries while open and resumes the queue on the next load. A repeated HTTP
request returns the existing message.

The desk retries a confirmed delivery failure after 15 seconds, doubles the
delay after each failure up to 10 minutes, and stops within 24 hours of the
first attempt. The conversation shows **retrying** with the last error.
The desk stops early if the message has no transport or its recorded tmux
pane is confirmed dead or replaced and there is no delivery command.
After retries stop, **Retry** starts a new window. A successful delivery
shows how it reached the agent, including whether the agent itself queued
it until its turn ended. For a session on another machine, the conversation
shows when it is waiting for a merge.

If the transport may already have accepted a message, the desk shows
**delivery unconfirmed**. This can happen on a timeout, a lost connection
during send, an interrupted desk process, or a custom command that exits
with an error after it starts. Check the agent's conversation for the
message. **Send again anyway** asks for confirmation because the agent
could receive it twice. At a terminal, `agent-desk deliver --force <id>`
makes the same explicit choice for one answer, question, or reply.

### The inbox

`agent-desk inbox` lists three sections, with a preview of the selected row:

- **NEEDS YOU**: open questions, blocked ones first, oldest first, grouped
  by project and run.
- **RESPONSES**: unread responses from agents to what you sent them, each
  row marked `re` and naming the message it responds to (`to m-4c2d`, or
  `to chat` for something you asked in its chat).
- **NEW**: unread notices, done reports and changed slots.
- **RUNS**: the tree of projects, runs and agents. Each node shows its state
  (`waiting on you`, `active 10m`, `quiet 4d`, `finished`) and how many open
  questions and unread items lie beneath it. Only the way to something that
  needs you is unfolded; everything else is one line, an agent's line carrying
  its status. A Paseo agent is `active` while it is running; anything else is
  `active` for an hour after its last event, then `quiet`.

The preview of an item shows its conversation under it: your messages and
answers, what happened to each (`joined the running turn`, `queued`,
`waiting for a merge to host-b`), whether it got a response, and the
responses. A response's preview shows the conversation it belongs to, with
itself marked `▸`; a node's preview shows the messages sent to the node
itself.

Typing filters the list, as in any fzf. Keys:

- `enter`: answer a question (type a line, or leave it empty to write the
  answer in `$EDITOR`), open an item in `$EDITOR` (its linked file or report
  when it has one), or fold and unfold a node.
- `ctrl-r`: mark read; on a node, everything under it; on a question, dismiss it.
- `ctrl-t`: answer a question with "Take your recommendation." or, for a
  question with a default, "Go ahead with your default: ...".
- `ctrl-o`: open the session that wrote the item: in Paseo for a Paseo agent,
  by selecting its tmux pane, or else by copying its resume command to the
  clipboard.
- `alt-m`: message the session behind the row, as `agent-desk reply` does:
  about the item on an item's row, to the node on a node's row. Type a line,
  or leave it empty to write it in `$EDITOR`. It goes with your
  `deliver.behavior` setting.
- `alt-a`: show all, including read items and finished runs.
- `ctrl-l`: refresh. `esc`: quit.

What counts as unread: notices, done reports, and the current text of each
slot, until marked read. A slot that changes is unread again. `status` slots
are never unread; they are shown while their node is live.

A **dismissed** question is an open question you marked read by its id. It
leaves "Needs you" and no longer makes its run show "waiting on you", but it
stays open: its agent is still blocked (or goes ahead with its default), you
can still answer it from `--all` or Show: All, and
`unread` puts it back. Marking a node read never dismisses questions.

A run that is finished (its root coordinator filed a done report), has no open
question and nothing unread is hidden unless `--all` is given. Every view
accepts `--host` to show one machine's events.

The desk is also kept as plain org files, so `cat` is enough. The dashboard
server renders them once the desk has been quiet for a moment (2 seconds,
and at least once a minute while changes keep coming); Settings, "Org
files", turns that off or sets the wait for every device, and renders them
now (Render now). Writes from the command line do not render them, so
without a running server they wait for `agent-desk render`:

    ~/.agents/desk/render/inbox.org
    ~/.agents/desk/render/board/<project>.org
    ~/.agents/desk/render/ledger/<yyyy-mm>.org

Each item is a heading with a `:DESK_ID:` property and a keyword: `ASK` or
`ANSWERED` for questions, `NEW` for unread items. In the ledger an item's
conversation hangs under it as child headings: `MSG` for a message or an
answer you sent, tagged with its delivery state (`:pending:`, `:delivered:`,
`:in_chat:` for an answer given in the agent's chat, plus `:no_response:`
once a delivered message has waited 15 minutes), and `RE` for an agent's
response. A message with no item to hang under (one sent to a node, or
about a slot) is a top-level `MSG` heading with its responses under it. A
`:no_response:` tag appears at the first render after the 15 minutes.

**Export** downloads org rendered fresh, as one `.org` file: the whole desk
(Settings, "Export as one .org file": the inbox, boards, tasks and ledger as
top-level headings), the inbox ("Inbox only"), a node (`SPC d e` on its
page: its board, tasks, and items with their conversations) or an item
(`SPC b e`: it and its conversation; a task with its subtasks). Each is also
an `M-x` command (`org-export-node`, `org-export-item`). "As a zip" gives the files above instead. From a
shell, the same goes to stdout:

    agent-desk render --print                    # the whole desk
    agent-desk render --print node example-proj/rerun-nov
    agent-desk render --print item q-2zd4
    agent-desk render --print inbox [PATH]

### In Emacs

[emacs/agent-desk.el](../emacs/agent-desk.el) acts on the item at point in
these files. Load it (`(load "/path/to/agent-desk/emacs/agent-desk.el")`) and
every file under the render directory opens read-only, with
`agent-desk-org-mode` on: it reverts the file when the desk changes and
binds, in evil's normal state, the dashboard's keys. Each action renders the
desk once it is done, and `agent-desk-inbox` renders before opening the
inbox, so Emacs stays current without a dashboard server:

- `a` answer the question (`t` takes its default or recommendation, after
  asking you to confirm);
- `r` message the item's agent, or on a node heading the node's
  coordinator;
- `d` mark read (on a question, dismiss it), `U` mark unread, `p` pin or
  unpin (an item under Pinned is unpinned; `C-u p` always unpins);
- `o` open it as a notification click would (`open_command`);
- `gr` render the desk again.

Without evil the same commands are under `C-c C-d` (`C-c C-d a`, and so on),
plus `C-c C-d y` to copy the id and `C-c C-d i` for the inbox. An answer or a
message is written in a compose buffer below the item: `C-c C-c` or `ZZ`
sends, `C-c C-k` or `ZQ` cancels, and a prefix argument (`C-u a`, or
`C-u C-c C-c`) asks how to deliver it (steer, queue or interrupt). A
multiple-choice question opens with one line per question, `N. KEY`, filled
with the recommendation where there is one: write the key or keys (`2. A, C`),
words after them as a note (`1. B keep the seed`), or your own words instead
(`1. neither, ask me later`). Lines without a number go along as a general
message. The tests are in `emacs/agent-desk-test.el`; `go test ./...` runs
them when Emacs is installed.

### The web dashboard

    agent-desk serve                          # http://127.0.0.1:7740/
    agent-desk serve --listen unix:/path/to/desk.sock   # behind a proxy
    agent-desk serve --config config.json     # listen, pid_file, allow_hosts, origin, title, device, color from a supervisor's JSON

A page left open keeps running the dashboard it loaded. When the server
is upgraded under it (its stream names the build it serves, on every
reconnection), a bar fixed to the bottom of the screen, on every page, says so
with **Reload** (drafts are kept). The page, its toasts and the keys popup
end above it, so it covers nothing.

What you do shows at once, however far away the desk is: an answered or
dismissed question leaves Needs you as you click, an item read, pinned or
deferred looks so, and a sent or discarded draft stops saying Draft. The page
keeps showing it while the desk catches up, so nothing flickers back; if the
desk refuses, the item goes back to what the desk says.

When something you asked for fails, a sheet says what could not be done and
why (the desk was not reached, refused it, or failed), with the desk's own
message, and offers what can be done: **Retry** where sending it again is
safe, **Back to the box** for a message or answer the desk refused (the text
returns to its box), **Copy log** (what failed and the last requests, to
paste to an agent or into an issue) and **Dismiss**.

The sidebar's Focus list switches the focus between your project sets (see
Project sets and the focus); the gear beside Focus edits the focused set (or
the first one), and creates others, by ticking projects, or runs or roles
inside them: the arrow beside a project opens its runs, and each run its
roles. The search above the list finds projects, runs and roles by name
(`coord` finds the coord role in every run, `agent-desk coord` only in that
project) and opens the way to each match. While a set is focused, "All projects" counts what the focus
hides that needs you (hover it for the breakdown); clicking it leaves the
focus.

The same sections as the inbox, on a desktop in three panes (resize,
hide and fullscreen them: [keyboard.md](keyboard.md), "Panes") and on a phone
in one column: Needs you, Out of quota, Deliverables, Pinned, Responses to
you (the agents' answers to what you asked), Tasks, New, and the run tree; a
section with nothing in it is left out, Needs you, New and Tasks excepted.
Tasks lists the open and started tasks under the current view, started
first, eight at most: a row opens the task, its box checks it off (Undo in
the toast), and the heading's New and All tasks open the Tasks page. The
heading's menu (`SPC t t` cycles it, per device) keeps the open tasks and
adds those finished or dropped in the last 15 minutes, hour, 6 hours, day,
3 days, week or 30 days, newest first, checked off or struck through with
when; their box reopens them (asking what is still wrong). That is
the default order: Settings, "Order of the list's sections" (`SPC o o`),
changes it by dragging a section's card by its handle (mouse or touch), its
arrows, or the up and down arrow keys on a focused handle. The order is kept
on the desk, so every device shows it.

**Auto-navigation** is where Next open item (`n`) goes, and where a wide
screen moves on to once you answer, approve, deny or dismiss a question or
send a message. It goes only to open items (an open question, an unread
item), never to pinned or deferred ones. Four criteria rank them: the
first decides, and each next one breaks the ties left. Settings,
"Auto-navigation" (`SPC o n`), orders them by dragging their cards (or the
arrows, or `↑` / `↓` on a focused handle), turns any but Age off with the
switch on its card, and the change holds for every device. The default
order:

1. **Fewer views:** the items the dashboard has opened least, on any
   device. Every open counts, including the page's own moves. Everything
   but a question is read on opening and drops out, so this puts the
   questions you have already looked at after everything you have not, and
   `n` never goes back and forth between two open questions.
2. **Kind:** blocked questions (the agent waits for you), questions with a
   default (the agent goes on with it if you do not answer), deliverables,
   responses to you, notices. Drag the kind cards below to reorder them.
3. **Nearness:** the item nearest the one you just left in the run tree,
   to save switching context: the same node first, then the same run, then
   the same project, then the rest (deeper trees likewise: the longest
   shared node path wins). With nothing left in the project, the other
   criteria pick the next item, and nearness then counts from that one, so
   you stay in its project until it is done. From the list, with no item
   just left, it has no effect.
4. **Age:** newest first (the default), or oldest first. The list's order
   breaks any tie still left.

So by default a blocked question anywhere comes first; among items of one
kind, the nearest; at the same nearness, the newest. Drag Nearness to the
top to finish what is near before anything else, blocked questions
included. A setting saved before Nearness existed gets the default order
of the criteria and keeps its own kinds, age and Fewer views switch.

The list keeps its own sort, so `n` (and the item page's Next) may jump
around it; `J` / `K` still walk the list in order. Click a section's
title to fold it. Each row names its project, run and agent below what the
view or its group heading already says. Opening an item marks it read (a
question excepted: reading one dismisses it; and a deliverable that offers
something to open stays unread until you open it: its Open or download
button, an attachment, played audio or video, or a link in its text that
leaves the dashboard, or until you mark it read; an image shown inline does
not count; shown inside a conversation, it has its own Open and Dismiss
buttons (`O` and `D`), and either reads it), even if you move on before its
page has loaded (`J J J` pressed fast), but the row stays where it
is, dimmed once you open another, for a minute (Settings: "Keep a read item
in the list for", per device). The icon beside its id marks it unread
again, and the pin icon keeps it under Pinned. A pinned item also stays
in its own section (New, Responses to you, Deliverables) when read, and
marking it read leaves it there. A read pinned row is not faded but sits
flat on the page with a grey title, where an unread row is a white card
with a bold title and a blue dot. A
question's row stays at
full strength while it waits on you, open or not; it dims only once you
answer or dismiss it.

**Defer** (the clock icon beside the pin, `SPC b z`, or Defer in the
selection bar) is for "not now, but don't lose it". A deferred question,
notice, response, deliverable or slot moves to a **Deferred** subheading at
the end of its own section, folded until you open it (`z d` in the list).
It stays there, read or not, until you undefer it, until you dismiss it (a
question or a deliverable; Undo puts it back there), or until its agent
updates it: a newer text of the slot, or a newer deliverable, question or
done report with the same `--key`. Marking a whole node read dismisses
nothing deferred. Nothing reads it but you: opening it, or opening its link, leaves
it unread; only answering it, dismissing it or marking it read does. No
badge counts it, a section's mark-all leaves it alone, and auto-navigation
skips it. A deferred question keeps its agent waiting (or going ahead with
its default) as before; Dismiss still exists and hides a question instead.
Pinning undefers, and deferring unpins. Tasks keep their own Defer.

Items you mark read with a
section's mark-all button or the selection's Mark read leave the list at
once; if the desk refuses, they come back with the error. Those marked
with a heading's button first fold away (a fifth of a second; none with
Settings, Animations off, a setting of each device that the system's
reduce-motion setting does not change), with a group's heading once it is
empty, so the list closes up instead of jumping.
An item id written in any text on the desk ("see q-8tqk", or `` `q-8tqk` ``
alone in code) links to that item; hover it for the title and state. Only
ids the desk knows link, so "t-test" stays text, and nothing inside a code
block or a longer code span links. The org files link such ids to the item's
heading when it is in the same file, and notifications carry the links for
the notify command.
Next at the bottom of an item is `n`: the next open item, never one
already read (a pinned one neither), so a row read but still listed while
it lingers is skipped. Previous is `N`: back along the items you visited,
read or not, else the item before in the list. After Previous, Next first
goes forward again along the items Previous stepped back over, read or
not, as a browser's Forward does, so it returns you to where you were;
only then does it look for the next open item. After you follow a link in
an item or on a page, Previous returns to where you clicked it. Opening an
item from the list forgets the trail ahead. On a phone the list has the
same Previous and Next at its bottom, with the number of open items. The page fetches both
ahead once an item is shown, so they open at once (and are fetched again
in the background); fetching ahead reads nothing and counts no view. Once you are done with an item, the page moves on: after you answer
a question, approve or deny a screen request, or dismiss a question, and
after you mark any other item read (its read button, `d`, a deliverable's
Dismiss or Works, or "Discard and mark read" while you are still on it).
It moves on a wide screen to the next question
still in the list (else the next item), skipping pinned items wherever they
are listed, and back to the list when only pinned items are left; on a phone
back to the list. Sending a message in a conversation moves on the same way.
The toast's Back (Undo for a dismissal or a read, also `u`) returns to it; `N` returns to it
too, without undoing, so the Back button shows `N`. Settings, "Move to the
next item" (per device), turns either case off, so you stay on the item.
Toasts never cover the controls: they float at the bottom (the bottom-left
corner on a wide screen) and rise above
Previous and Next, the docked message box and the list's selection bar. On
a phone (or a window up to 900 px wide) Settings, "Toasts on a phone" (`,
T`), can dock them at the top instead, as a strip that pushes the page down
while they show, so they cover nothing. A tap on a toast (outside its
button) closes it. Settings, "Animations" (`, m`, per device), turns the
dashboard's animations off: rows marked read leave at once and a repeated
toast does not bump. It is the dashboard's own setting, so the system's
reduce-motion setting leaves it on.
An item the page moved you to, or that `n` or `N` opened (see
[keyboard.md](keyboard.md)), is not marked read just by being shown: it
becomes read once you act on it (answer, message) or move on from it (to
another item or the list, `n` included), and its row stays, dimmed, like any
item read by opening it. Back or Undo, or `N` back from an item the page
moved you to by itself, leaves it unread (`N` back from one you went to
with `n` or Next reads it: you chose to see it), and so does
marking it read or unread yourself, which settles it. The search filters every section, and the run tree by project, run
or agent name and by the session or Paseo id of whoever joined a node.

Beside the search, one pill holds two menus. **Show** picks what the
sections list: Unread (the default); **+ Last hour**, the unread and also
everything you read in the last hour, so an item that dropped out when you
read it is easy to find again, and in Needs you the questions you answered
in the last hour, greyed after the open ones (the badge counts only the
open); or All, every item and the finished runs too (Needs you still lists
only open questions there).
**Sort** orders each section: Newest (the default) or Oldest, by when the
item was written, or **Last read**, the unread on top and then the most
recently read first. Last read needs read items listed, so Unread offers
only the first two. Above them, **Tasks | +** opens the Tasks page here, or
its New task box.
A row of the run tree has icons on its right (on hover with a mouse, always
on a touch screen): copy the Paseo id of the agent behind it (when it runs
under Paseo on this machine), message that agent (opens its node with the
message box ready), and mark everything under it read. A project or a run,
which no agent holds, is messaged like a task filed there: the message goes
to the coordinator working under it, the newest one that has not filed its
done report, and the node page names that coordinator ("at rerun-nov/coord").
Clicking a part of an item's path shows that subtree.

**The active role.** The list is about everything, or about one project, run
or role. Only choosing one by its name changes that: in the sidebar, the
role search (`SPC RET`), a path, a group's heading, or "Open coord" (`g o`).
An item opened by a link, a notification, `n` or `N` opens beside the list
you have; `N` leaves a role only to undo a link that entered it. In a role,
a coloured bar above the list names it, and its × (`g x`) goes back to
Everything. When `n` finds nothing more there, it says how many items are
open elsewhere, with a button to Everything. The global settings, the whole
Verbatim log and every project's tasks open over the role, and closing them
returns to it. A link you copy (`#/i/q-7f3a`) names no role: it opens in
Everything, or in the role of the tab it is opened in.

Every view is a URL you can bookmark: a project, run or
agent (`#/p/example-proj/rerun-nov`), one session's writing (`?session=`),
one machine (`?host=`), read items too (`?all=1`, or `?show=hour` for the
unread and those read in the last hour), a search (`?q=`), oldest first
(`?sort=old`) or last read first (`?sort=read`; newest first is the
default) and an open item
(`?item=q-7f3a`). From it you answer questions (with one-click "take your
recommendation" or "go with the default"), message the agent behind any item
or any coordinator, dismiss a question without answering it, and mark things
read. What you type is kept as a draft for that item and that box (a
question's picks and notes too), at once in the browser and a moment later
on the desk, so a draft started on the laptop is in the same box on the
phone. Opening the box, or coming back to the tab, picks up the newer draft
from another device, unless this one has edits the desk has not taken yet
(those win, and go up once the desk can be reached). Sending or emptying a
box drops its draft everywhere; an untouched draft goes after 30 days.
Drafts stay on the desk that serves the dashboard: `merge` does not copy
them to other machines' desks.

An item with a draft (a message or answer with more than spaces in it, or a
question's picks or notes) stays in the list, undimmed and marked **Draft**,
until you send or discard the draft, even once it is read. The dashboard
does not mark it read by itself: opening it, moving on from it, and the
mark-all and selection Mark read buttons leave it unread (the toast says how
many stayed), and its own Mark read button says why and offers to discard.
Opening an unread item still reads it at once, so a draft started after
that keeps it listed but read. **Discard** (the trash icon) beside a box with a draft drops
it everywhere, with Undo (`SPC i x`); on a question it drops your picks and
notes with the text. Sending or discarding reads an unread item only if
opening it would have: a deliverable still waiting for you to open what it
delivers stays unread. An item that was already read, listed only because
of its draft, is then kept like one just read: in place while open, dimmed
once you move on, and gone after the time set under Settings ("Keep a read
item in the list for"). Discarding moves on to the next open item as
sending does (Undo brings the draft back). The "Discard and mark read" offer
on Mark read does read the item, deliverables included, as Mark read does.

An item shows its conversation under it: your messages and answers, each
with what happened to it ("joined the running turn", "queued, position 2",
"waiting for a merge to host-b", a fallback note when the behaviour you asked
for was unavailable), then "responded" or, 15 minutes after delivery, "no
response yet"; the agents' responses follow in order. Only related
messages share a conversation: each message you send to a node about no
item starts one of its own. The node page does not list them: a message is
an item like any other, its response arrives in Responses to you and hides
once read, and the response's page shows the whole conversation. The node
page shows only your messages that have not been delivered yet (queued,
waiting for compaction or transcription, or failed, with Retry), each until
it is delivered. Your own messages never count as unread. Messages the desk generates (about a task you
filed, your task changes, a Status or velocity request) show as one folded
line, and the agent's response to one hangs from the item it was about. A response in the list reads "Response to
m-4c2d", and its page shows the conversation it belongs to, scrolled so its
own entry starts at the top; clicking its row again, or `g i`, scrolls back
to it. Clicking an entry's id copies it (⌘-click or a middle click opens
its page). Every entry in a
conversation has a reply button (an arrow beside its id): the message box
then says "Replying to t-hk1t" and sends about that entry, so the message
stays in the same conversation and goes to the agent that wrote it; the ✕
beside it goes back to the open item. The chevron before an entry's name folds it
to its heading and first line (or title); click the chevron or that line to
unfold it. This browser remembers what you folded, through reloads, and
opening a folded entry's item unfolds it. While you write, the box docks at
the bottom of the item's page, above Previous and Next, so it stays in
view as you scroll up to reread: it docks while it has focus, holds a
draft (text, files or a recording) or replies to an entry, and an empty
box you leave goes back to the end of the page. `r` and `i` dock it without
scrolling the page. On a phone, **Message** between Previous and Next does the
same with one tap, and the docked box stays short: no heading (its
placeholder names the agent), no "Sent through" line, the notification
choice as a bell icon so Send keeps the icon row, and a text box that starts
at two lines and grows as you write. A draft you leave docked shows its first
two lines. On a phone (Chrome or Firefox on Android) the keyboard
shrinks the page rather than covering it, so while you type, the toolbar
(Pin, Defer, Mark read) stays at the top and the docked box with Send, and
Previous and Next, sit just above the keyboard. Safari on an iPhone ignores
this (as of 2026) and still covers the bottom of the page. Typing never
moves the box's buttons (on a phone the text box itself grows): Discard keeps its
place in the row while hidden, a narrow box shows Attach, Record voice and
Recordings as icons, and the delivery hint beside Send shrinks first (its
tooltip has the whole text). The Send button
uses your `deliver.behavior` setting; the menu beside it offers the others,
greys out one the session cannot do and says why, and asks before "Stop and
send" (interrupt). "Notify me" beside it changes, for this message only,
where its response notifies you. When the session has finished (its Paseo
agent is archived, or a session Paseo does not know filed a done report) the
composer says that sending revives it. A done report from a live Paseo agent
is a milestone, not an end. The Notify chip on a node opens its settings, and Settings in the sidebar
opens the global ones: one control per setting with where its value comes
from ("inherited from example-proj"), for all kinds of event or one, and
"Reset to inherited" where an override stands. To act on many items at once, press Select (or long-press a row on a
phone, or cmd-click one on a desktop), then tap rows, shift-click a range or
use "Select all" per section or group, and mark them read or unread. The
double check on the New and Responses headings marks that whole section read
in one click, with Undo in the toast, and so does each project and run heading
within them (a fainter icon, marking just that group); Needs you has none,
because reading a question there dismisses it. The chevron before a
project and run heading folds that run within its section, on this device:
the heading stays, with its count, and Previous, Next and `j` / `k` skip its
items until you unfold it. It
updates live. Bodies, slots, messages and linked `.md` files render as
Markdown; raw HTML shows as text, and images are not loaded. A single line
break inside a sentence flows as a soft wrap, so hard-wrapped text reads
well on a phone; any other line break is kept. A code block has a Copy
button at its top right (shown on hover with a mouse, always on a phone).
A click or tap on inline code copies it: it flashes, and a toast says what was
copied. Dragging over it still selects, code that is a link still opens, and
a click on code in an answer option picks the option. From the keyboard,
`y f` puts a letter on everything on screen that can be copied.
A link to a file on disk (`[Appendix B](file:///Users/you/paper.pdf#page=7)`),
which no browser opens from a page, is rewritten: a PDF under a home folder
becomes a `sioyek://` link that opens it in sioyek at that page, on either
Mac, where the PDF is at the same path under `~`. Any other file shows its
link text, with the path on hover; a click copies the path.
Served over HTTPS (or on localhost), it can be installed as an
app: "Install" or "Add to Home screen" in the browser's menu.

Use `$...$` or `\(...\)` for inline LaTeX, and `$$...$$` or `\[...\]`
for centered display math. With single dollars, the opening `$` must be
followed by a non-space character. The closing `$` must follow a non-space
character and cannot be followed by a digit. Write `\$` for a literal
dollar. Math delimiters inside code stay literal. Copying a rendered
formula to plain text gives its LaTeX source.

**An agent's id** goes into any box you write in (a message, a new task, a
question's note, a reason) with `@@`: it lists the agents, the most recently
active first, and Enter, Tab or a tap puts the full id of the one picked in
place of what you typed. The words after `@@` narrow the list, in any order.
They match an agent's title, workspace, desk nodes, id, provider, model and
machine, then its project and folder. `↑` and `↓` move, `Esc` closes the list
and leaves the text. The list has every agent no other agent started and that
is not archived, on this machine and the ones it syncs with, plus the agents
that hold an unfinished node. The agent you are writing to is never first.
`@@` right after a letter, or followed by a space (a diff's `@@ -1,3 +1,4 @@`),
is left alone.

The dashboard works without a mouse, in the style of Doom Emacs's evil
mode: `j`/`k` through the list, a `SPC` leader with a which-key popup,
`M-x`, `f` to click anything by its label, and ⌘/Ctrl+Enter to send. Press `?`
on the page for every key, or read [keyboard.md](keyboard.md).

It serves this machine's store only. To reach it from a phone, put it behind
something that authenticates you, such as a reverse proxy on a private
network; the server refuses cross-site writes and, on a TCP port, any `Host`
it was not told about (`--allow-host desk.example.net`). A proxy that rewrites
`Host` needs the page's public origin (`--allow-origin https://desk.example.net`,
or `origin` in `--config`); on a unix socket the proxy's `X-Forwarded-Host`
also counts. See
[dashboard.md](dashboard.md) to change the page.

### In Paseo

[paseo-plugin/](../paseo-plugin/OVERVIEW.md) is a Paseo plugin that shows the
desk inside the Paseo app: an **Agent desk** row in the sidebar footer (with
the number of open questions) opens a screen where you answer, dismiss and
message (messaging an item's agent marks it read, and what you sent stays
in its card until you leave the screen); an agent with open questions gets
a **Desk** pill on its composer, opening a panel with only its items; and the
Command Center has both. Its daemon side runs `agent-desk` on the daemon's machine (`$AGENT_DESK_BIN`,
else `~/go/bin/agent-desk`, else `PATH`), so answers are delivered exactly
as from the dashboard.

Paseo runs plugins only when they are enabled for the daemon (Settings →
Plugins, or `pluginsEnabled` in its `config.json`); a plugin is trusted,
unsandboxed code. Then:

    cd paseo-plugin && npm install && npm run typecheck
    paseo plugin install "$PWD"          # once; the plugin's id is agent-desk
    paseo plugin reload agent-desk       # after editing its source

To turn it off and on again, without removing it:

    paseo plugin disable agent-desk
    paseo plugin enable agent-desk

`paseo plugin remove agent-desk` uninstalls it and keeps this directory.

## Notifications and other machine-specific commands

The core knows nothing about your desktop. It runs commands you name in
`~/.config/agent-desk/config.toml` (or `$AGENT_DESK_CONFIG`), each under
`sh -c` with the event as JSON on stdin. A store other than
`~/.agents/desk`, named by `AGENT_DESK_HOME`, never reads that file: give it
its own with `AGENT_DESK_CONFIG`. So a test or fixture store cannot run your
notifier.

    notify_command  = "my-notifier"        # raise a notification; print its handle
    dismiss_command = "my-notifier --remove"   # take one back
    open_command    = "my-opener"          # what `agent-desk open <id>` does
    base_url        = "https://desk.example.net/"   # the web dashboard, for links
    away_command    = "my-away-check"      # exits 0 while you are away from this machine
    remote_label    = "Phone"              # what the dashboard calls the remote channel
    media_keep_days = 30                   # see Attachments are temporary; 0 keeps them
    [ssh_hosts]                            # desk host name = ssh destination
    otherhost = "otherhost.example.net"
    [sync]                                 # see Several machines
    hub = "laptop"
    [sync.peers]
    laptop = "https://laptop.example.ts.net/ctl/desk/"
    otherhost = "https://otherhost.example.ts.net:7740/"

**Channels.** A notification goes out on up to three channels, chosen by
the settings below (see Settings):

- `desktop`: a card on a machine. `notify.desktop` says which machines:
  `origin` (where the event was written), `all`, or host names.
- `remote`: something that reaches you away from the desk, such as a chat
  message to your phone. `notify.remote` says when: `off`, `away` (only
  while `away_command` exits 0) or `always`. Only the machine the event was
  written on raises it.
- `push`: Web Push to the browsers that turned it on, such as the dashboard
  installed on an Android phone. Built in, no command needed: see Push to
  your phone below. `notify.push` says when, like `notify.remote`.

`notify_command` runs once per channel. Whatever it prints on its first line
is the notification's **handle** (a card group, a message id), which the
desk records as a `notified` event.

**Taking back.** When the item stops needing you (you read it, answer or
dismiss it, or a slot gets newer text), each of its notifications is taken
back: `dismiss_command` runs with the handle, and the desk records a
`retracted` event. A desktop notification is taken back by the machine that
raised it; a remote one by whichever machine sees the cause first. Since
handles are events, this works across a merge, and two machines may both
take back the same remote notification before they merge, so the command
must not mind being run twice (and should exit 0 when the notification is
already gone). Items notified before this version have no handle; for them
`dismiss_command` runs once, without one. A take-back that fails is tried
again on later runs; after 10 failures over at least an hour, or a day
after the first, the desk gives up, records the `retracted` event with
`gave_up`, and says so once in `hooks.log`.

**The JSON** carries `action` (`notify`, `dismiss`, `open` or `deliver`),
`channel`, `dest` (`notify.remote.dest`, for the remote channel), `handle`
(for dismiss), `display_id`, `path`, `project`, `class`, `agent_title` (the
Paseo agent's title, else the agent and a short session id), `url` (the
item's dashboard page, with `base_url`), `event` (the full event), `cause`
(for a dismissal, the answer, read or newer slot), `local` (written on this
machine), and `agent_desk`, this binary's path, for building a click action
such as `agent-desk open q-7f3a`.

The commands run in a detached `agent-desk notify-run`, so a slow notifier
never holds up an agent's write; output goes to `~/.agents/desk/hooks.log`.
They have no terminal: anything that prompts or opens `/dev/tty` fails
rather than waits. A command still running after a minute is killed with
its children. One `notify-run` works at a time; one that waits more than
three minutes for the others gives up and logs which process holds
`notify.lock` and since when. With no config, nothing is run.

### Push to your phone

The web dashboard can notify a phone directly, even while the app is closed.
On the phone, open the dashboard (over HTTPS; on Android, Chrome; on an
iPhone, only the copy added to the Home Screen), install it if you like, go
to Settings and press **Turn on** under "Push to this device". The browser
asks for permission and then subscribes; **Test** sends one at once.
Allowing notifications for the app in the phone's own settings is not
enough: the page has to subscribe. So on a phone or an installed app that
does not receive pushes yet, a strip above the list says so, with **Turn on**
(the same thing) and **Not now** (hidden on that device for 30 days).
**Turn on** reports success only once the desk lists the device. A browser
that still holds a subscription the desk no longer lists registers it again
by itself, without the strip, and when the browser replaces its
subscription the service worker subscribes again and tells the desk.

Brave has no push service of its own, only Google's, and ships with it
off, so no page can receive push in it until "Use Google services for push
messaging" (Settings, Privacy and security) is on. In Brave the card says
so before **Turn on**, with **Copy its address**: it copies
`brave://settings/?search=push%20messaging`, which opens the settings
filtered to that toggle (a page cannot open a `brave://` address itself).
Firefox (Mozilla's push service) and Safari (Apple's) need nothing of the
kind.

When **Turn on** fails, the card says what to do and keeps the browser's
own words; in Brave with the setting off, that is "Registration failed -
push service error". **Copy logs** (in the card's heading,
and on the failure) copies a report to send with a problem: the browser,
its permission and service worker state, each step of the last Turn on
with its error, and the desk's devices and the tail of `push/log`, which
records each subscription, each push a device took (`sent`) and each
failure. It holds no push endpoint, only its host: the log masks endpoints,
even inside a push service's error. Where the browser will not copy, the
report is shown to select by hand.

- What is pushed is the `notify.push` setting: `off`, `away` or `always`,
  per class. Built in: blocked questions, always. To add done reports:
  `agent-desk pref set notify.push always --class done`.
- Tapping a notification opens the item. Once the item is answered, read or
  dismissed anywhere, a second push closes the notification.
- The machine that serves the dashboard sends the pushes, for events
  written there and those it merges in from other machines. Subscriptions
  and its key pair live in `~/.agents/desk/push/` (owner-only), not in the
  event log, so they do not travel with a merge. `push/log` there records
  every subscribe, unsubscribe and removal, every device dropped because the
  push service called it gone, and every failed push, with the device's id
  and label: start there when a phone stops getting notifications.
- Messages go through the browser maker's push service (Google's, for
  Chrome) encrypted end to end (RFC 8291): the service sees when a push
  happens, not what it says. The desk signs its requests with its own key
  (VAPID, RFC 8292); the contact it gives the service names this software,
  not you, unless you set one:

      [push]
      subject = "mailto:you@example.net"   # optional
      off = true                           # stop pushing, keep the devices

- A device the push service reports gone is dropped. The Settings page lists
  every subscribed device, with its last push and a Remove button.
- Chrome expects every push to show something. A take-back that finds its
  notification already cleared shows nothing, which Chrome tolerates now and
  then; if Android ever shows "This site has been updated in the
  background", that is why.

`agent-desk open <id|path>` hands the item to `open_command`; without one it
opens `url` in the browser when `base_url` is set, and otherwise opens the
inbox scoped to the item's node. A notification click has no terminal to show
an error, so every `open`, what `open_command` printed to stderr and any
failure also go to `hooks.log` in the desk directory.

### Send to Telegram

A deliverable's files (the ones the dashboard offers as downloads: an APK, a
PDF, an archive) can go to your Telegram chat through a bot of your own,
with no other service. Make a bot with @BotFather, send it any message so
it may write to you, and put its token and your numeric user id (@userinfobot
tells you) in `telegram.toml` beside `config.toml`, readable only by you
(`chmod 600`; the desk refuses the file otherwise, since it holds the token):

    bot_token = "123456:ABC..."
    chat_id   = "123456789"
    auto_send = [".apk"]       # these go as soon as a deliverable carries one
    # api_id   = 1234567       # an app of yours from my.telegram.org: with
    # api_hash = "0123abcd..." # both, files up to 2000 MB (MTProto)

- The **Telegram** button beside a deliverable's download buttons sends all
  of its files, each with the deliverable's title, its caption, the node and
  a link to the item (with `base_url`). Taking the files this way reads the
  deliverable, as downloading does. The button shows only on a machine with
  `telegram.toml`, and the files go from that machine. `agent-desk telegram
  <id>` does the same from a shell, and `agent-desk telegram --test` sends a
  test message.
- **auto_send** names file extensions (`.apk`, `.tar.gz`) whose files go as
  soon as a deliverable carrying one is filed. Each machine sends only the
  deliverables filed on it, so several machines with the same
  `telegram.toml` never send one twice. A failed send is tried again after
  30 seconds, 2 minutes and 10 minutes; each try goes to `hooks.log`.
- **Size limit.** Without `api_id` the desk talks to Telegram's HTTP Bot
  API, which takes files up to 50 MB. With `api_id` and `api_hash` (create
  an app at my.telegram.org; any app of yours will do) it speaks MTProto,
  Telegram's own protocol, as the same bot, and files up to 2000 MB go.
  Then everything goes that way, messages and small files too, so one path
  is used and `telegram --test` checks it. The bot logs in once; its session
  is kept in the store's directory as `telegram-<bot id>.session` (mode
  600), and sends take turns on it. A file over the limit is not uploaded:
  a message names it and links to the item instead. `max_upload_mb` lowers
  the limit; `api_url` names a [local Bot API
  server](https://github.com/tdlib/telegram-bot-api) for the HTTP path.
- A store other than `~/.agents/desk` without its own `AGENT_DESK_CONFIG`
  reads no `telegram.toml`, as it runs none of your hooks.

## Settings

A **setting** is a named value that the desk looks up for each event. You
set it for a **scope**: everywhere, or one project, run or node path. A
notification setting can also be set for one **class** of event:
`ask-blocked`, `stopped` (an agent stopped by an error), `reset` (an unused
limit reset about to expire), `ask-default`,
`response`, `deliverable`, `tell-notify`, `tell` or `done`.

    agent-desk pref set deliver.behavior queue --scope example-proj
    agent-desk pref set notify.remote always --class ask-blocked
    agent-desk pref unset notify.remote --class ask-blocked
    agent-desk pref show example-proj/rerun-nov/coord   # each value, and where it comes from

The settings:

- `deliver.behavior`: `steer` or `queue`, the behaviour of a message sent
  without `--behavior`. `interrupt` is refused here: it cancels the agent's
  work in progress, so it is only ever chosen for one message.
  It covers only what the desk delivers. Messages agents send each other
  through Paseo follow Paseo's own `agents.defaultSendBehavior` (unset:
  `queue`); the global Settings page shows it under this one, as
  **Messages from other agents**, and sets it on the machine serving the
  dashboard with `paseo daemon config set` (or `unset` for `queue`), which
  reloads the running daemon. `interrupt` is refused there too.
- `notify.desktop`: `none`, `origin` (the machine the event was written
  on), `all`, or host names separated by commas.
- `notify.remote`: `off`, `away` or `always`, for a channel that reaches you
  away from your desk, such as your phone.
- `notify.remote.dest`: free text handed to that channel.
- `notify.push`: `off`, `away` or `always`, for Web Push to the devices
  that turned it on (see Push to your phone).
- `auto-continue.main` and `auto-continue.subagents`: `on` (the built-in
  value) or `off`, whether a main agent or a subagent stopped at a usage
  limit resumes when its quota returns. An agent reads them at its node; see
  Auto-continue defaults under Agents out of quota.
- `codex.rotation`: `on` or `off` (the built-in value), whether a machine
  switches Codex to another signed-in account when the active one runs out.
  It is read globally only; see Rotation under Codex accounts.
- `quota.reserve`: the accounts that keep a share of their quota for your
  own chats, and how much (`off`, the built-in value). It is read globally
  only; see Quota reserve under Agents out of quota.
- `codex.gate` and `codex.programs`: the machine whose programs use this
  one's Codex accounts, and which program may use which (`off`, the built-in
  value). They are read globally, on the hub; see The Codex gate under Codex
  accounts.
- `codex.push`: the machines whose Codex logins the sync hub keeps, by name
  and separated by commas (`off`, the built-in value). It is read globally;
  see One login for every machine under Codex accounts.
- `bin.days`: how many days the recycle bin keeps what you delete before
  erasing it, 1 to 365 (7, the built-in value). It is read globally only;
  see Deleting from the desk.
- `paseo.share`, `codex.share` and `claude.share`: `on` or `off` (the
  built-in value), whether the other machines copy the sync hub's Paseo,
  Codex or Claude Code settings. They are read globally, on the hub; see
  The hub's settings on every machine under Desk sync.
- `resets.auto-use`: `on` (the built-in value) or `off`, whether the desk
  uses a limit reset in its last hour. It is read globally, on the
  hub; see Unused limit resets.
- `sweep.daily`: `on` or `off` (the built-in value), whether every machine
  cleans up its old sessions and replaced app builds once a day. It is read
  globally; see Storage.
- `resource.slots`: how many of a limited thing may be in use at once on each
  machine (`emulator=1`, the built-in value). It is read globally; see
  Resource slots.

For one event, the first match wins:

1. what the message itself asks for (`--behavior`);
2. a `pref` at the event's node, then at each parent up to the global
   scope. At one scope a setting for the event's class beats one for any
   class, and a nearer scope beats a farther one whatever the class;
3. the config file's defaults, a class's table before the general one;
4. the built-in values: steer; desktop notifications on the origin machine
   for everything but a plain `tell`; remote notifications only for blocked
   questions and responses, and only while you are away; pushes for
   blocked questions.

Overrides are `pref` events in the store, so they merge between machines and
keep their history. Only you write them: `pref set` from an agent session is
refused. Defaults go in `config.toml`:

    [defaults]
    "notify.remote.dest" = "example-chat"
    [defaults.class.ask-blocked]
    "notify.remote" = "always"

## Project sets and the focus

A **project set** is a name and a list of path prefixes. A prefix is
usually a project (`agent-desk`), but it can be any path on the desk, such
as one run (`private/linear-finetune`); it matches whole path segments, so
`site` does not take in `site-old`. The **focus** is one set, or none.
While a set is focused, the desk shows you only what is under its
prefixes, and notifies you only about that, so you can work on a group of
projects without the others pulling at you.

    agent-desk sets                          # list them; * marks the focused one
    agent-desk sets define work agent-desk caap private/linear-finetune
    agent-desk sets define work agent-desk   # defining again replaces it
    agent-desk sets delete work
    agent-desk focus work
    agent-desk focus                         # the focus, and what it hides
    agent-desk focus off

What the focus changes:

- `show`, the inbox and the dashboard list only the items, runs, tasks,
  Needs you entries and Out of quota agents under the set. The desk's own
  items (a screen lock request) still show. `show --unfocused` ignores the
  focus; `show --mine`, an agent's own view, never uses it.
- Notifications on every channel (desktop, remote, push) are raised only for
  items inside the set. An item outside is still stored and stays unread;
  when the focus ends it simply shows again. It is not notified then, which
  would bring a flood at once.
- `show` says on stderr what the focus hides ("4 hidden: 1 waiting on
  you"), and the dashboard shows it beside the focus.

Nothing else changes: agents write, ask and receive your answers as usual,
and you can still open any item by its id.

The focus is one for the whole desk, not per device, because it governs
notifications: the phone and the laptop agree on it. Sets and the focus are
events (`projectset` and `focus`), so they merge between machines and the
latest wins. An agent session may define sets but may not change the focus,
which is yours, as settings are. Deleting the focused set turns the focus
off. A machine running an older agent-desk skips these events when it
merges and takes them in once updated.

## Deleting from the desk

`delete` takes a path off the desk: a role with every role nested under it,
a run (`project/run`) or a whole project. Everything there goes: items,
slots, tasks, messages, settings scoped to it, and the marks that name
them (read, pinned, answered). Content filed elsewhere that answers to it
stays, such as a `tell --re` from another role.

    agent-desk delete agent-desk/old-run --dry-run      # what it would take
    agent-desk delete agent-desk/old-run --why 'a dead end'
    agent-desk bin                                      # what the bin holds
    agent-desk bin restore agent-desk/old-run           # or by its id
    agent-desk bin purge agent-desk/old-run             # erase it now
    agent-desk bin empty --dry-run                      # everything the bin holds
    agent-desk bin empty --yes                          # erase it all, for good

The dashboard does the same: **Delete** on the page of a project, run or
role (`SPC d D`) shows what it would take and asks you to confirm, and the
**Bin** page (`SPC o b` or `g b`) lists the deletes with Restore and Delete
now.

- **The recycle bin.** What you delete moves to the bin, where no view sees
  it, and is erased `bin.days` days later (7 unless you set it, see
  Settings); its attachments go then too. Until then a restore brings it
  all back; `bin` shows the date, the Bin page the time left. After it a restore is
  refused, even in the hour before the erasing pass runs.
- **Emptying it by hand.** `bin empty` erases every delete the bin holds, on
  every desk once synced, and cannot be undone. Alone it lists them and
  stops; `--yes` goes ahead. With a path (`bin empty agent-desk/old-run`) it
  takes only deletes that lie wholly at or under it, so not a forgotten
  session, which names no path. Without a path, forgotten sessions go too.
  Only you can empty the bin; an agent may only use `--dry-run`. The
  sessions `sweep` put away have a bin of their own, which this leaves
  alone.
- **Every machine.** A delete is an event, so it reaches every synced desk
  and each one moves the same events to its own bin. A restore and a purge
  travel the same way. Once erased, a copy that arrives later (from a desk
  that had not synced, or a merged snapshot) is refused, and so is any copy
  older than the delete while the bin still holds it.
- **A role still held.** If an agent still holds a role under the path (it
  joined, has not left and has not filed its done report), the delete warns
  and needs `--force`. The agent can keep working: its next write there is
  newer than the delete, so the role starts afresh with it.
- **Who may delete.** You may delete anything. An agent may delete only a
  role it holds, with the roles under it, and restore only what it deleted
  itself; erasing early is yours alone.

Deletes are `bin` events at `_desk/bin`. A machine running an older
agent-desk skips them when it merges, and so keeps the deleted events until
it is updated.

### Single items

`delete --item` takes questions, notices, done reports, deliverables, tasks
and messages by their ids, and leaves the rest of their role alone:

    agent-desk delete --item t-k2m9 b-4c2d --dry-run    # each item, and what goes with it
    agent-desk delete --item t-k2m9 b-4c2d --why 'filed twice'
    agent-desk delete --item q-7f3a --thread            # the question and all that hangs from it
    agent-desk delete --item q-7f3a --only              # the question; its replies stay
    agent-desk bin restore t-k2m9                       # brings back that whole delete

- **Exact ids.** An id is given as the desk prints it (`q-7f3a`) or in full.
  Part of an id, a wrong kind letter or a path is refused, and so is an id
  that also fits something in the bin (give the full id). `delete` without
  `--item` never takes an id for a path. If one id is bad, nothing is
  deleted.
- **What goes with an item.** The marks naming it (read, pinned, deferred,
  delivered), a question's answer, a task's states. Its attachments wait in
  the bin with it. Slots are emptied with `clear` instead.
- **What hangs from it.** Replies, responses, and a task's steps. If there
  are any, the delete is refused until you say `--thread` (take them too,
  with their own replies and steps) or `--only` (leave them, without what
  they refer to). `--thread` takes the id its thread starts with; for a
  reply further down, the error names that id.
- **Warnings.** These need `--force`: a pinned item, a question still
  waiting for an answer, a task being worked on, a message its agent has not
  received (it never will), a deliverable, question or done report whose
  older version would become current again, and more than 20 items.
- **Who may delete.** You may delete anything. An agent may delete only
  items at a role it holds or one under it, and nothing you wrote: not your
  messages, tasks or answers. Its dry run shows the plan all the same, so it
  can hand you the command.
- **Other desks** take the same items to their bins once synced, and refuse
  late copies, as for a path. With `--thread`, a reply written elsewhere
  before the delete goes to the bin when it arrives; one written after it
  stays. A machine with an older agent-desk keeps the items until its first
  write after the update.

## Forgetting a session (/nohistory)

`agent-desk forget` erases a session, and every agent it started, from this
machine. The `/nohistory` skill runs it for the session you type it in.

    agent-desk forget <session|paseo-id> --dry-run   # what it would take
    agent-desk forget <session|paseo-id>             # into the bin
    agent-desk forget <session|paseo-id> --perma     # for good

**What it takes.**
- **The agents:** the session, and the agents it started at any depth. A
  child is found by its Paseo parent label, or by a session the desk saw name
  a forgotten agent as its parent.
- **Desk events:** those the agents filed, and everything at nodes only they
  ever held (your messages to them, slots, tasks, notes for agents). At a node
  another session held too, only the agents' own events go.
- **Paseo:** their agents (`paseo agent delete`, after a copy of the record
  goes to the bin).
- **Claude Code:** the transcripts, subagent folders, file history, session
  env and debug logs.
- **Codex:** the rollouts, and those of the subagents and approval reviewers
  the session started, which Codex deletes with it; also through Codex's own
  delete, which clears its index.
- **Antigravity (agy):** the conversation, its brain folder and annotations,
  and those of the subagents it started, in `~/.gemini/antigravity-cli` and
  each account's folder under `~/.agy-*/`; also through
  `agy conversations clean`, which clears agy's summary and search index.
- **agent-quotas and care-takers:** auto-continue and keeper registrations,
  and care logs.
- **Run folders:** the long-run-handoff folder `~/.agents/runs/<project>/<run>/`
  of each run they held nodes in. A folder is kept, and the dry run says
  why, when another agent still holds a node in the run or a Paseo agent
  works in it.
- **Shared logs:** every line that names one of their session or Paseo ids
  goes from the Claude, Codex and agy prompt histories, agy's ACP logs, Paseo's and agent-quotas'
  daemon logs, and the desk's delivery, hook and push logs. The logs are
  rewritten in place, so a daemon writing one keeps writing to it; a line it
  writes during the rewrite may be lost.
- **Per-agent files among many:** Paseo's creation and request records, and
  the agent-sessions hooks' per-pane state, that name them.
- **JSON state:** their entries in the desk's JSON state (care-takers,
  dismissals) and the rows naming them in Claude Code's plugin store: map
  keys equal to an id, list items that mention one, and lines that name one
  inside a multi-line string.

**The bin.** The desk events go to the desk's bin under a *forget*. Its
record, which reaches the other Mac, names the events only by hashed ids: no
path, title, reason or author. Each desk finds its own copies by hashing
their ids. Everything else waits in `<store>/forgotten/<id>/`, on this
machine only. The bin lists it as "a forgotten session", and
`agent-desk bin restore <id>` puts it all back:
- the files where they were, unless something is there again;
- the log lines at the end of their logs;
- the desk events.

A deleted Paseo agent comes back with `paseo agent import <session>`. A
restored agy conversation is back on disk but not in agy's index. Entries
cut from the desk's JSON state stay in the bin folder. Both parts are erased
after `bin.days`, or at once with `bin purge` or `--perma`.

**A session still running** cannot be erased: its harness would write its
transcript again. Such a forget is queued (`<store>/forget-queue/`), and the
desk server's forget loop, which looks every minute, carries it out once
every agent it covers has stopped:
- a Paseo agent when its turn has ended (deleting it then stops its
  process);
- a Claude Code session when its process has exited;
- an agy session when its conversation has been quiet for 3 minutes;
- any other session when its transcript has been quiet for 3 minutes.

`--now` skips the wait.

**Who may forget.** You may forget any session. An agent may forget only
itself, with the agents it started, and only into the bin. It may use
`--perma` only when the last message you typed in its transcript was
`/nohistory --perma`. agent-desk reads only Claude Code and Codex
transcripts for that, so an agy agent cannot use `--perma`.

**Out of reach:**
- copies the model providers keep;
- commits and pushes, files the session edited, and memory files;
- backups;
- the other Mac's files, if part of the work ran there.

Run `forget` on each Mac where the session left files.

## Storage: cleaning up old sessions

Transcripts of finished agents pile up, and so do app builds filed as
deliverables. A **sweep** clears them. The dashboard's **Storage** page
(`SPC o d`) shows what each kind takes on the machine that serves it, what a
sweep would take now and why the rest stays; it has the switch for a daily
sweep (`sweep.daily`, off until you turn it on) and **Clean up now**.

    agent-desk sweep --dry-run [--verbose]   # what would go; --verbose: why the rest stays
    agent-desk sweep                         # do it
    agent-desk sweep list                    # the sessions in the sweep bin
    agent-desk sweep restore <session>       # put one back, with what it started

What goes:

- **Workers**, 14 days after their last use: Codex and Claude Code subagents,
  Codex's approval reviewers, and one-off `codex exec` runs.
- **Finished sessions** of Codex and Claude Code, 30 days after their last
  use: those whose Paseo agent was archived at least 30 days ago, or that have
  none.
- **Antigravity conversations**, 30 days after their last use.
- **Replaced app builds** (APKs) of deliverables with a `--key`: the two
  newest versions stay, an older one goes 3 days after it was replaced, unless
  it is pinned. Other attachments keep their own rule (next section).

What never goes:

- a session pinned in Paseo: its workspace is pinned, or lies under a pinned
  one, or the agent that started it is pinned. Archived ones count too, and
  so do pins in Codex and Antigravity;
- a session whose Paseo agent is not archived;
- a session that is running, or whose files a program has open;
- whatever a session of these three kinds started, at any depth;
- a session that started one that stays, and a subagent whose transcript does
  not say what started it.

If anything that would tell cannot be read (Paseo's workspaces or an agent's
record, Codex's or Antigravity's index, the list of open files), the sweep
takes and erases no session, and says why on the Storage page.

**The sweep bin.** A session's files first get a second name in
`<store>/swept/<id>/`, are listed there, and only then are deleted through the
tool itself, so its own session list stays right. They are erased after
`bin.days`; the space is free only then. Before that, `sweep restore` brings
them back, and the next sweep puts back by itself what you have pinned,
unarchived or reopened meanwhile. A restored Codex or Antigravity session has
its transcript again, but may be missing from the tool's own list. Once
erased, a session can no longer be resumed or searched. Builds are deleted at
once.

A sweep leaves the desk's notices, answers and tasks alone, and Paseo's
records too: an archived agent stays listed there, without a transcript to
resume. To erase a session everywhere, see Forgetting a session. Only you
sweep; an agent may look with `--dry-run`. Each machine sweeps its own disk,
for at most 20 minutes at a time, and goes on the next day.

## Attachments are temporary

Attachments are copies kept for reading, not an archive. Once a day, at the
first write, the desk deletes the file of every item that is

- read, or for a question answered or dismissed, at least `media_keep_days`
  (default 30) ago: the clock starts when you deal with the item, not when it
  was filed, so one you read late keeps its files as long as any other, and
- not pinned.

A file several items share stays while any of them keeps it, and a file no
item names is deleted after a day (an `ask` that failed after copying it).
The item itself stays, and says its attachment was deleted. Pin an item to
keep its files; `media_keep_days = 0` keeps every file. To run it now:

    agent-desk gc --dry-run         # list what would go
    agent-desk gc [--days N]        # delete

Links to attachments in the rendered ledger point at the stored file, so
they stop working once it is deleted.

## Tasks, and work deferred for quota

A task is a work item at a node (display id `w-...`), in one of the states
open, started, later, deferred, done or dropped. Both later and deferred are
"not now"; they differ in what brings the task back:

- **later** (the dashboard's Defer, `task defer`, `task add --defer`): it
  waits for you or an agent to undefer, start or launch it. The quota nudge
  and `launch --deferred` leave it alone. Its chip reads "deferred".
- **deferred** (Defer for quota, `task defer --quota`, `task add --quota`): it
  waits for quota to spare, as described below. Its chip reads "for quota".

An open task shows both Defer buttons. The one that would change nothing is
disabled, and hovering it says why: Defer on a later task, Defer for quota
on a deferred one. Deferring a started task tells its agent to stop at a
safe point and say on the task what is done and what is left; an agent
launched on it later is pointed at that thread.

 Desk tasks replace a `TASKS.org`
checklist: agents keep theirs with `task add`, `task start`, `task done`;
the node panel shows "Tasks: 3 of 7 done" with the open ones, then
**Recently finished**: the tasks done or dropped in the last 12 hours, each
with the first line of its note (the menu beside it, or `SPC t n`, goes back
from the last hour to the last week, kept per device). `show` lists the ones
still active.

An agent must say what it files and how it finished: `task add` refuses an
agent's task without `--brief` (a short summary of what and why; a step
under `--parent` may go without), and `task done` and `task drop` refuse
one without `--note` (how it was done and checked, or why it was dropped;
`--note -` reads stdin). The dashboard shows that note on the task, as "How
it was done" or "Why it was dropped". The user, at a shell or on the
dashboard, needs neither.

- `--type` says what it is: `task` (the default), `bug`, `feature`, `idea`
  or `chore`.
- `--parent w-...` makes it a step of another task, so a milestone holds
  its items. The parent's page in the dashboard lists its steps, finished
  ones too, with a box to mark each done.
- `--steps` files the task and its steps in one call: stdin holds one step
  per line (blank lines and list marks such as `-`, `1.` or `[ ]` are
  dropped), the brief comes from `--brief TEXT`, and the output is the
  task's id, then each step's id and title. Steps of a task filed with
  `--defer` are parked with it; `--quota` does not take steps.
- `task done w-... --note '...' --start w-...` (or `task drop`) finishes one
  task and starts the next in one write.
- A started task is marked **stale?** (on the dashboard, in `task list` and
  in `show`) when it may no longer be worked on: the Paseo agent that
  started it is archived or closed, another session holds its node now (a
  takeover or a leave), or nothing happened about it for a day (no state
  change, message or response on it). Starting it again, by anyone, clears
  the agent part; any message or response on it clears the day.
- `--tag ui --tag phone` (or `--tag 'ui, phone'`) adds free tags beside the
  type: lowercase, a letter or digit then letters, digits, `. _ / -`, at
  most 12. `task tag w-... desk` and `task untag w-... phone` change them
  later without touching the task's state or note.
- `task title w-... 'New title'` renames a task, keeping its state and note;
  the new title shows everywhere. A task the user files without a title
  (below) is titled by its details' first line and marked untitled until an
  agent names it this way.
- `task list --type bug` keeps one type, `--tag ui` one tag; `task list --org [--all]` prints
  the checklist as org, one heading per node and subtasks indented
  (`[-]` started, `[X]` done, dropped ones struck out with `--all`), for a
  human or a compaction recovery that wants one file.

**The Tasks page** (the list's Tasks heading, `g c` here, `g C` everywhere, also
`SPC o t`/`SPC o T`) lists every task under the current path, grouped by
node with subtasks under their parent. Filter by Open, Finished or All, by
type, by tag (the dashed `#tag` pills; a row's own tags filter too), and by
search (`/`, which also matches `#tag`). A task's tags are edited in its
expanded row, which also shows its images as thumbnails and its other
files as links; a row with files says so ("2 images"). Clicking an image
here, on a task's page or in a conversation opens it over the page: `h` /
`l` (or the arrows) step through the item's other images, Esc, `q` or a tap
beside it closes it, and ⌘-click opens it in a tab instead. Hovering a
thumbnail previews it larger, and an image attached in a message box shows
as a thumbnail on its chip, previewed on hover and opened by a click. Every
tooltip on the page is the desk's own card: what the control does, the
details below it, its key, and for a disabled one why it cannot now. On a
phone, hold an element to see its card, or tap a disabled control to see
why; the card stays until your next touch, and a held link still opens the
phone's own menu. The box checks a task off (Undo in the toast)
or reopens it (asking what is still wrong, see below); clicking its title shows its brief with Status, Start, Drop (its arrow drops with a reason: Inconclusive, Not worth it, or your own, which becomes the drop note its agent is told; `, x` on a task's page)
and Full page (the task on its own page, with its conversation). **New task** (`c` or `SPC n t`, or "+ New" on a node page) files one at any
project, run or agent: where it goes (a picker asks first, its filter focused,
the node the form starts at, then the nodes you filed tasks at lately, then
the rest; a run or project that holds a single agent is left out, since that
agent's path names it; see [keyboard.md](keyboard.md), "Filing a new task"), details (the
box focused next), a title, a type, an optional parent, files (pasted
anywhere in the form, dropped on it, or Attach) and tags. The files stay on the task and go with
the message to its agent, which gets their paths. The title may be left out
when there are details or files: the message to the agent asks it to name
the task (`task title`). The message also asks it to split a task with
several parts into steps under it (`task add --parent`), and to finish with
a note saying how it was done.
Where it goes (At), Discard and File it sit in a bar right under the details,
which sticks to the bottom of the screen while the rest of the form runs
below it, so a phone shows them without scrolling, keyboard up or not.
Under At it names who gets the message about the task: the account and model
of the agent working there ("To Claude work · Opus 5.5 High"), or that no agent
works there.
The form is a draft as you type, saved in the browser and on the desk like a
message box's, so closing it (Esc twice, C-g) or switching devices loses
nothing. Unfiled drafts are listed under **Drafts** at the top of the Tasks
page; one opens back into the form, Discard throws it away (Undo brings it
back), and filing drops it. The form's own Discard (`SPC i x`) throws away
the draft in it and closes the form; Close keeps it. Each New task starts a
draft of its own.
"Message its coordinator about it" (on by default) also sends a message
about the task, so an agent acts on it now (the agent responds on the
task itself, so its responses form the task's own conversation): to the
node's own agent, or,
for a project or a run (which no agent holds), to the coordinator working
under it, the newest one that has not filed its done report. The form
names that coordinator, and says in red when no agent works under the node,
so nobody would be told.

**Messages about a task** go to whoever works on it: the agent that last
started or changed it (`task start`), else the agent its `launch_command`
started once that agent has joined, else its author, else the agent at its
node, else the coordinator working under it (as above). The agent's
response threads under the task. **Status** (on an open task's page and its
row on the Tasks page; `, s`) sends such a message asking for a short
executive summary of where the task stands: what is done, what is in
progress, what is blocked or waiting on you, the next step
(`reply w-... --prompt task-status`; edit it by copying
`internal/prompts/task-status.md` into `~/.config/agent-desk/prompts/`).

**Your task changes reach the agent too.** When you mark a task done, drop,
reopen, start or defer it (on the dashboard, or with `agent-desk task` in a
shell outside any agent), the dashboard server tells the agent working on
it, found as above. It waits until you have made no task change for the
debounce (Settings, "Telling agents about task changes": on by default, 10
seconds, shared by every device), then sends one message per agent covering
all your changes. What it tells is each task's net change, so a change you
undo inside the debounce sends nothing. A message about one task threads
under that task; one about several goes to the agent's node. Reopen first
asks "What is still wrong?" (Enter with it empty reopens too); the note is
kept on the task and passed on. The toast names who is told and when. An
agent's own task changes, launches and tag edits tell nobody, and each
host's server tells only changes made on that host, so merged desks tell
a change once. A change made while no server ran is still told if the
server starts within 10 minutes of it. The wording is
`internal/prompts/task-changes.md`, overridable the same way.

A task deferred for quota waits for quota to spare. It carries a brief (stdin), and
optionally `--size S|M|L`, `--priority 1|2|3` (1 first), `--profile NAME`
(passed to the launcher) and `--cwd DIR` (default: where it was filed). The
dashboard's "Deferred for quota" section lists them; pick some and Launch,
or Launch top N (N is `max_launch`). From a terminal:

    agent-desk task list --deferred
    agent-desk task launch w-3k9d w-8f2a
    agent-desk task launch --deferred [<prefix>] [--max N] [--dry-run]
    agent-desk task prompt w-3k9d     # the prompt a launched agent gets

Launching runs `launch_command` under sh with the task as JSON on stdin
(`id`, `display_id`, `title`, `brief`, `path`, `project`, `run`, `role`,
`cwd`, `size`, `profile`, `priority`, `prompt`); the last line it prints is
recorded as the agent started, and the task becomes started. `prompt` is
`prompts/start-task.md`, a Go text/template; a file of that name in
`~/.config/agent-desk/prompts/` replaces it.

**The nudge.** Quota left in a window when it resets is lost. `agent-desk
task nudge`, run from cron every few hours, runs `quota_command`, which
prints `{"gauges": {"<name>": {"pct": N, "reset": <unix seconds>}}}`. When a
gauge matching `nudge_gauges` (default the weekly ones, `\.7d$`) resets within
`nudge_hours` (24) at most `nudge_below` (60) percent used, and deferred
tasks are waiting, it files one notice per window and reset at
`_desk/quota/nudge`, listing them.

    [tasks]
    launch_command = 'my-launcher'    # starts an agent; prints its id last
    max_launch = 3
    quota_command = 'my-quota-json'
    nudge_gauges = '\.7d$'
    nudge_below = 60
    nudge_hours = 24

`task add` reads stdin only with `--defer`, `--quota` or `--brief -`, so it
never waits on an agent shell's held-open stdin. An agent that files with
`--defer` alone is reminded on stderr that `--quota` is the one the launcher
picks up.

## The screen lock

An agent that must drive the GUI of the machine it runs on (click through an
app, type into a window, take focus) takes the machine's screen first, so you
know to keep off the keyboard, and two agents do not fight over it:

    agent-desk screen take --reason 'Clicking through the settings app' --for 20m
    agent-desk screen release
    agent-desk screen status            # who holds it, who asks, how long you have been idle

The lock is per machine and outside every project (its events are under
`_desk/screen/<host>`), so a worker may take it too. `take` grants it at
once when the screen is free, nobody asked first, and you have been idle at
least `[screen] idle_minutes` (30), or the take's `--idle` (a duration of at
least `1m`, such as `--idle 5m`; the request keeps it, so the server's own
grant below waits that long too): on macOS the HID idle time from `ioreg`,
elsewhere whatever `[screen] idle_command` prints in seconds (without one, it
is never granted unasked). Input while an agent holds the screen, and for 2
minutes after its hold runs out (not after it releases it), is the agent's:
an agent that clicked through its hold and asks again finds you as long away
as when it was first granted, not freshly back. Otherwise it files a request
in Needs you and exits 3. Once the screen is free and you have been away long
enough, the oldest request is granted, and its agent hears it as the answer.
The dashboard's server checks every minute, and so does `agent-desk screen
sweep`, which a take that files a request starts in the background (one per
machine; it ends when no request is left); every take checks too. So a
machine that runs no server still grants requests in turn. A
request nobody answers lapses after 2 hours (or a `take --wait`'s longer
`--timeout`), and the next take or sweep withdraws it from Needs you: an
agent that moved on never withdraws its own, and it would otherwise keep
every later request from that grant. You may approve a request at any time, whatever your idle time:
**Approve** or **Deny** on the dashboard, `agent-desk screen grant|deny
<q-id>`, or any answer, which approves it whatever it says (on the
dashboard, a toast says until when). Only Deny denies, and so does
dismissing the request (`d`, or `agent-desk read <q-id>`): a request set
aside unanswered would still be granted once you are away. To ask the
agent something first, **Ask** beside Answer (`s`) sends what you typed as
a message and leaves the request open. The answer reaches the agent as usual, with a line from
the desk saying what it did; `take --wait` also notices the grant itself.
After a denial the agent may not ask again for 10 minutes.

Approving never takes the screen from an agent that holds it, which may be
in the middle of a click. While another agent holds it, an approval (the
button, `screen grant` or any answer) puts the request next in line: it gets
the screen the moment the holder releases it (or you **Take it back**) or
its time runs out, ahead of any request you have not approved, and its
agent gets a message then. The toast, `screen grant` and the agent's answer
say so; the strip above Needs you lists who is next; the holder's `take`
no longer renews its hold; and an agent that runs `screen release` while
next in line gives up its place. A request filed while another agent holds
the screen says whom it waits behind and until when. If you have been away
long enough already, it will be granted without you when that hold ends, so
it notifies nobody (it still shows in Needs you); if it is still waiting
once the screen is free, because you came back, the next sweep raises its
notifications as usual.

To give it the screen later, say once you are done for the night, use
**Approve at…** (`a`; the buttons also sit at the end of the request, so a
long one needs no scroll back up): one tap on In 30 min, In 1 h or In 2 h,
or type a time such as 23:00, taken as its next occurrence. Once you have
approved one for a time, every later request offers that time (on any
device): a one-tap **At 23:00** button (`l`), and the time field filled in. From the terminal: `agent-desk screen grant <q-id> --at
23:00` (or an RFC 3339 time), at most 48 hours ahead. Until then the request
leaves Needs you and is never granted unasked, even while you are away; the
agent is told at once: its answer names the time, how long until then
and how long it may hold the screen, and tells it not to ask again or wait
with `--wait`; its `take` says the same and asks nothing new. At
that time it joins the line as if you had just approved it: it gets the
screen at once if it is free, else when the holder lets go, and its agent
gets a message. The strip above Needs you lists such approvals with
**Withdraw** (`agent-desk screen cancel <q-id>`), which tells the agent; it
must ask again.

A grant lasts `--for` (30 minutes by default, at most 2 hours); `take` again
renews it. While an agent holds the screen, the dashboard shows who, why and
until when above Needs you, with **Take it back**, which releases it (the
agent is not stopped). `[screen] banner_on` runs when an agent gets the
screen, with `AGENT_DESK_REASON` and `AGENT_DESK_SECONDS` set, and
`banner_off` when it lets go: point them at whatever tells you to keep off,
such as a banner across the screen. Each grant tells the agent to hold the
screen only while its automation truly needs focus or needs you away.
Either command gets 15 seconds; one still running then is killed with its
children, after a stack sample of each (macOS `sample`) is written to
`<desk>/screen/hang-<time>.txt` and noted in `<desk>/screen/log`. Hammerspoon's
`hs` command has hung there before, leaving `screen take` and `release`
processes behind for days; the samples are there to find out why.

## Resource slots

Some things a machine can run only so many of: two Android emulators can use
up its memory. The desk hands out slots for them, and an agent or a script
takes one first:

    agent-desk resource run emulator --reason 'UI tests' --wait --timeout 10m -- ./test.sh
    agent-desk resource take emulator --reason 'Trying the new screens' [--for 2h] [--wait]
    agent-desk resource release emulator
    agent-desk resource status [emulator] [--format json]

`run` holds the slot exactly as long as the command runs, and passes on its
input, output, signals and exit status. It needs no agent session. `take`
holds it for the agent session until `release`, the end of the session's
process, or `--for` (1 hour, at most 8); taking again extends it. Without a
free slot both exit **75** and say who has it. With `--wait` (an hour) or
`--timeout` they wait first, and are served in the order they came. A `run`
inside a `run` uses the same slot.

You set how many there are, in Settings (`resource-slots`, `SPC o e`) or
with:

    agent-desk pref set resource.slots 'emulator=1, emulator@bigmac=2, gpu=1'

A name you add there (`gpu`) is a new kind of slot; `=0` allows none. Agents
cannot change it. Slots are per machine, and who has them is kept in
`~/.agents/desk/resources/`, not as events.

An Android emulator that runs without a slot counts as taken, so agents that
do not ask are respected; **nothing stops it**. Which programs count for
another kind goes in the config, as globs for the program's file name, or for
its whole path when the glob has a slash:

    [resources.gpu]
    processes = ["train-*"]

## A step on filed files

The desk can run a command on each file of a kind that an agent files, and
show what came of it under the file. For example, to have a script check
every Android package:

    [[on_file]]
    name = "Check"
    match = "*.apk"                    # the file's name, in any case
    command = "/path/to/check \"$1\""
    resource = "emulator"              # wait for a slot of it first (see Resource slots)
    timeout = "10m"                    # default 15m, without the wait
    skip = ["example-proj", "other-proj/run"]      # projects, runs or nodes to leave alone
    waiting = "Waits until no other emulator is running."
    running = "Being checked."
    busy = "Not checked: other emulators were running all day."
    failed = "The check did not work."

- The command runs under `sh` with the file's path as `$1` (the desk's own
  copy, named by its hash; `$AGENT_DESK_FILE_NAME` is the name it was filed
  under, `$AGENT_DESK_ITEM` the item and `$AGENT_DESK_NODE` its node).
- The **last line it prints** is what the item shows. If it fails without
  one, the item shows `failed`.
- **When it is not its turn it waits**, and the item shows `waiting`. With
  `resource`, the desk takes a slot before it starts the command and frees it
  afterwards, and the step keeps its place in the queue. A command can also
  exit 75 to say "not now", and is tried again a minute later. After a day
  without a turn the item shows `busy`. The wait ends early when a newer
  version replaces the item, and goes on after a restart of the machine.
- The desk server runs it, on the machine the item was filed on, a few
  seconds after the filing. The filing never waits, and an agent's sandbox
  does not matter. Without a desk server there, nothing runs.
- Past `timeout` it gets a SIGTERM, and 30 seconds later it is killed.
- It runs once per file and item, on what agents file (questions, notices,
  deliverables, done reports), not on what you attach. Items older than an
  hour are left alone, so a new entry does not run on old files.
- Its other output goes to `~/.agents/desk/hooks.log`. A change to the config
  counts from the next file on.

## Secrets

An agent that needs a password or a token asks for it on the desk, and
never sees it:

    agent-desk ask --secret vps-sudo --blocked --title 'Password for vps (sudo)' <<'Q'
    To run the hardening steps on vps with sudo.
    Q
    agent-desk secret run vps-sudo --stdin -- ssh vps sudo -S apt-get upgrade -y
    agent-desk secret run vps-sudo --env PGPASSWORD -- psql -h db ...
    agent-desk secret list               # the ones on the desk, and whether you may use them
    agent-desk secret forget vps-sudo    # done with it

**Giving it.** The question has a password field, never kept as a draft or
autofilled, with how long it lasts (**7 days** preselected; 1 hour to 30
days, or until you revoke it) and **Approve each use**. Give it sends the
value to the login Keychain of the machine the agent runs on: one item per
secret, service `agent-desk-secret`, account the name. Answered on another
machine's dashboard, it goes there directly, server to server over the
desk-sync link (HTTPS on the tailnet, with the sync token), and is never
written on the machine you typed it on. If that machine cannot be reached,
nothing is saved. The desk keeps only that it was given, to whom and until
when: the value never becomes an event, so desk sync, the org files,
notifications, Telegram and backups never carry it. The dashboard's request
log, which an error report includes, shows it as `[hidden]`.

**Using it.** `secret run` hands the value to the command, on its stdin
(followed by a newline) or in one environment variable, and redacts it from
the command's output, so it stays out of the agent's transcript. The
command's exit status is `secret run`'s. Only agents run it: from your own
shell it refuses, since the value is yours to read in Keychain Access.

**Who may use it.** Only the agent that asked (its Paseo agent, else its
session). Another agent's first use files a request in Needs you showing
the full command, and `secret run` exits 75 until you answer; once you
approve, that agent may use it until it ends, without you typing it again.
With **Approve each use**, every use asks, for that exact command, and an
approval runs it once. An agent that asks for a secret held by another is
told to use it instead: its first use asks you.

**Ending.** The **Secrets page** (`g k`, or the link under the password
field) lists every machine's secrets: who holds them, until when, how often
and with which command they were last used, with **Revoke**. Revoking
deletes the value from its machine's Keychain at once, or, if that machine
cannot be reached, stops every use there and is deleted when its desk
syncs. At its end of life the desk server of its machine deletes it and
marks it expired; an agent asks again with `ask --secret` if it still needs
it.

**What it does not protect against.** Every agent runs as you, so a
determined process could read the Keychain item itself (`security
find-generic-password`). The desk stops an agent from using another's
secret by mistake, keeps values out of transcripts and logs, and lets you
see and end every use; real isolation needs the agent to run as another
user, or Approve each use.

## Agents stopped by an error

Above Out of quota, the dashboard's **Stopped by an error** section lists
the Paseo agents whose last turn failed: Paseo keeps the error in the
agent's record (`lastError`) until its next turn starts, so an agent listed
here has done nothing since. Each card shows the error; a login error (the
account is logged out, or its login expired or was refused: "Not logged in ·
Please run /login", an expired OAuth token, a refresh token already used) is
marked **logged out**, since only you can log the account in again. Agents
at a usage limit stay under Out of quota. A card has the same Archive,
Replace, Ask parent and Dismiss as there, and **Resume** (`c` in the
section), which tells the agent to carry on with the turn that failed
(prompt `internal/prompts/resume-agent.md`; for a login error, press it once
the account is logged in again). Resume restarts a Codex agent's process
first, because Codex keeps the tokens it started with; one with
auto-continue on needs no Resume at all once its login is back (see "After
a sign-in" under Codex accounts). From a terminal, `agent-desk quota list`
lists these agents too ("stopped by an error: ..."), and `agent-desk quota
resume <paseo-id> [--dry-run]` resumes one.

When agent-quotas resumes the agent from a temporary error by itself (its
auto-continue, for an overloaded or failing API), the card says when the
next try comes and how many it has made: "retrying in 4m (1 of 5 tried)".
Once it gives up, the card says "automatic retries stopped": Resume is then
yours.

A **logged out** card also has **Log in…** (`l` in the section). It runs
Paseo's own login (`paseo provider login <provider>`) on the agent's
machine, for the agent's provider, so it logs that provider in for every
agent using it there. The card and the dialog name the account as
agent-quotas does ("Claude work", "Claude default"), so you sign in with
the right one; hovering the name shows the Paseo provider id. The dialog shows the sign-in link (Open, or Copy to
open it elsewhere). For Claude, the sign-in page then shows a code: paste it
and press Log in. For a device-code login, as Codex's, enter the code the
dialog shows on the page and press Signed in. Then **Resume it** tells the
agent to carry on. The code goes to the login process's input, never to a
command line, and the desk stores and logs none of it; closing the dialog
cancels the login, and one left open ends after 10 minutes. It needs a Paseo
daemon with provider login on that machine.

Once per failed turn, the dashboard server files a notice about it: under
the node the agent's session holds (else its nearest Paseo ancestor's), from
that node's holder, so Reply on it reaches the agent (or the parent running
it). Its notification class is `stopped`, which by default notifies like a
blocking question: the desktop card on the machine it happened on, the
remote channel when you are away, and Web Push always. Once the agent runs
again, the desk marks the notice read, which takes the notification back.
Only the machine the agent runs on does that: the desk sync brings its
notices to the other machines, which cannot see the agent. Cards and notices
name the agent by its Paseo title, or by its short id when the title has no
letter or digit (Paseo titles an agent after its first prompt, which may be
nothing but a code block's backticks). An agent on no desk node, or one that stopped more than a day before the server first saw
it, is listed but not told.

### Unused limit resets

A provider sometimes gives an account a one-time limit reset with an expiry.
An unused one is lost, and nobody warns you. Where
[agent-quotas](https://github.com/NightMachinery/agent-quotas) runs, the desk
does: it files a notice 24 hours, 3 hours and 1 hour before one expires, with
how much of the account is used and how to use the reset. The class is
`reset`, which is pushed by default. A newer notice replaces the last, and
they go once the reset is used.

- **In its last hour the desk uses it**, whether it is Codex's or Claude's, and
  tells you. By then waiting could only lose it. This cannot be undone; turn it
  off with **Use a limit reset in its last hour** (`resets.auto-use`). The hub
  must be awake in that hour. If a try fails, or the provider keeps the reset
  (some work only at a limit), the desk tells you and tries again every 5
  minutes; a repeat never spends a second reset.
- **Codex** lists its resets, so these need nothing from you.
- **Claude** tells other programs nothing about its resets unless they name
  themselves Claude Code. With `"limit_resets": true` under `claude` in
  agent-quotas' configuration, agent-quotas does that (undocumented, so it can
  stop working): resets then list themselves, and **Use reset…** on the quota
  page uses one after asking. Otherwise,
  see and use them on claude.ai (Settings > Usage) or with `/limit-reset` in
  Claude Code, and enter one when you get it, so that the desk reminds you:
  `agent-quotas resets add claude:default --expires '2026-01-31 09:00'`.

With desk sync, only the hub does this.

### Every machine's stopped agents

Stopped by an error and Out of quota (below) list the stopped agents of every machine the desk syncs with,
not only the machine whose dashboard you are on. Another machine's card says
**on <host>** before its provider, and its buttons (Resume, Log in, Ask parent,
Replace, Archive, Auto-continue) run on that machine, as if pressed on its
own dashboard; the dashboard waits for that machine's answer (up to a minute
and a half) and shows it. Dismissing stays this dashboard's own. Replace
offers this machine's providers and quota, and the agent's machine starts
the new agent, so pick a provider it has too. The per-agent cache control
shows only for this machine's agents.

How it travels: each desk server sends its own list to the desks it syncs
with once a minute, and the answer brings back the lists the other side has
(a hub's own and those of its other peers), so a list is at most a minute or
two old. The request is held open like a sync read, and an action on that
machine's agent goes back down it. A machine that holds no request open is
asked directly when this desk syncs with it, and through the hub otherwise.
A list stops showing three minutes after its machine last sent one (it is
asleep, say); pressing a button for an agent of a machine that is not in
touch fails at once, and nothing is left to run when it wakes. Nothing of
this is written to the desk. Sync peers are trusted with it: a peer can
already deliver any message to this machine's agents, and an action reaches
only this machine's agents, through its own dashboard's code.
`agent-desk quota list` shows only this machine's agents.

The server sees only what Paseo records as a failed turn. Claude Code ends
some turns at an API error with an ordinary reply, which Paseo records as a
finished turn (agent-quotas reads such a reply for usage limits); those
stops are not listed.

## Paused agents

**Pause until reset…**, on an Out of quota card and on a node's coordinator
line (`SPC d p`), interrupts a Paseo agent's turn and leaves it alone until a
time you pick: its account's next weekly reset (the default), its next
5-hour reset, a number of hours, or a date and time. Until then nothing
automatic resumes it: no auto-continue, no retries after an error, no
keepalive pings. Then it is told to carry on. If the limit resets sooner
than scheduled, the pause ends sooner.

The dialog lists the agent's subagents, each with a box. Those with work in
hand are ticked; idle ones are folded away, since a pause would only wake
them later. A subagent's box takes its own subagents along. Each agent waits
for its own account's reset, and one whose account has no such limit needs a
time. A subagent you leave running wakes its parent when it finishes; the
parent is then stopped again within about two minutes.

The **Paused agents** section lists them, on every machine, with the paused
subagents inside their parent's card, and also the agents that the [quota
reserve](#quota-reserve) paused. For each: **Resume now** tells it to carry
on, **Resume all** does so for its subagents too, parents first, **Change…**
moves the end, and **Unpause silently** ends the pause without a message.
With focus in the section, the localleader keys are `c`, `C`, `w` and `u`; `o`
opens the agent's node.

**A message to a paused agent** wakes it and ends its pause. Within a couple
of minutes the desk files a notice at the agent's node that says so, and its
**Pause again** button (`SPC d P`) puts the agent back with the same end.

A started task reads **paused**, never `stale?`, while the agent that started
it is paused.

agent-quotas keeps the pauses, so they hold while the desk is not running;
`agent-quotas pauses` lists them in a terminal.

## Agents out of quota

Under Needs you, the dashboard's **Out of quota** section lists the Paseo
agents whose last turn stopped at a usage limit, with their provider, when
they stopped, their parent and subagents (marked when those are out of quota
too), the desk nodes their session holds (each a link to the node's page;
the agent's title links to its first node, or for a subagent with no node
of its own, to the node it works under, and `o` opens it), and, where the agent-quotas keeper runs, when its
account has quota again ("quota back in 2h 14m, at 21:30", or "quota
available now"; the tooltip names the account). Gemini agents (Paseo's
agy-acp, account `agy:<name>`) are listed too: agy reports its limit as an
ordinary "⚠ Individual quota reached" reply, which agent-quotas reads from
the end of the agent's Paseo timeline. Their quota time is when the pools
their model draws on reset; the account itself may still have room for
other models. OpenCode agents are listed too, under the seat their model's
provider names (account `opencode:openrouter`, shown as "OpenRouter"):
agent-quotas finds the failed turn in OpenCode's own records, and the seat's
quota time is OpenRouter's limit reset or, for a flat-rate plan with no usage
API such as Alibaba's Token Plan, the reset the error or its config gives
(see agent-quotas' docs/design.md, "OpenCode seats"). Under a node, it lists only the agents working
there: an agent belongs to every node its own session holds, or else to
those of its nearest Paseo ancestor that holds any, and it is listed under
each of them. For each:

- **Auto-continue** registers it to be sent `Continue.` when its own quota
  returns, or unregisters it.
- **Ask parent to reassign** (only when its parent still has quota) messages
  the parent: pick an account with quota left (the quota-management skill),
  start a replacement with the same role that takes over all of its desk
  nodes with one `agent-desk takeover <its Paseo id>`, recover the stopped agent's partial work, archive it, and look after
  its subagents.
- **Replace with a new agent** starts an agent through `[tasks]
  launch_command` (with an optional profile) that recovers the stopped
  agent's work, takes over all of its desk nodes in one step (`agent-desk
  takeover <its Paseo id>`, which also drops them from the stopped session;
  with several it then writes with `--node`), tells its parent and subagents, and archives it.
  **Replace…** opens a dialog listing every enabled, available Paseo
  provider (`paseo provider ls`), each with its account's quota where the
  keeper knows it ("work · quota left", "default · out of quota, back Mon
  15:00"). Picking a provider fills in its model and effort, both still
  editable: the stopped agent's own model and effort when the provider
  offers that model, else what you last started on that provider, else
  Paseo's first model at its default effort. The dialog preselects a
  provider with quota that offers the agent's model on another account
  (Claude to Claude (Work)), else the one you last used, else the first with
  quota. The `[quota] profiles` show as presets. The dashboard remembers
  your last choice per provider in the browser. The keyboard command is
  `quota-replace` (`SPC SPC` or `M-x`).
- The id icon copies its Paseo id. To copy several, select them (the list's
  Select mode shows a checkbox on each; ⌘/Ctrl-click a card also selects it,
  and shift-click a range), then **Copy Paseo IDs** copies the selected ids,
  one per line.
- **×** dismisses it: hidden until it runs and stops again. "Show N
  dismissed" brings dismissed ones back into view, each with an undo.
- **Archive** archives it in Paseo (`paseo archive`, after you confirm), so
  it leaves the list for good, at once and on every open page. Messaging it from the desk revives it. The
  keyboard command is `quota-archive`.
- **Care-taker…** starts one agent that covers its urgent and routine work
  until its quota returns, for it alone or for every agent you selected; see
  [Care-takers](#care-takers).

### Quota reserve

Your own chats (the Claude and Codex apps, claude.ai, a terminal) never run
through Paseo. The setting `quota.reserve` keeps the last share of some
accounts' quota for them: past it, the account counts as spent for every
Paseo agent.

    agent-desk pref set quota.reserve 'codex:cis, claude:work=15, codex:fm/weekly=20'

Name accounts as agent-quotas does (`agent-quotas status`). A bare name
keeps 10% of each window (5h and weekly); `=15` keeps 15%; `/weekly=20`
sets one window apart. `codex:all=5` is every Codex account,
`codex:cis@scion=5` one machine, and `codex:cis@vps.bot=0` one app at the
Codex gate there (The Codex gate, below). `~2026-12-31T18:00Z` at the end of an
entry lets it end by itself. The most specific entry counts: an app's before
a machine's, a machine's before an account's, an account's before `all`, a
window's last. It does not matter who used the rest. The global Settings page has a field for it
(M-x `quota-reserve`, `SPC o q`), and says which accounts
are past their reserve and which agents are paused. For the Codex accounts,
the Codex page (`SPC o c`) sets the same with a number for each.

agent-quotas does the watching: each machine's desk server sends it the
entries that count there, every minute, and it checks once a minute and when
they change:

- **Pause.** A running agent on an account past its reserve is interrupted
  (`paseo agent stop`) and paused. An interrupt records no error, so it is
  not listed under Stopped by an error.
- **Move (Codex).** With `codex.rotation` on, the desk takes the account
  for spent ("reserve reached") and switches to one below its reserve;
  the paused agents are restarted on it and resumed.
- **Resume.** Once the account it is on has room again (the window reset), a
  paused agent with auto-continue on is told to carry on, and why it stopped;
  a subagent paused over 15 minutes checks with its parent first. One with
  auto-continue off stays paused until you resume it.

An account within 5 points of its line is read again every minute, so an
agent overshoots it by little. agent-quotas' auto-continue resumes nobody
onto an account past its reserve. Your own sessions outside Paseo are never
paused. The reserve also holds while the desk is not running: agent-quotas
keeps what it was last sent for a day. `agent-desk quota reserve` shows what
stands on this machine.

agent-quotas asks the desk what to tell an agent whose pause ends, with
`"paseo": {"desk_command": "agent-desk"}` in its configuration
(`agent-quotas config path`); without it, it uses a shorter text of its own.

### Auto-continue defaults

Where the agent-quotas daemon runs, an agent nobody decided for follows a
setting: `auto-continue.main` for a main agent, `auto-continue.subagents`
for a subagent (one another agent started). Set them in Settings for every
agent, or on a project, run or role (its node's settings, `SPC d s`), and
each scope inherits from the one above it, like any setting. An agent reads
them at its own node, else at its nearest ancestor's that has one; with
neither, the global value applies. Both are on unless you turn them off.

- **A choice made for one agent stands.** Ticking or unticking its
  Auto-continue box, or `/auto-continue` in its session, decides for it
  alone, whatever the setting says later. **Use default** beside the box
  (`SPC t C`, or `agent-desk quota auto-continue default <paseo-id>`) drops
  that choice. The box's tooltip says which applies and where the default
  comes from.
- **A default turns on only agents active in the last 24 hours**, so a
  setting turned on does not wake agents stopped long ago. Turning it off,
  or a change for an agent the default already decided, applies to every
  agent.
- **A subagent whose parent is archived gets off**: nobody is left to use
  its work.
- **A resumed subagent asks its parent first.** agent-quotas resumes a main
  agent with "Continue.", but tells a subagent to message its parent with
  where it stopped and what it would do next, and to wait for the answer:
  the parent may have replaced it or changed plans meanwhile. If the parent
  is archived or gone (the default turns such a child off, so this reaches
  only one switched on by its box or `/auto-continue`), the child is told not to message it, because a message would
  unarchive it, and to stop unless the work is clearly still wanted. An
  agent started by an agent outside Paseo has no parent on record, so it is
  resumed as a main agent.

The server applies the settings every three minutes and right after you
change one. `agent-desk quota defaults --dry-run` lists what it would
change; without `--dry-run` it applies them at once. Turn off agent-quotas'
own `paseo.default_auto_continue` where the desk does this: it turns main
agents on whatever the setting says.

A machine with agent-quotas but no desk server (its agents report to
another machine's desk through `merge ssh:`) applies the settings from
cron instead; `--quiet` prints only what changed, with the time:

    */3 * * * * "$HOME/go/bin/agent-desk" quota defaults --quiet >>"$HOME/.local/state/agent-desk-defaults.log" 2>&1

It reads the settings from that machine's own store, so a change made on
the other machine applies there after the next merge.

The node panel of any agent's node also has the **Auto-continue** checkbox,
so you can arm it before the agent runs out, and **Archive agent** (`SPC d
a`), which archives the coordinator's Paseo agent when it runs on this
machine. The server only passes `paseo archive` an id this machine's Paseo
has a record of (`POST api/agent` with `{"action": "archive", "id": ...}`).

The same from a terminal:

    agent-desk quota list [--format json]
    agent-desk quota auto-continue on|off|default <paseo-id>
    agent-desk quota defaults [--dry-run] [--quiet]        # apply the auto-continue settings now
    agent-desk quota ask-parent <paseo-id> [--dry-run]     # --dry-run prints the prompt
    agent-desk quota resume <paseo-id> [--dry-run]         # an agent stopped by an error
    agent-desk quota replace <paseo-id> [--profile claude/opus@high] [--dry-run]
    agent-desk quota caretaker <paseo-id>... [--profile claude/opus@high] [--note TEXT]   # see Care-takers
    agent-desk quota dismiss|undismiss <paseo-id>

The prompts are `internal/prompts/reassign-role.md`, `replace-agent.md`,
`resume-agent.md` and `codex-child.md` (Go templates); a file of the same name in
`~/.config/agent-desk/prompts/` replaces any of them. For an agent stopped
by an error they also get `.Error`, what its failed turn said, and `.Login`,
whether that is a login error. They get `.Nodes`, the
agent's desk nodes (each with `.Path`, and `.Join` and `.Project` for `join`);
`.Node`, `.Join` and `.Project` are the first of them, for prompts written
when an agent held one. The list comes from
`[quota] stopped_command`, which prints the stopped agents' ids one per line;
the section reads each agent's details from its Paseo record
(`$PASEO_HOME`, default `~/.paseo`). `[quota] auto_continue_command` runs
under sh with `list`, `on ID` or `off ID`; `list` prints the registered ids.
Without `stopped_command` the section stays hidden. Dismissals are kept in
`<desk>/quota-dismissed.json`, each with the agent's last activity time, so an
agent that runs again and stops again shows up again. In the dashboard, open
**Show dismissed** to restore an agent. Select mode can dismiss or restore
several agents together.

    [quota]
    profiles = ['codex/gpt-6.1-terra@high', 'claude/opus@high']   # the Replace menu

### Care-takers

A **care-taker** is one agent you start to cover agents out of quota until
their quota returns. The agents it covers are its **wards**. It does their
urgent and routine work: collecting a job or subagent that finishes, the
next steps their plan already fixes, your desk messages to them. Decisions
and anything hard to undo it leaves to them. What it did for a ward goes
into that ward's **care log**.

To start one, select agents under Out of quota (the list's Select mode, or
⌘/Ctrl-click their cards) and press **Care-taker…** in the selection bar, or
press it on one card (`t` in the section). The dialog lists the wards (untick
any), the providers with their quota, model and effort as in Replace, and
takes optional instructions for the care-taker. Wards on several machines get
one care-taker on each machine. An agent that already has a care-taker, or
whose quota is back, cannot be picked.

What happens then:

- The care-taker **adopts** its wards: it takes over the desk nodes they
  hold, so your replies on their items reach it, and it writes there as their
  role. A ward's card says **care-taker <its name>**.
- It never messages a sleeping ward: a message to an agent at its limit
  starts a turn that fails. Its updates go into the ward's care log instead.
- The desk server watches the wards twice a minute, so the care-taker needs
  no alarm of its own. Ten minutes before a ward's quota returns (where
  agent-quotas knows the time), it tells the care-taker to finish or park that
  ward's work and write a final note.
- When the ward's quota is back, or the ward runs again for another reason
  (you resumed it), the desk **hands back**. Quota counts as back only on
  usage agent-quotas read after the ward stopped: an older reading predates
  the limit it hit, so until the next one its quota shows as unknown. At the
  handback the ward's nodes return to its own session, its care log is filed
  as a notice on its node, and the ward is sent the log, which wakes it. The
  care-taker is told to stop working for it.
- When no ward remains, the care-taker is told to go dormant (`agent-desk
  standby`, then end its turn). It is not archived.

Auto-continue is left as it is. If its `Continue.` reaches a ward before the
handback does, the ward runs for up to a minute before its log arrives.

A care-taker can run out of quota itself, or stop with another error. Nothing
covers its wards from then on, so start it on an account with room. The desk
still hands back to each ward at its reset, and that message says the
care-taker is not running: what its log left open is the ward's to finish.
What the desk had to tell the care-taker waits until it can run again.

**End care** on a ward's card (`T`) ends its care early: its nodes go back at
once, and its log follows when it wakes. Archiving the care-taker does that
for all its wards, and an archived ward just leaves the care. If a reset
passes with the ward still blocked (another window holds it), the care-taker
is told to go on.

From a terminal:

    agent-desk quota caretaker <paseo-id>... [--profile claude/opus@high] [--note 'Only watch the jobs.'] [--dry-run]
    agent-desk quota caretaker <paseo-id>... --self      # run by an agent you started by hand: it becomes the care-taker
    agent-desk caretaker list [--all]                    # the cares and their wards
    agent-desk caretaker status --care care-3f9a1c [--format json]
    agent-desk caretaker release [<paseo-id>...] --care care-3f9a1c   # end care early
    agent-desk caretaker tick                            # look at the wards once

With `--self`, no agent is launched: the Paseo agent running the command
records the care, adopts it at once and prints the brief a launched
care-taker gets. Use it when you have already started the agent, for
example by telling one to look after another.

The care-taker itself runs `agent-desk caretaker adopt <care-id>` once, then
`agent-desk caretaker note <ward>` (the note on stdin) after each step;
`status` and `release` act on its own care without `--care`.

The prompts are `caretaker.md` (it starts the care-taker, and says what
counts as urgent and routine), `caretaker-wake.md` (what the desk tells the
care-taker) and `caretaker-handback.md` (what a ward is sent). A file of the
same name in `~/.config/agent-desk/prompts/` replaces any of them. The
care-taker starts through `[tasks] launch_command`, in the wards' working
directory when they share one. Cares are kept in `<desk>/caretakers.json` and
the logs in `<desk>/care/<care-id>/<ward-id>.md`, on the machine the agents
run on, for 30 days after a care ends.

The watcher needs `[quota] stopped_command`. Without agent-quotas there are
no reset times: the care-taker gets no warning, and a ward is handed back
only once it runs again. A machine with no desk server runs the watcher from
cron:

    * * * * * "$HOME/go/bin/agent-desk" caretaker tick >>"$HOME/.local/state/agent-desk-caretaker.log" 2>&1

## Codex accounts

Codex reads one login, `auth.json` in its home (`~/.codex`, or
`$CODEX_HOME`). The desk can keep several ChatGPT accounts signed in beside
it and switch between them: each account's login is kept as a snapshot,
`auth_<alias>.json` in the same directory, the naming agent-quotas already
reads as account `codex:<alias>`. The **active account** is the one whose
login is the live `auth.json`; every Codex process started from then on uses
it, whatever starts it (a Paseo agent, a schedule, a terminal).

    agent-desk codex accounts [--format json]   # the accounts here; * marks the active one
    agent-desk codex login <alias>              # sign one in: prints a link and a one-time code
    agent-desk codex use <alias>                # make it the active account
    agent-desk codex forget <alias>             # drop its stored login
    agent-desk codex rotate [--dry-run]         # one pass of rotation now (below)
    agent-desk codex status <paseo-id>          # what the desk does about one stopped agent (below)

An alias is a short name you choose (`a`, `plus-2`): lower-case letters,
digits and hyphens.

- **Signing in** runs Codex's own device-code login (`codex login
  --device-auth`) in a private, empty Codex home, so the live login is
  untouched while you sign in. Open the link in a browser that is signed in to
  the ChatGPT account you mean, and enter the code (good for 15 minutes). The
  login ends by itself; the desk then stores it as that alias. The first
  account you sign in becomes the active one, and signing the active account
  in again renews the live login, which is how an expired login is repaired.
- **The browser's ChatGPT account decides which account a code signs in.** So
  the desk checks whose login came back: a login of an account another alias
  already holds is refused ("that sign-in is ann@…, the account stored as a"),
  and so is a different account for an alias that already has one (forget it
  first to replace it). Nothing is stored in either case.
- **Switching** saves the live login back into its snapshot first (Codex
  renews tokens only in the live file, and a refresh token works once), then
  writes the other account's snapshot over it. The server also saves it back
  once a minute. A login made outside the desk that no alias holds is kept
  aside as `.auth.json.before-agent-desk` when a switch replaces it.
- **A Codex process that is already running keeps its account** until it is
  restarted: Codex never adopts another account from disk. A Paseo agent
  picks up the active account after `paseo agent reload <id>`, a terminal
  session after quitting and `codex resume`.

Each machine has its own accounts: sign every account in on every machine
that should use it, or have the sync hub keep the logins (One login for every
machine, below). The desk never copies what renews a login to another
machine, and no token reaches the dashboard, only the account's email, plan
and quota. What can leave a machine is a token that ends by itself after
about 10 days, for the machines and the gate you name.

### In the dashboard

The **Codex** page (`SPC o c`, the button on the Spend page, or "Codex
accounts…" on a stopped Codex agent's card) holds everything about these
accounts, in four parts with a button for each at the top:

- **Accounts**: who is signed in where, rotation, and whether the hub keeps
  the logins of the other machines.
- **Kept free**: how much of each account stays for you (Quota reserve).
- **Programs on another machine**: The Codex gate, below. `SPC o g` opens the
  page here.
- **Settings**: whether the other machines copy the hub's Codex settings (The
  hub's settings on every machine).

Accounts shows one row per account and one column per machine, with what each
machine holds: in use, its quota, or not signed in. Each cell has **Sign in**,
**Use** and **Forget** for that account on that machine, so a login on the
other Mac is started from here too.

**Sign in everything missing** walks the accounts one at a time, because the
browser's ChatGPT account decides which account a code signs in. For one
account it starts the login on every machine that lacks it and shows only
what you need: **Open** and **Copy link** for the sign-in page (the desk
never opens it for you) and one code per machine. How you sign in there is
up to you. Each code turns into "signed in" by itself, and the page moves
on to the next account. With three accounts and two machines that is six
codes in three rounds. **Add account** names a new one first. Leaving the
page cancels the logins still open.

The **Rotation** switch is the setting `codex.rotation` (below).
The page also says when a machine left an account and why, when rotation
is waiting for an account to come back, and when Codex on a machine is
signed in to an account no alias holds.

### Running Codex on an account

The desk keeps a zsh file, `~/.agents/desk/shell/codex-accounts.zsh`, with
one function per account signed in on that machine: `codex-cis`,
`codex-fm`, and so on, plus `codex-auto`, which picks the account whose
fullest window has the most room (your reserve does not count: it is kept
for exactly this). Each runs your `codex` on that account, so an
interactive chat need not follow the account the agents use. Source the
file from your zsh startup when it exists:

    [[ -r ~/.agents/desk/shell/codex-accounts.zsh ]] && source ~/.agents/desk/shell/codex-accounts.zsh

The file is rewritten on each sign-in and forget (and checked every
minute); a new shell picks up a change. Loading it starts no process and
prints nothing. A name another command already has is left to it and
listed in `$agent_desk_codex_skipped`.

The account in use runs in the main Codex home. Any other runs in its own
home, `~/.codex/.agent-desk/homes/<alias>`, which holds its login and links
everything else of the main home (config, instructions, sessions,
history), so `codex resume` finds the session. A refresh token works once,
so its login and the stored one are kept in step, the newest refresh
winning, when the run starts and ends and every minute while it runs.
`agent-desk codex home <alias>|auto` is the step the functions take.

### One login for every machine

    agent-desk pref set codex.push 'laptop'     # the machines, as the desk names them; off by default

The machines named get every Codex account from the sync hub, so you sign an
account in once, on the hub. The switch for it is on the Codex page;
agents cannot change it.

- **What they get** is each account's access token, over the desk sync,
  within about a minute of a change. It is stored where Codex reads its
  login, so everything that uses Codex there goes on as before, rotation
  included. What renews the login stays on the hub: the two machines cannot
  sign each other out.
- **The hub renews** each login every 3 days, and a token lasts about 10. With
  the hub away, the machines go on for at least about a week.
- **A machine's own logins are kept aside** (`.agent-desk-auth-own-<alias>.json`
  in its Codex home) and come back within about a minute when the setting no
  longer names it, or when the hub forgets the account. One left unused for
  long may need a new sign-in.
- **Names count.** An account has to have the same name on both machines.
  One stored under another name, or another account under the name, is left
  alone, and the page says so.
- `agent-desk codex accounts` and the page show until when each token is
  good. An account that gets its login this way is forgotten on the hub.

### The Codex gate

Programs on another machine (a bot, a site) can use this machine's Codex
accounts without a login of their own. A **gate** there takes their requests with a key for each
program and passes them on to ChatGPT; agent-desk does not include one, and
`internal/codexgate` holds the interface it expects. The sync hub's server keeps it supplied. It is off until
you set two settings, and `quota.reserve` says how much stays free:

    agent-desk pref set codex.gate 'vps'                    # its ssh name; 'vps paused' stops every program
    agent-desk pref set codex.programs 'mac: cis; bot: cis plus wait'
    agent-desk pref set quota.reserve 'codex:plus=35, codex:plus@vps.bot=0~2026-12-31T18:00Z'
    agent-desk codex gate                                   # what that comes to, and what the gate last said

The **Codex** page (`SPC o g`, M-x `codex-gate`) does the same with
buttons: the programs with their accounts in order, what stays free of each
account, **Allow all for a day** for one program, a stop for one program or
all, and what the gate says of each. Agents can read all this, not change it.
A share for a machine's own agents (`codex:cis@scion=5`) is set in the text
of `quota.reserve`; name the machine as the desk does.

- **Accounts in order.** A program moves on to the next account when one is
  spent, and stays there; with `wait` it waits for its first one. An account
  that is not listed for a program is not allowed there.
- **Strict or open.** By default the gate passes on whatever a program sends,
  except what it knows to reach connected apps or to tell your location. With
  the word `strict` after the accounts (`mac: cis strict`, or **Strict** on the
  page) it passes on only what it knows Codex to send and refuses the rest, so
  a way to connected apps that OpenAI adds later is refused too. A new version
  of Codex, or another program, may then be refused until the gate knows it;
  the page shows what was turned down in the last week. The gate must know this
  mode: one that does not refuses the rules.
- **Limits.** A program stops when an account's window is used up to what
  the reserve keeps free, whoever used it: ChatGPT reports only the total. The
  most specific entry of the reserve counts (Quota reserve), so one for an app
  overrides the account's, for good or until a time.
- **Only tokens go there.** The hub renews each login every 3 days and sends
  the access token, which ends by itself after about 10 days. The part that
  renews a login never leaves this machine. This machine connects to the
  gate over ssh, without a forwarded agent; the gate never connects back.
- **No connected apps.** A ChatGPT token also opens the apps its owner
  connected, such as Gmail. So the hub asks ChatGPT for an account's apps
  before it sends anything, and every 30 minutes: an account with a connected
  app stays here, and one that gets an app is removed from the gate. The apps
  OpenAI gives every account do not count.
  While the hub is off, or ChatGPT does not say, the check does not happen:
  an account the gate has stays there, at most until its token ends, and
  nothing new is sent.
- **In step.** A change reaches the gate within about a minute, and the hub
  looks at the gate every 5 minutes. Rules go first, so access you take away
  ends before anything else happens. With the hub off, the gate works on by
  the last rules until its tokens end.
- **Turning it off.** `off` stops the updates and takes nothing back. To
  withdraw an account, take it out of `codex.programs` first.

### Rotation

**After a sign-in.** A Codex agent stopped by a login error ("refresh token
was already used", "sign in again") stays stopped even once the login works
again: its process still holds the dead tokens, and agent-quotas'
auto-continue resumes only agents stopped at a usage limit. So each
machine's desk server, once a minute and whatever `codex.rotation` says,
restarts every such agent whose failed turn began before the live login was
last renewed (a sign-in on the Codex page or in a terminal, or a renewal by
another Codex process), and tells it to carry on. Only agents with
auto-continue on are touched, and none you dismissed; one that fails again
stopped after the renewal and is left alone, so a login that is still
broken never loops.

**Idle accounts' windows are started early.** A Codex 5h or weekly window
starts its clock only at the account's first request, so an idle account's
reset keeps sliding later. agent-quotas notices such a window (0%, reset a
full window away) and sends that account one tiny request, so the reset
comes as early as possible. Each request costs about 18k input tokens of a
small model. `agent-quotas codex-primes` shows what these requests cost.
Turn priming down with `codex.prime` (`all`, `weekly` or `off`) in
agent-quotas' config. Details: agent-quotas' `docs/design.md`, "Priming".

With the setting `codex.rotation` on (`agent-desk pref set codex.rotation
on`, or the switch on the Codex page), a machine with at least two accounts signed in switches
by itself when the active account runs out, so the Codex agents stopped at
the limit carry on with another account's quota instead of waiting for the
reset. The setting travels with the desk sync, so one switch covers every
machine; each machine's desk server rotates its own Codex home, once a
minute. It needs agent-quotas (which says which account a stopped agent is
on) and `[quota] stopped_command`.

One pass does this:

1. **Restart the stale agents.** A stopped Codex agent whose process started
   before the active account was activated is still on an older account.
   Its process is restarted (`paseo agent reload`: same agent, same Codex
   thread), and its stop says nothing about the active account.
2. **Decide whether the active account is spent.** It is when agent-quotas
   reads it as blocked, or when an agent whose process started on it then
   stopped at a usage limit (a counted stop, whatever the reading says). An
   agent stopped by a login error counts too, and marks the account "sign in
   again" for a day.
3. **Switch** to the next account: signed in, not spent, not read as out; one
   read as having quota before one nobody has read, then the next alias in
   name order. Every stopped agent is then restarted.
4. **Resume.** A restarted agent with auto-continue on is told to carry on
   at once (the Resume prompt): the restart clears its failed turn, so
   agent-quotas' auto-continue would not see it again. A subagent whose turn
   stopped more than 15 minutes ago is told to check with its parent first,
   since the parent may have moved on. An agent with auto-continue off stays
   stopped, now on an account with quota: press Resume. A dismissed agent
   is never restarted.

5. **Tell the parent.** The live parent of a child that stopped within the
   last hour gets one message per outcome (the prompt `codex-child.md`): the
   child was restarted and told to carry on, or no account has quota until a
   time. A child that asks its parent itself (step 4) is not announced too.

Agents in Paseo's background workspaces are covered like any other. For an
agent that agent-quotas' listing (minutes old) does not have yet, the desk
asks agent-quotas about that agent alone, and an agent nobody decided
auto-continue for follows its inherited default.

`agent-desk codex status <paseo-id> [--format json]` says where one agent
stands and changes nothing. The first word is the state, and the exit status
matches it:

- 0: `running`, `restarted` or `fine`. Nothing to repair.
- 3: `handling`. The desk restarts it within about a minute.
- 4: `no-quota`. No account has quota; it says when one does, and the desk
  restarts the agent then.
- 5: `unhandled`. The desk will not restart it, and the text says why: it is
  archived or dismissed, rotation is off or paused, the desk server is not
  running, it stopped for another reason, or its auto-continue is off.

When every account is out, nothing is switched: `agent-desk codex accounts`
and the dashboard say which account is back first, and the pass that sees it
back switches to it. A spent account with no known reset time is left alone
for 30 minutes. After six switches within an hour rotation pauses and says
so; a switch by hand (`codex use`) does not count. The state is kept in
`<desk>/codex-rotation.json`, and every switch and restart is in the
server's log.

What rotation does not reach: an interactive `codex` in a terminal and the
Codex desktop app keep their account until restarted, and so does a Codex
agent on a Paseo provider with another `CODEX_HOME`. `agent-desk codex
rotate --dry-run` prints what a pass would do now, and without `--dry-run`
it runs one whatever the setting says.

## Paseo prompt cache

When agent-quotas is available, each local Paseo agent has a cache policy
control in its node panel, run-tree row and Out of quota row. A **cold**
label means the keeper estimates that a context above its size threshold has
expired.

- **Off** leaves the agent's cache alone.
- **Compact** compacts a large context once before its cache expires.
- **Warm** uses keepalive turns up to the idle limit (six hours by default).
  A large context is compacted before the keeper starts pinging. When the idle
  limit is reached, the display says **dormant**, and the next real turn can
  rearm warming.
- **Standby** switches permanently from warm to compact until you change the
  policy again. It is available through the CLI.

    agent-desk cache
    agent-desk cache warm --warm-hours 3
    agent-desk cache off <paseo-id>
    agent-desk standby [<paseo-id>]

Commands default to the current session's `PASEO_AGENT_ID`. The user can
name any local agent, and agents can change their own policy. The desk
records changes made through the dashboard or CLI in its monthly ledger
(`<desk>/render/ledger/`). Agent-quotas owns the policy and the scheduler.
The desk uses `~/.local/state/agent-quotas/agent-quotas.sock` by default.
Set `socket` under `[keeper]` in the desk's TOML config to use another Unix
socket.

When an answer or message targets a local Paseo agent with a probable cold
cache and a large context, the dashboard offers **Cancel**, **Send anyway**
and **Compact then send**. Compaction reads the full context once and can
lose detail. It can save time and tokens when more turns follow. If you
choose compaction, the thread says **waiting for compaction** until the
keeper finishes. When a message includes a recording, the desk waits for
transcription before requesting compaction. If compaction fails or is
canceled, the desk sends the message and records the outcome in the thread.

Without agent-quotas, the node panel reports its absence and the dashboard
queues sends normally.

## Spend

The **Spend** page (`g u`, `SPC o u`, or `spend` in `M-x`) shows what the
agents' OpenCode calls cost, from the agent-quotas daemon on this machine
(`GET /v1/spend`, which reads OpenCode's own records of each call):

- a tile per OpenCode seat: for OpenRouter, the credit left in large type
  and what the key spent today,
  this week and this month (OpenRouter's figures for the whole account, in
  UTC days, including calls made outside OpenCode); for Alibaba's Token
  Plan, the share of its quota left, with the exact Credits ("N of M Credits
  used") once an AccessKey is connected (Team Edition seats only, see below),
  or else whether the seat is usable,
  and the tokens used, since such a plan has no per-call price;
- a tile for the **OpenAI API** (platform.openai.com, not a ChatGPT plan):
  the credit left and what the API cost today, this week and this month (UTC),
  once an admin key is connected (below). These calls are not in the charts;
- the total cost, tokens and calls through OpenCode in the range.

  The tiles round dollars to a tenth ($26.6); the charts and the table keep
  cents, where a model's few cents would otherwise read $0;
- **Cost per day** and **Tokens per day**, stacked bars per model, in this
  machine's local days. Hover or tap a day for its breakdown. A model keeps
  its colour when you change the range; past seven models the smallest fold
  into "Other";
- **Table**, every day and model as rows, for exact figures.

The range is 7, 14, 30 or 90 days (`, w`, `, f`, `, m`, `, q`; `, t`
toggles the table). Under each chart's title, a line per provider says
where its figures come from. By default that is OpenCode's own records,
which cover only the calls OpenCode made on this machine. With an
OpenRouter management key connected (below), OpenRouter's bars cover the whole
account instead, from OpenRouter's activity history: the last 30 completed
days in UTC, with today still from OpenCode's records. Without
agent-quotas, or with one too old to report spend, the page says so.

### Connecting keys

Three optional keys show more, and a seat's tile offers the one it can use:
**Connect OpenRouter management key** (`, o`) on an OpenRouter seat, for
the whole account's history, and **Connect Alibaba AccessKey** (`, a`) on a
Token Plan seat, for its exact Credits, and **Connect OpenAI admin key**
(`, i`) on the OpenAI API's tile. Once connected, the tile says so
with the key's last four characters, and offers **Replace** (the same key)
and **Remove**.

The dialog says what the key unlocks and the least access to give it,
opens the page that creates it in a new tab, and lists the steps. For
Alibaba that is the international RAM console: a user of its own with
OpenAPI access only, granted a custom policy that allows nothing but
`modelstudio:GetSubscriptionSeatDetails` (the dialog shows the JSON, with a
Copy button). Paste the key (both halves for Alibaba) into the password
fields and press **Check and save**: agent-quotas makes one read-only call
with it (OpenRouter's activity, or Alibaba's seat details) and shows
"Works: ..." or the provider's refusal. A key that fails is never saved.

The Alibaba AccessKey reads **Team Edition** seats only. A Personal Edition
Token Plan has no AccessKey API: Alibaba shows its usage only in the
console. For such a plan the check says the key is valid but lists no seat,
and saves nothing. Sign in Alibaba's CLI instead (`npm i -g bailian-cli`),
from which agent-quotas reads the console's usage percentage.

While the CLI is installed but signed out, the Token Plan tile says so and
has a **Sign in** button (`, s`); the AccessKey button steps back to
"Team Edition? Connect an AccessKey". Sign in runs
`bl auth login --oauth --console-site international` on the machine whose
agent-quotas reads the plan (the hub, when there is one). The dialog gives
the sign-in link; after you allow it, Alibaba sends the browser to a
`http://127.0.0.1` address that fails to load anywhere but that Mac. Copy
that whole address from the address bar and paste it into the dialog. Once
it is signed in, the desk has agent-quotas read the plan again at once, so
the tile shows the plan's usage right away. bl renews the session by itself
afterwards. In a terminal on that Mac the same command does it.

**The OpenAI balance.** OpenAI documents no way for a key to read the prepaid
balance, only what each day cost. agent-quotas first asks the endpoint behind
OpenAI's billing page; if that refuses the key, the tile says "Balance
unknown" and offers **Enter the balance** (`, b`). Type what the billing page
shows; from then on the credit left is that amount less what OpenAI bills.
Enter it again after a top-up, or when credit expires (a year after it was
bought): neither is reported. OpenAI bills with some delay, so a balance
entered right after heavy use can read slightly low. The same credit shows on
the quota page and in `agent-status`, as a dial. An admin key can manage the
whole organization, so where the page offers permissions, allow only reading
usage.

A key saved before the seat check existed stays connected; the tile then
says why it reads no Credits.

Keys are kept in one place: the hub desk's machine (`[sync] hub`, see
"Several machines"), whichever desk opens the dialog. A desk with no hub
(sync off, or `mode = "peers"`) is its own keeper. The tile says
"connected on <hub>", and the dialog "Saved on <hub>".

The key travels from the browser to the desk. On the hub it goes on to the
agent-quotas daemon over its owner-only unix socket
(`POST /v1/credentials/<name>`). On any other desk, the desk server
forwards it to the hub's desk server in a direct request, authenticated
with the sync token the hub already trusts (`POST /api/sync/credentials`),
and the hub hands it to its own agent-quotas. If the hub cannot be reached,
or does not trust this desk, the dialog says so and nothing is saved: the
key never falls back to this machine's Keychain. agent-quotas writes it to
the Keychain through `security -i` on stdin, so it never appears in a
command line or a log. It is never an event, message or slot, so it never
enters the desk's event store, which every machine replicates; the page gets
back the last four characters at most.

agent-quotas reads the key-dependent figures on the hub's machine: the
whole-account OpenRouter history and the Token Plan's exact Credits. Another
machine's desk shows them too: its Spend page asks the hub's desk server for
its spend figures (`GET /api/sync/spend`, with the sync token; figures only,
never a key) and merges them with its own agent-quotas':

- **From the hub** (account-wide): OpenRouter's rows on the UTC days its
  activity covers, which already include this machine's calls, so this
  machine's own rows for those days are dropped instead of counted twice;
  each seat's credit (the balance, and what the hub's key spent today, this
  week and this month) and plan quota (the exact Credits). A tile with them
  says "from <hub>", and the chart's source line names the hub.
- **From this machine** (per machine): its OpenCode calls (today's
  OpenRouter calls, and every other provider's rows).

If the hub does not answer within 10 seconds, or refuses this desk, the page
shows this machine's own figures with a line saying so ("<hub> unreachable,
showing this Mac's own figures"). **Remove** deletes the Keychain
items; revoke the key at the provider too if you no longer want it. A key
set through an environment variable shows as "(environment)" and cannot be
replaced or removed here. On a machine without a Keychain (not macOS), the
dialog names the environment variables to set for agent-quotas instead:
`OPENROUTER_MANAGEMENT_KEY`, or `ALIBABA_CLOUD_ACCESS_KEY_ID` and
`ALIBABA_CLOUD_ACCESS_KEY_SECRET`.

## Notes for agents only

`agent-desk set --for agents <slot>` writes a slot only agents read: run
state an agent keeps for itself, up to 400 lines and 64 KiB. It is never
unread, never notifies, and stays out of the New list; `show` names it on its
node ("Agent notes: state (120 lines, 2h)") and the dashboard's node panel
lists it folded. `agent-desk get <slot> [--node PATH]` prints any slot's
current text, the calling session's node by default.

## The user's messages, kept word for word

A prompt hook copies every message the user sends to a session on the desk,
verbatim, as an `instruction` event (display id `u-...`) at the session's
node. A run then keeps its owner's instructions through compaction without a
hand-kept file. Agents read them back:

    agent-desk instructions                    # this session's run
    agent-desk instructions tdesktop/rerun-nov [--since 2d] [--format json]

They never appear in the inbox, the dashboard lists or notifications. The
dashboard shows them on their own page instead: **Verbatim log** in the
sidebar footer. It lists the messages newest first, grouped by day, scoped
to the project or run you are viewing (one link widens it to everything).
The search box keeps messages that contain every word you type, in the text
or the path, and marks the hits; each message has a Copy button. The page
reads `GET /api/verbatim?prefix=&q=&host=&limit=&offset=`, which returns
`{items, total}`, newest first, with the same filtering as `instructions`.

A session holding several nodes keeps each prompt under every one of them;
`instructions` shows such a prompt once.

What is recorded: only sessions that have joined a node, only coordinators
(a tmux worker's prompts are typed by its parent), and only prompts the user
typed. Skipped: messages from other agents (Paseo's `<paseo-system>`
envelope, and a Claude Code subagent's `<agent-message>` hand-back), Paseo schedules and heartbeats, `Continue.`, a bare slash command
such as `/compact`, harness notices, and the answers and replies the desk
delivers (already on the desk). A slash command with arguments is kept.

Install it as a `UserPromptSubmit` hook. Claude Code (`settings.json`):

    {"hooks": {"UserPromptSubmit": [{"hooks": [{"type": "command",
      "command": "agent-desk hook prompt --agent claude", "timeout": 10}]}]}}

Codex (`hooks.json`, same shape) uses `--agent codex`. The hook prints
nothing but a reminder (below) and always exits 0; its errors go to
`hook-errors.log` in the store directory. In `config.toml`:

    [instructions]
    record = false                  # turn it off
    skip = ['^PING ', '^Nightly:']  # more prompts that are not the user's

## Reminders to agents

Two reminders keep agents' desk records current. Each is one line the desk
prints at the moment it matters; neither files anything.

- **No started task.** When a message reaches an agent that holds a node
  with no started task, the prompt hook above adds a line asking it to file
  a task and start it (naming up to three open ones). By default it comes on
  messages you type, your answers and messages from the desk, and Paseo
  heartbeats and schedules; messages from other agents are off. It never
  comes on cache keepalive pings, `/compact` and other bare slash commands,
  harness notices, the auto-continue ping, or prompts matching
  `[instructions] skip`. It does not depend on `record`: with recording off
  the reminder still comes. The hook prints it as `UserPromptSubmit`
  additional context (`{"hookSpecificOutput": {"hookEventName":
  "UserPromptSubmit", "additionalContext": "..."}}`), which Claude Code and
  Codex both add to the message, so the hook line must keep its stdout:
  send only stderr to `/dev/null`.
- **Velocity.** When a coordinator runs `task done`, the command also prints
  a line asking it to update its velocity slot, if the slot is missing or
  older than 3 hours. A coordinator here is an agent holding a run's top
  node (`project/run/role`, not `adhoc`), or a node with nodes under it.

Settings (global), **Reminders to agents** (`SPC o a`), turns each on or
off, picks the occasions and the hours, and shows each reminder's template
with an editor. The setting is kept in the desk (the dashboard setting
`reminders`), so the hook reads it without the server.

The templates are `internal/prompts/nag-no-task.md` and
`nag-velocity.md`, Go templates whose opening comment lists their fields.
A file of the same name in `~/.config/agent-desk/prompts/` replaces the
built-in one; Settings saves that copy when you edit, and **Back to
built-in** deletes it. Saving refuses a template that does not parse or
names a field the reminder does not have; a copy broken by hand is skipped
for the built-in one, with a line in `hook-errors.log`. **Other prompts the
desk sends**, below it, does the same for the rest (`task-changes.md`,
`velocity-report.md` and others). Templates are files on the machine
running the desk, so each machine has its own.

## Tap diagnostics

The dashboard records presses, to find one that seems lost on a phone:
every pointer down, up and click, with the control it hit, the control
under the finger at release, the focused element and the visible height,
and each send attempt with what came of it (sent, busy, waiting on a
transcript, nothing to send, an answer queued or dropped). It posts them in
batches every minute and when the page is hidden, and the desk appends them
to `diag/taps.jsonl` in its home (kept under 20 MB, the older half in
`taps.1.jsonl`). No typed text is recorded, only what was pressed.

A click that lands on a different element than the press (`under` differs
from `el`, or the click's `el` is a wrapper) means the layout moved under the
finger between the touch and the click.

## Several machines

Every machine keeps its own desk and writes there first, so an agent never
waits on the network and a machine works alone while the others are away.
The **desk sync** joins them: each machine's desk server exchanges new
events with the other machines' desk servers over HTTPS (on a tailnet, say),
within seconds. Events never change and their ids are unique, so every
exchange is a union: nothing is lost or doubled, in any order, however long
a machine was away.

### Desk sync

Name the machines in `[sync]`, by their desk host names. The same table can
go on every machine; each skips its own entry.

    [sync]
    mode = "hub"        # or "peers"
    hub = "laptop"
    [sync.peers]
    laptop = "https://laptop.example.ts.net/ctl/desk/"
    otherhost = "https://otherhost.example.ts.net:7740/"

- **hub** (the default): the other machines sync with the hub, the one
  whose dashboard you use. The hub itself only answers. While the hub cannot
  be reached, the others sync with each other instead, so a machine that
  hosts its own dashboard still gets what the rest file.
- **peers**: every machine syncs with every other one. Pick this when every
  machine hosts its dashboard and none is the main one.

Each machine has a token, and a desk takes sync requests only from the
machines whose token it was given (it keeps a hash). Pair two machines once,
each way:

    ssh otherhost agent-desk sync token | agent-desk sync trust otherhost
    agent-desk sync token | ssh otherhost agent-desk sync trust laptop

The server that runs a machine's desk does the syncing, so start one on
every machine that syncs (`agent-desk host`, below), and restart it
(`agent-desk host --restart`) after changing `[sync]`. What it does:

- It reads the peer's new events as they land: a read waits on the peer
  for up to 25 seconds when there is nothing new. It sends this desk's new
  events within a second of each write.
- Events another machine sends raise this machine's notifications, as
  merged events do (below), and the answers among them for sessions here
  are delivered here.
- Attachments go along: after events that carry files, each side fetches
  the files it lacks from the other. A file is stored only if its content
  matches its hash.
- A message or answer for a session on another machine is not pushed over
  ssh while the sync with that machine is live (an exchange in the last two
  minutes); it rides the sync. `ssh_hosts` stays the fallback.
- Each machine's stopped agents (Out of quota, Stopped by an error) go to
  the others' dashboards, and their buttons work from any of them (see
  "Every machine's stopped agents").

#### The hub's settings on every machine

Each machine has its own Paseo `config.json`, Codex `config.toml` and Claude
Code `settings.json`, so a setting changed on the hub leaves the others as
they were. Three switches on the hub, one per program (Paseo and Claude Code
in its global Settings, `SPC o p`; Codex on the Codex page, `SPC o c`), make each machine that syncs with the hub copy a fixed list of
settings: within about a minute of a change, and again on its first exchange
after being away. **Other machines copy this one's ... settings** are
`paseo.share`, `codex.share` and `claude.share`; all are off until you turn
them on.

What is copied:

- **Paseo:** how agents behave and which tools they get:
  `agents.defaultSendBehavior`, `agents.resumeOnStartup`,
  `agents.resumePrompt`, `agents.idleRuntimeCleanup`,
  `agents.metadataGeneration`, `agents.catalogRefreshTimeoutMs`,
  `daemon.appendSystemPrompt`, `daemon.mcp.*`, `daemon.tools.*`,
  `daemon.browserTools.enabled`, `daemon.usage.enabled`,
  `daemon.autoArchiveAfterMerge`, `daemon.enableTerminalAgentHooks`,
  `daemon.workspaceSplitSync` and the agent profiles
  (`daemon.agentProfiles`). Profiles are added, or updated by id; a machine
  keeps its own, and one deleted on the hub stays. A profile whose provider a
  machine lacks is left out there, and Settings names it.
- **Codex:** `model`, `model_reasoning_effort`,
  `plan_mode_reasoning_effort`, `model_reasoning_summary`,
  `model_verbosity`, `model_context_window`,
  `model_auto_compact_token_limit`, `service_tier`, `personality`,
  `project_doc_max_bytes`, `agents.max_concurrent_threads_per_session`,
  `features.instant_interrupt`, `features.steer`, `features.unified_exec`,
  `notice.fast_default_opt_out`, `notice.hide_rate_limit_model_nudge`,
  `tui.status_line`, `tui.session_picker_view`,
  `desktop.show-context-window-usage` and `desktop.followUpQueueMode`.
- **Claude Code:** `model`, `modelSettings`, `effortLevel`,
  `alwaysThinkingEnabled`, `switchModelsOnFlag`, `autoCompactEnabled`,
  `autoCompactWindow`, `outputStyle`, `language`, `editorMode`,
  `preferredNotifChannel`, `agentPushNotifEnabled`,
  `inputNeededNotifEnabled`, `skipWorkflowUsageWarning`,
  `feedbackSurveyRate` and `autoUpdatesChannel`.

A listed setting the hub leaves unset is unset on the others too, back to
the program's default. A hub with none of them set, or whose file cannot be
read, changes nothing.

What is never copied, because it holds paths, suits one machine or decides
what agents may do:

- Paseo's listen addresses, relay, CORS, host names, provider commands,
  terminal profiles, plugins and git limits;
- Codex's approvals, sandbox, web search, project trust, hooks, `notify`,
  MCP servers, plugins, shell environment, `features.multi_agent`, themes
  and font sizes;
- Claude Code's permissions and auto mode, remote control, hooks, `env`,
  status line, plugins, theme and transcript retention;
- any login.

A machine goes by its own list, so the hub cannot make it set anything else.

How it writes them:

- **Paseo** through `paseo daemon config set` or `unset`, which saves its
  `config.json` and reloads its daemon.
- **Codex** through Codex's own config call (`config/value/write` of `codex
  app-server`), which checks each value and keeps comments and layout. That
  app-server runs in an empty temporary Codex home whose `config.toml` links
  to the real one, so it never sees a login. All of a machine's Codex accounts
  share that file. New sessions use the settings; running ones keep theirs.
- **Claude Code** by editing `~/.claude/settings.json` in place, only the
  listed keys. Settings of other config homes (seats) are left alone.
- A Codex or Claude Code settings file, or Paseo's, that is **a link is
  never written**: what it links to, such as a dotfiles repository, keeps
  it. Settings still says where it differs.

Under each switch, Settings shows each machine: in step, which settings
differ, or what failed. What a program refuses is tried again after 30
minutes. Only hub mode copies: with `mode = "peers"` there is no machine to
copy from.

In hub mode, the optional agent-quotas keys of the Spend page's Connect
dialogs are kept on the hub too; the other desks forward them there in a
direct request, never as events, and show the hub's account-wide spend
figures (see "Connecting keys").

    agent-desk sync                 # mode, peers, last exchange, why one fails
    agent-desk sync now [<host>]    # exchange once from the command line, with no server
    agent-desk sync reset [<host>]  # send and read everything again next time
    agent-desk sync untrust <host>  # refuse that machine's requests from now on

The dashboard's **Sync** page shows what `agent-desk sync` prints: the mode,
this machine and its desk server, and for each peer its address, whether it
is live, idle, failing (with the error) or never synced, its last exchange
and whether this desk trusts it. It refreshes every few seconds while open.
Click this machine's name at the top of the sidebar to open it, or press
`g m` (`SPC o m`, or `sync` in `M-x`). It changes nothing: tokens and trust
stay on the command line. With sync off, it says how to turn it on.

Run `sync reset` after putting a desk back from an older snapshot. A desk
rebuilt from nothing has a new id, which its peers notice on their own.

### Hosting a desk

    agent-desk host            # run this desk's server for good and publish it on the tailnet
    agent-desk host --restart  # run it anew, after an update or a config change
    agent-desk host --stop     # stop that

`host` installs a launchd agent (macOS) or a systemd user service (Linux)
that keeps `agent-desk serve` running across logins and crashes, listening
on `127.0.0.1:7740`, and publishes it with `tailscale serve` on HTTPS port
7740 of this machine's tailnet name. It prints the address to put in the
other machines' `[sync.peers]`. After installing a new version, use
`host --restart`: on macOS `launchctl kickstart` is not enough, because launchd
remembers the old program's signature and refuses the new one. Change the
addresses in the config:

    [host]
    listen = "127.0.0.1:7740"
    tailnet_port = 7740     # 0: publish nothing

`tailscale serve` may refuse a user who is not root or the tailnet
operator. Then `host` prints the one-time command to publish it as root,
`sudo tailscale serve --bg --https=7740 http://127.0.0.1:7740`; tailscale
keeps that across reboots. `host` reads tailscale's serve settings first, so
once that is done it says the desk is on the tailnet already. It also says
so when the port serves something else, rather than replacing it.
`host --stop` removes the address when tailscale lets it, and otherwise
prints the root command that does (`sudo tailscale serve --https=7740 off`).
This guide does not suggest `sudo tailscale set --operator=$USER`: that would
let every process of the user reconfigure tailscale, turning it off or
changing its exit node. The server runs meanwhile, and a machine that only
syncs with the hub needs no address of its own. If a desk server already runs on this desk (under
another supervisor, say), `host` says so and starts nothing. Only the first server on a desk syncs it;
a second one, such as a test copy, leaves syncing to the first.

### Copying, merging and ssh

    agent-desk snapshot /tmp/copy.db   # consistent copy of the live store
    agent-desk merge /tmp/copy.db      # add the events it has that this store lacks
    agent-desk merge ssh:otherhost     # both ways over ssh; no database file is copied
    agent-desk export > events.jsonl   # every event as JSON lines
    agent-desk import < events.jsonl   # add the ones that are new

`merge ssh:` runs `agent-desk` on the other machine; set
`AGENT_DESK_REMOTE_COMMAND` if it is not on that machine's PATH for
non-interactive ssh (for example `~/go/bin/agent-desk`). Each side then
delivers the answers whose questions it asked. One way only, to bring in
another machine's events without sending it this one's:

    ssh otherhost agent-desk export | agent-desk import

Copy a store only with `snapshot`: copying the file of a live database can
give a broken copy.

A merged, imported or synced event raises this machine's desktop
notification when its `notify.desktop` setting names this machine (`all`,
or its host name) and the event is less than a day old, so a first merge
does not raise one for every old item. `--notify` raises one for every
imported event instead. A notification raised here is taken back here when
the merge brings in its item's read or answer.

With `[ssh_hosts]` in the config, and no live sync with the machine, the
desk pushes at once instead of waiting for the next merge: an event whose
desktop notification belongs on another listed machine, and a message or
answer for a session there, start a `merge ssh:` to it in the background.
An unreachable machine catches up at its next merge. Items from another
machine show its name.

Attachments travel with merges too, as best effort: after the events,
`merge ssh:` copies the files each side keeps and the other lacks
(`agent-desk media list|cat|put` on the other side), and `merge <file>`
copies them from the `media/` directory next to that file. A file that has
not arrived shows as "not fetched yet". `import` brings no files.

## Dashboard voice transcription

Use **Record voice** beside an answer or message box. Speak while the desk
shows the partial transcript, then select **Stop recording**. The final
transcript goes into the message as a fenced `speech-to-text` block. Phone
recording requires opening the dashboard over HTTPS.
A desk that restarts while you speak (an upgrade, with its "new version"
bar) does not stop the recording: the page holds the audio and sends it
again for up to 30 seconds, and the restarted desk carries on with the same
recording, so the transcript covers all of it.

You can select **Send** while the recording or transcription is still running.
Sending stops the microphone and queues the message with its voice token.
Delivery starts when every recording is ready. If transcription fails, the
thread shows why. **Retry transcription** uses the saved audio and resumes the
queued send when it succeeds. **Send without recording** queues the same
message with a short note in place of the failed recording.

**Every other text box** has the same Record voice and Recordings buttons: a
new task's details, the note on each multiple-choice question, a
care-taker's instructions and a prompt template. The token and the
transcript work the same way, and a box whose text is a draft (a new task,
the question notes) keeps an unfinished recording's token, so its
transcript lands when the draft is opened again. These boxes send no audio,
only the transcript: their File it, Answer, Start or Save waits until every
recording in them is transcribed. A recording made outside a message box is
filed under the desk's own node `_desk/voice`, and their Recordings lists
every recording, to insert any transcript.

**A model that hears gets the recording itself.** A message to a Paseo agent
whose model takes audio (`HearsAudio` in `paseo inspect --json`) carries each
recording as audio; the agent does not get the transcript, which may be wrong.
The transcript goes along for you: Paseo shows it on the recording's pill, and
the desk keeps it in the thread, where the message says **as a recording**.
The message box says so before you send, and **Send as text instead**
(`SPC i t`) sends the transcript. The desk also sends text, as to any other
model, for a transcript you edited, for a recording over 25 MB (about 13
minutes), and when the agent runs on another machine than the one that serves
the dashboard, since recordings stay there.

Edit the transcript freely before sending; an edited transcript still counts
as the recording's. If you delete a recording's token before its transcript
arrives, **Send** asks whether to put it back at the end or leave it out,
since you have not seen what it said. It does not ask about a transcript you
saw and then deleted, or about a failed recording. Deleting a recording under
**Recordings** also removes its token from the message box.

The running desk server owns transcription. Its config can select a backend
and set the recording retention period.

```toml
[voice]
stt_backend = "paseo"
keep_days = 7
```

- `paseo` is the default. It connects to the local running Paseo daemon
  using its own runtime endpoint and local credential. The daemon chooses the
  speech engine. Paseo defaults to local Parakeet through sherpa-onnx and can
  be configured to use another engine.
- `handy` uses the local Unix control socket of a Handy build with live
  socket transcription. Open Handy and select a streaming-capable model.
  Set `handy_socket` to the absolute socket path if Handy and the desk use
  different temporary directories.
- `command` runs the `command` string under `sh` and streams signed 16-bit
  little-endian PCM at 16 kHz (mono) to stdin. The program should read audio
  as it arrives, print newline-delimited JSON objects such as
  `{"type":"partial","text":"so far"}` and
  `{"type":"final","text":"finished text"}` to stdout, and exit successfully
  after stdin reaches EOF. Configure the command to make it available for
  retries with that backend too.

**Recordings** is available beside the composer and globally under
**Settings**. Recordings stay available for seven days from capture by default.
`voice.keep_days = 0` keeps them until manually deleted. `agent-desk gc`
prunes recordings independently of attachment retention, and
`agent-desk gc --dry-run` previews both. Recordings are kept on the server
that received them, under its media directory.
