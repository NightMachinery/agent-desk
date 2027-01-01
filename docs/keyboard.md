# Driving the dashboard from the keyboard

The dashboard can be used without a mouse, in the style of Doom Emacs's evil
mode: modal keys, a `SPC` leader with a which-key popup, `M-x`, and link hints
for anything else. Press `?` on the page for a cheatsheet, and `TAB` in it
(or `SPC h b`) for every binding that applies where you are. Every button's
tooltip names its key. Any key can be changed in your keys file (see "Your
own keys"). This page explains the model.

## Modes

- **Normal** (the default): keys are commands.
- **Insert**: a text box or a dropdown has focus, and keys type. `Esc`,
  `C-g` or `C-[` leaves it, keeping the text, and the box stays *selected*
  (a dashed outline): keys are commands again, you can move around, and `i`
  goes back into it with the cursor where it was. `M-DEL`
  (Option/Alt+Backspace) deletes backward as in Doom: the blanks before the
  cursor, else the line break, else the word or the punctuation run, never
  past the start of the line. In a message box,
  ⌘/Ctrl+Enter sends. In a question's multiple choices it moves to the
  next unanswered question (with the cursor in its text field), and sends
  the answer once none other is open.
- **Visual**: `V` starts it on the open item; moving with `j`/`k` selects
  every row from there. Moving only selects: the rows it passes stay unread
  (opening an item reads it everywhere else). `d`, `U` and `p` then act on
  the selection; `Esc` ends it and clears the selection, reading nothing.

A number before a motion repeats it: `5j` moves five items down.

The mode line along the bottom shows the mode, the pane keys act on, keys
typed so far (`SPC b-`), the position in the list and the current view. It
appears only where a mouse or trackpad is the pointer, so a phone keeps its
layout.

## Panes

On a wide screen the page has three panes: the sidebar, the list and the
detail. Keys like `j`, `k`, `gg` and `G` act on the focused pane, which the
keyboard marks with a line along its top.

- `C-w h` / `C-w l` (or `SPC w h` / `SPC w l`) focus the pane to the left or
  right; `C-w w` the next one. Clicking in a pane focuses it too, and so
  does moving into a box there by key (`i`, `r`, `a`, an `f` hint): after
  `Esc` leaves the box, `j` and `k` scroll that pane.
- In the list, `l`, `o` or `RET` reads the open item in the detail pane, and
  `h` goes to the sidebar. In the detail pane `h` comes back to the list and
  `q` closes the item.
- `M-1`, `M-2`, `M-3` (or `SPC w 1`, `2`, `3`) go straight to the sidebar,
  the list or the detail.

The layout is kept per device, in the browser:

- **Resize:** drag the line between two panes; it settles on the default
  width when close to it, and a double-click goes straight there. `Esc`
  during a drag puts everything back as it was. `C-w <` / `C-w >` make the focused pane 40 pixels narrower or
  wider (`5 C-w >` five times that); the detail gives to or takes from the
  list.
- **Hide:** `C-w c` hides the focused pane, the sidebar or the list (the
  detail stays); `SPC t b` and `SPC t l` hide or show the sidebar and the
  list from anywhere. The button at the top right of the sidebar hides it with
  a click. Dragging the line towards the pane's left edge snaps the pane shut
  as you go, and dragging back out snaps it open again. A hidden pane leaves a
  thin rail: click it, or drag its edge out, to bring the pane back.
  `C-w h` / `C-w l` pass a hidden pane by, but going to it by name (`h` from
  the list, `M-1`) shows it again.
- **Fullscreen:** `C-w o` (or `SPC t f`) shows only the focused pane, across
  the whole window; every key that changes the focused pane switches which
  one shows (`C-w h` / `C-w l` / `C-w w`, `M-1` to `M-3`, `h` and `l`). A
  click that opens something shows its pane, as on a phone: a row or a page
  opens in the detail, a project in the list. `C-w o` again shows every pane.
- `C-w =` brings every pane back at its default width, out of fullscreen.
- The mode line's buttons at its right end do the same with the mouse:
  hide or show the sidebar and the list, and fullscreen, where they become a
  tab per pane.

On a phone, or a window under 900 pixels wide, there is one pane at a time
(the list, or the open item) and the layout above does not apply.

## The list

- `j` / `k`: the next or previous item, opened as you move (it is marked
  read, as a click would). `gg` / `G`: the first or last item.
- `}` / `{`: the first item of the next or previous section (Needs you,
  Stopped by an error, Out of quota, Deliverables, Pinned, Responses to
  you, New).
- `za` folds or unfolds the section the open item is in; `zc` / `zo` fold
  or unfold it, `zM` / `zR` every section. A folded section stays folded on
  this device, and `j` / `k` skip its items. Clicking a section's title does
  the same.
- `zg` folds or unfolds the run heading (project / run) over the open item,
  in its section only; the chevron before the heading does the same. `zR`
  unfolds those too.
- `C-d` / `C-u`: scroll half a page.
- `J` / `K` (or `C-j` / `C-k`) move to the next or previous item from any
  pane.
- `n` (the item page's Next button too): the next open item (an open
  question or an unread item, never a pinned one, and never one already
  read) in the auto-navigation order, the same one moving on after an
  answer follows: the items opened least first, then blocked questions,
  questions with a default, deliverables, responses and notices, then the
  oldest (Settings, "Auto-navigation", changes it; see
  [usage.md](usage.md)). The item `n` opens stays unread while you read
  it, as one the page moves to after an answer does: `n` again (or `d`,
  answering, a message, or opening another item) reads it, and so does `N`
  back from it: you chose to see it, so `n` does not show it again. `N`
  (the Previous button too) retraces your steps, back to the item each came
  from, though leaving it has read it by now; `n` then goes forward again
  along them, read or not, back to where you were, and only then to the
  next open item. A link you follow in the item pane (an item's id in a text,
  a task's subtask, a line on the Tasks page) is a step too: `N` returns to the
  item or page you clicked it in, with the list and scroll position as they
  were and the link focused. Opening an item from the list
  forgets the trail `N` left ahead. The page
  moving on by itself after an answer or a message is such a step too, so
  `N` returns to the item you answered, as the toast's Back does (the
  button shows `N`), even after the item has left the list; the item the
  page moved you to stays unread then. With nothing to retrace, `N` goes to
  the item before in the list. When nothing open is
  left anywhere, `n` says "🎉 All caught up" and opens the Tasks page here,
  even an empty one (the toast's Back returns; pressing `n` again pulses
  the toast instead of adding another). An item `n` or the page moved to
  counts as dealt with here, since leaving it reads it. When
  only the item shown is still open (a question, an item with a draft, a
  delivery not opened yet), `n` stays and the same toast says "Nothing else
  open: this is the last one". Answering or sending on your last open item
  shows the same toast beside its own, with a Tasks button that shows `n`.
  A toast button that a key also does shows that key, from your keymap.

## The detail pane

`j` / `k` scroll a line, `C-d` / `C-u` half a page, `C-f` / `C-b` a page,
`gg` / `G` to the top or bottom.

## The open item

- `a`: answer the question. `t`: take the recommendation or the default.
- `r`: message its agent (on a node page, the coordinator). `i`: back into
  the selected box (the one `Esc` left), else the first message box on the
  page (on Tasks, the new task's details). `R`: reply to an entry of its conversation (with several, hints
  label the reply buttons): the box then replies to that entry, until you
  send or press the ✕ beside "Replying to" (`SPC i c`). `O` and `D`: open
  or dismiss a deliverable shown in its conversation (hints label the
  buttons when there are several).
- `z a` (or `SPC b f`): fold an entry of its conversation to its first line, or
  unfold it (hints label the chevrons when there are several). `z M` and
  `z R` (`SPC b F`, `SPC b U`) fold or unfold every entry. The `z` keys
  work with the item's pane focused; in the list they fold sections.
- `d`: mark read (on a question, dismiss it) and move on as after an
  answer, as Settings say; an item a draft keeps unread stays, and its toast
  asks. On an item already read, go to the next open one, as `n` does. `U`: mark unread; on a dismissed
  question, put it back in Needs you. `p`: pin or unpin. With a selection,
  these act on every selected item.
- `u`: undo. It presses Undo on the newest toast that offers one (marking
  read, a dismissal, a discarded draft, a deferral, a task checked off), so
  it works while that toast is up; each Undo button shows `u`.
- `x`: select or unselect it.
- `yy` copies a link to it, `yi` its id, `ya` its agent's Paseo id, `yr`
  the session's resume command, `yp` the path, `yf` anything on screen
  that can be copied, by hint (see below), `ym` its full text as Markdown (the title as a heading, then the
  body; a question adds its default and its choices). The two icons beside
  the agent's name copy the Paseo id and the resume command too.
- `yf` puts a letter on everything that can be copied: inline code, code
  blocks, links (their address), ids, what each Copy button copies, and every
  event (its id and text). Type the letter to copy it, `Esc` to cancel. It
  works in a sheet too, such as a login's code.
- `c` files a new task (capture).
- `go` opens its node, `gw` shows everything its session wrote, `gt` the item
  its conversation is about.

## The leader, SPC

`SPC` starts a sequence; wait a moment and the which-key popup lists what can
follow, with groups in colour. Each group means what it means in Doom, and an
entry reuses the letter of its short key (`p` pins, so `SPC b p` pins).

- `SPC SPC`: find anything by name: every command that applies here (with its
  keys, so the palette also teaches them), then every project, run and agent.
- `SPC ,` or `SPC b b`: switch to an item in the list.
- `SPC RET` (or `SPC d f`): go to a project, run or agent. The places you
  went to lately come first, most recent at the top, then the rest in the
  tree's order. The place shown now waits in its spot in the tree instead of
  topping the list, so `SPC RET RET` goes back to where you were before, as
  alt-tab does. What you type narrows them as `fzf --exact` does (see
  below).
- `SPC :`, `:` or `M-x`: commands only. Every command is listed, including the
  ones without a key.
- `SPC b`: the open item: `a` answer, `t` take, `r` message, `R` reply to an
  entry, `O` / `D` open or dismiss a deliverable in its conversation, `d` read, `u` unread, `p` pin, `x` select, `n` / `N` the next or
  previous open item, `o` its node, `w` what its session wrote, `e` export it
  with its conversation as one .org file.
- `SPC i`: the message box: `i` write in it, `f` attach a file, `v` start or
  stop a voice recording (also `M-'`, which works while you type too, in
  any text box with a microphone: the one you are typing in), `r` pick a
  recording to insert its transcript, `@` insert an agent's id (it types
  `@@`, which you can do yourself; `C-r a` while you type), `n` "Notify me", `s` "Send
  how?", `x` discard the draft (with Undo; in the New task form, its draft),
  `c` stop replying to an entry, `a` in the New task form, pick where the
  task goes again (also `M-a`, which works while you type).
- `SPC n`: new: `t` a task (also `c`; it asks where the task goes first, see
  "Filing a new task" below; in its form `⌘ RET` files it, `ESC` in
  a field leaves insert mode and a second `ESC` closes the form, `C-g` closes
  it from anywhere), `m` a message to the coordinator, `v` a velocity
  report request.
- `SPC d`: the node shown: `f` find and go to a project, run or agent (as
  `SPC RET`), `u`
  up, `h` the top, `d` mark everything under it read, `s` its notify
  settings, `a` archive its coordinator's Paseo agent, `e` export it as one
  .org file, `i` export its inbox.
- `SPC o`: open a page: `d` Storage (what old sessions and app builds take,
  and their cleanup), `s` / `S` settings here or global, `v` / `V` the
  Verbatim log here or everywhere, `t` / `T` Tasks here or everywhere, `r`
  recordings, `o` the order of the list's sections (in Settings, with the
  first handle focused; `↑` / `↓` on a handle move its section), `n` the
  auto-navigation criteria (the same, for its criteria; the kind cards are
  further down), `a` reminders to agents
  and the prompt templates (in Settings), `f` edit focus sets, `m` the Sync
  page (how this desk syncs with your other machines; clicking this
  machine's name at the top of the sidebar opens it too), `u` the Spend
  page (what OpenCode's calls cost, and each seat's credit), `c` the Codex
  page (the ChatGPT accounts signed in on each machine, rotation between
  them, how much stays free, the programs on another machine that use them,
  and Codex's shared settings), `g` the same page at those programs, `p` the
  switches that make your other machines copy this one's Paseo and Claude
  Code settings (in Settings).
- `SPC q`: the session: `r` reload the page (also `g R`), `s` take the screen
  back from an agent holding the lock.
- `SPC s s` search, `SPC s c` clear the search; `/` searches too.
- `SPC t`: toggles: `a` show all, `h` also what you read in the last hour,
  `o` oldest first, `r` last read first (from Unread it lists the last
  hour's read items too), `s` select mode, `d`
  which deliverables to list (unread latest, latest, all), `t` the Tasks
  section's menu (open only, or also those finished in the last 15 minutes
  to 30 days), `n` how far back the node panel's Recently finished goes
  (the last hour to the last week), `c` auto-continue, `C` let the agent's auto-continue follow
  its default again, `b` / `l` hide or show the sidebar or the list, `f`
  fullscreen (see Panes).
- `SPC x`: selecting: `a` every item, `c` clear, `d` mark every unread item
  in the list read.
- `SPC w`: panes, as `C-w`, and `s` / `d` the sidebar or the detail.
- `SPC h`: help. `SPC h b` (or `SPC ?`) lists every binding that applies here;
  `?` shows the cheatsheet. `SPC h k` then a key sequence says what that key
  runs here and what it does elsewhere, without running it (`C-g` cancels).
  `SPC h f` picks any command, available here or not, and shows its keys and,
  when it does not apply, what it needs.

`g` goes somewhere: `g c` / `g C` Tasks here or everywhere (on the page `/`
searches; the list's Tasks section folds like the others), `g a` recordings,
`g s` / `g S` settings, `g v` / `g V` the Verbatim log, `g m` the Sync page
(`m` for machines), `g u` the Spend page (`u` for usage), `g k` the Secrets page (`k` for keys), `g h` the top, `g r` refresh, `g R` reload the page.

## The localleader, `,` (or `SPC m`)

`,` and `SPC m` start the keys that only the open thing has. The same letter
means the same idea across kinds: `o` opens, `r` retries or replaces, `y` and
`n` say yes and no. With nothing open that has its own keys, `,` says so and
swallows the next key, so it never runs a short key by accident.

- A task: `s` ask where it stands, `d` done, `D` drop, `x` drop with a
  reason, `z` defer, `Z` defer for quota, `u` undefer, `o` reopen with a
  note, `l` start an agent on it.
- A deliverable: `o` open its link or HTML report, `g` download its file, `w` Works: send
  with "This worked." in front, and mark it read, `d` Dismiss: mark it
  read without sending anything (`d` alone does the same).
- A question asking for the screen: `y` grant, `a` approve at a later time
  (focuses the time field, filled with the time you approved last: `RET`),
  `l` approve for that last time in one key, `n` deny (`d` denies too:
  a screen request is not dismissed), `s` ask: send what the answer box
  holds as a message, leaving the request open.
- A question asking for a secret: `i` its field, `s` show or hide what
  is typed, `l` how long it lasts, `e` approve each use, `g` give it. A
  request to use one: `y` approve, `n` deny. Revoking, on the Secrets page,
  has no key: run `secret-revoke` by name on the secret in focus.
- A message that failed: `r` retry the delivery, `t` retry the
  transcription, `s` send it without the recording.
- An out-of-quota agent, or one stopped by an error, while focus is in
  that section: `a` archive, `r` replace, `d` dismiss, `p` ask its parent
  to reassign it, `c` resume (stopped by an error), `y` copy the picked ids
  (also `y q`). With focus on an agent's
  card, they act on that agent, else on the first. Out of quota only: `t`
  start a care-taker for the selected agents, or for that one, and `T` end
  the agent's care ([care-takers](usage.md#care-takers)).
- Settings: `o` / `O` the section order or back to the default, `n` / `N`
  the auto-navigation criteria (fewer views, kind, nearness, age) or back to
  the default, `a` / `A` its kinds or back to the default, `c` fewer views
  on or off, `k` kind on or off, `h` nearness on or off, `d` oldest or
  newest first, `r` render
  the org files now, `e` export the desk as one .org file, `E` as a zip, `p`
  push to this device on or off, `t` a test push, `l` copy the push logs,
  `b` copy Brave's push setting.
- The Verbatim log: `m` show older messages.
- The Spend page: `w` / `f` / `m` / `q` the last 7, 14, 30 or 90 days (a
  week, a fortnight, a month, a quarter), `t` show or hide the table, `o`
  connect an OpenRouter management key, `a` an Alibaba AccessKey (on a page
  whose seats can use one), `i` an OpenAI admin key, `b` enter OpenAI's
  balance (once its key is connected), `s` sign in Alibaba's CLI (when it is signed
  out).

In the pickers (`SPC SPC`, `SPC h f`, `SPC ,`, `M-x`) the words you type match in any
order, each as plain text, a regular expression or an initialism (`mrt` for
"Mark read toggle").

The two pickers that choose a place by name, `SPC RET` and the New task
form's "File the task at…", match as `fzf --exact` does instead, and keep
their own order (the most recent first) while you narrow:

- every word must appear as typed, in any order: `draft writer` finds
  `paper/draft/coordinator/writer`, `dw` finds nothing;
- case is ignored unless the word has a capital letter;
- `^paper` must start the name, `writer$` must end it, and `^paper/draft$`
  is the whole name;
- `!figs` must not appear (also `!^paper` and `!coordinator$`);
- less often needed: `'pdw` matches its letters in order (fuzzy), `a | b`
  matches either word, and `\ ` is a space.

In every picker `C-n` / `C-p`, `C-j` / `C-k`, `TAB` / `S-TAB` or the arrows
move, `PgDn` / `PgUp` move a page, `M-<` / `M->` go to the first or the last,
`RET` picks, and `Esc`, `C-g` or `C-[` closes.

**Filing a new task** (`c`) asks where it goes first, in "File the task
at…": the node the form starts at (the open item's node when you press `c`
on an item, else the page's), then the nodes you filed tasks at most
recently, then the rest in the tree's order. `RET` picks one and moves on to
the details box; `Esc` keeps the node it started at and moves on too. `M-a`
(or `SPC i a`, or the "At" dropdown) changes it later. A draft opened back
into the form keeps its node and goes straight to the details. A phone gets
the same picker, its filter box focused so a few letters find the node, and
the list ends above the on-screen keyboard; its "At" field is a button that
opens the picker again. A run or project holding a single agent is not
offered: the agent's own path says where it is.

The recent places and the recent filings are kept in this browser, so each
device learns its own.

`M-x` and `SPC SPC` order commands as Doom's `M-x` does (counsel with amx):
with nothing typed, the last 7 you ran come first, most recent first, then
the rest by how often you ran them, then shorter names, then A to Z; what you
type keeps that order with shorter matches first. `M-p` and `M-n` step back
and forward through what you typed in it before. `M-x` also works while you
type in a box; `Esc` brings you back to the box, and after a pick `i` does.
The order and the history are kept in this browser.

## Anything else: hints

`f` puts a short label on everything clickable on screen (buttons, links,
fields, the controls inside an open sheet). Type a label to click it, or to
focus it if it is a field. `Esc` cancels. Hints reach whatever has no key of
its own.

`yf` labels every event on screen instead: the list's rows, the entries of
the open conversation, and the open item. Typing a label copies that event as
its id and its text, such as `m-6599: yf should show hints…`, so a paste
carries its reference.

## Going places

`-` goes up one level of the path, `gh` to everything, `gx` leaves the role
shown for everything but keeps the open item or page (the bar's ×), `gs` to
the settings for the current view, `gS` to the global settings, `gv` to the Verbatim log
for the current view, `gV` to the whole Verbatim log, `gr` refreshes, `gR`
reloads the page (drafts are kept), as the "dashboard has been updated"
strip's Reload does. On the
Verbatim log, `/` focuses its search box.

## Sheets

Every dialog is a sheet: the menus that slide up ("Send how?", "Notify me",
settings) and the prompts ("This agent's cache is probably cold", Replace).
They take `j` / `k` (or `C-n` / `C-p`) to move between their controls, `RET`
to press one, `f` for hints, and `q`, `Esc` or `C-g` to close. In a text box
or a picker, `Esc` first leaves it, as it does everywhere; with hints showing
it cancels them. On a choice of options (Replace's providers) the arrows pick
the next one. Other keys do nothing while a sheet is open.

## Back out with Esc

Outside a text box, `Esc` (or `C-g`) undoes one thing at a time: visual
mode, then the selection, then the open item, then the settings page or the
Verbatim log, then the search. The selected box loses its outline with the
first of these, so leaving a reply box and closing its item takes two
presses.

## Your own keys

Put a keys file next to the desk's `config.toml`, normally
`~/.config/agent-desk/keys.edn`, on the machine the desk runs on. It holds
only your changes, and every device uses it. Saving it applies it at once,
without reloading the page. When `agent-desk serve` starts and finds no
such file, it creates one that changes nothing: short comments on the
format and a few examples, commented out (the template is
`internal/cli/keys-template.edn`). The cheatsheet (`?`) names the file. The format is the evilify skill's shared EDN
keymap format (`evilify/keymap-edn.md` in the
[evilify skill](https://github.com/NightMachinery/evilify-skill)):

```clojure
; ~/.config/agent-desk/keys.edn
{:normal {"g c"   nil             ; remove a built-in key
          "C-c t" :tasks          ; add one: a chord and a command
          "SPC q" "quit"}         ; label a prefix in the key guide
 :list   {"x" :fold}}             ; a key for one pane only
```

A chord maps to a command keyword, to `nil` (remove the built-in key with
that chord in that map), or to a string, which labels a prefix. An entry
replaces the built-in one with the same chord in the same map. `SPC h f`
finds a command's name; the built-in keys are in
`web/app/src/lib/keys.edn`.

**The maps**, from the most specific down:

- `:dialog`: while a sheet or the image viewer is open, only these keys work
  (in the viewer `h` / `l` and the arrows step through the images);
- a context map for what is open, holding the keys typed after the
  localleader: `:task`, `:deliverable`, `:screen`, `:secret`, `:message`, `:quota`,
  `:paused`, `:settings`, `:verbatim` and `:spend`;
- the focused pane's: `:list`, `:detail` or `:side`;
- `:normal`;
- `:insert`, inside a text box (then the only one). Its chords start with
  `C-` or `M-`, so they never type.

A key in a more specific map hides the same chord below it, and also a chord
it collides with as a prefix: a `"z"` command in `:detail` hides `:normal`'s
`"z ..."` keys while the detail pane has focus.

**Extensions** beyond the shared format's portable subset:

- `:localleader ["," "SPC m"]`: the chords that start the context maps
  (these are the defaults);
- `:keyless [:command ...]`: commands left without a key on purpose;
- a string value labels a prefix;
- an uppercase letter is `S-` with the letter (`"G"` is `"S-g"`);
- an `M-` chord names the key pressed, not the character Option types on a
  Mac (as on a US layout): `"M-'"` is Option+', `"M-e"` Option+e;
- Purple's names are aliases for Doom's: `Up`, `PgUp`, `F1`, `Backspace`,
  `Delete` and so on, and `Ctrl+`, `Alt+`, `Shift+`, `Super+` for the
  modifiers.

**What your file may not do:** take or remove `ESC` or `C-g` (they always
back out), or `C-[` in a text box; bind a digit at the start of a chord
(digits start a count); bind Command (`s-`) chords, which the browser keeps;
or remove the last key for `:m-x`.

**When the file has an error** (EDN that does not parse, an unknown map or
command, two entries with the same chord, a chord that runs a command and
also starts a longer one, a value that is not a keyword, `nil` or a string),
none of it applies: the built-in keys stay in use, and a strip above the list
names the entry and its line. The file may be at most 64 KiB.

## For developers

The engine is `web/app/src/lib/keys.svelte.js`: tokens, modes, panes,
sequences, which-key, hints, the palette, the command table, and
describe-key/describe-command. The commands are in
`web/app/src/lib/keymap.js`, each defined once:

    command('pin', 'Pin or unpin', run, { pane, when, need, palette, anywhere })

Keys are bound to command names in `web/app/src/lib/keys.edn`, in the format
above, and the user's file overlays it. `lib/keyfile.js` reads and checks
both files and builds the effective map; it knows nothing of the page, so
`keyfile.test.js` runs it under node, and checks that `keys.edn` builds
against the commands in `keymap.js`.

`pane` limits a command to `side`, `list`, `detail` or `dialog` (a sheet);
`when` hides it when it does not apply (from which-key, `?`, `M-x` and
`SPC SPC`; its key then says what it needs), and `need` says what it needs,
which `SPC h f` shows; `palette: false` keeps it out of `M-x`; `anywhere`
lets it work inside a sheet (bind it in `:dialog` too). Dispatch, which-key,
the pickers, the binding list, tooltips, the cheatsheet and the describe
sheets all read the same effective map, so a new page or action needs only a
`command()` to be reachable by name, and an entry in `keys.edn` for a key. So
a change that adds a page, panel or action adds its command too; otherwise
the new feature is mouse-only. Most commands press the same button a click
would: tag the button `data-cmd="name"` in its component and call
`click('name')`, so the key and the click cannot drift apart.
Every action is reachable from the keyboard or deliberately not, and
`keyfile.test.js` checks it: a command with no key fails unless `keys.edn`
lists it under `:keyless` (with the reason in a comment), and a `<button>`
fails unless it carries `data-cmd` (a command, a tag a command presses, or a
`buttonCmds` alias) or `data-keys="none"`. Mark a button `data-keys="none"`
when it acts on one row (hints reach it) or belongs to a dialog's own form
(Tab and `RET` reach it).
`lib/shortcuts.js` holds the cheatsheet (rows name commands, not keys) and
`tip(label, button)`, the tooltip naming a button's key; a button whose
`data-cmd` differs from its command's name gets an entry in its
`buttonCmds`. A control with `data-cmd` needs no `tip()`: the tooltip adds
its key when the title names none, and shows a card with its label and key
when it has no title (not on touch, which shows no keys). Use `tip()` where
the command differs from what `data-cmd` names, such as a hints command for
a per-row button.
A button that copies something also carries `data-copy`, so `y f` puts a
letter on it (`lib/copyable.js`).
A command that belongs to one kind of thing (a task, a deliverable, the
Settings page) goes in that kind's context map, after the localleader.
`ctx.context` in `keymap.js` names the kind open now: a zone tagged
`data-context` holding focus (the Out of quota section), else the page, else
the open item's kind. Inside such a zone, `cmdEl` prefers the button in the
focused card tagged `data-scope`.
`click()` on a disabled button says its tooltip, which is the reason.
A disabled control says why in its tooltip: spread `off(title, [condition,
reason]...)` from `lib/why.js` on it instead of writing `disabled=` and
`title=` separately, so the reason cannot drift from the condition. Hover
styles go on `:hover:not(:disabled)`, so a disabled button never looks live.
`components/Keys.svelte` draws the mode line, which-key, the binding list, the
describe sheet, the palette and the hints.
`openPalette(title, items, { match: 'exact', cancel })` narrows with the
`fzf --exact` matcher (`lib/exact.js`) instead of M-x's orderless one
(`lib/mx.js`), keeping the items' order, and runs `cancel` when the palette
closes without a pick; `lib/recent.js` keeps the per-device recency lists.
A modal is a `Sheet` (`components/Sheet.svelte`; `done=""` drops its Done for
a sheet with its own Cancel, tagged `data-cmd="sheet-close"`). The keymap
knows a sheet by `role="dialog"` and draws its hints above it. A native
`<dialog>` shown with `showModal()` sits in the browser's top layer, over the
hints and the guide and making them inert, and a component that stops every
keydown keeps all keys from the keymap: `keyfile.test.js` fails on either.
A component that handles a key itself takes only that key, and leaves Escape
to key UI that is up (`keyUiOpen()`) and to a focused field.
