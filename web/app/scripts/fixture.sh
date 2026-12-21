#!/bin/zsh -f
# Builds a desk of fabricated data for looking at the dashboard and the inbox:
# three projects, open questions (one from another host), notices, slots, a
# done report and an old quiet run.
#
#   scripts/fixture.sh DIR      # the desk goes to DIR/desk; DIR/src holds fake repositories
#
# AGENT_DESK_BIN names the binary (default: agent-desk on PATH). The run
# coordinator is a stand-in Paseo agent, served by a fake paseo in DIR/bin
# that cannot queue and sends nothing; messages to the others go to a
# stand-in deliver_command. Then:
#   PATH=DIR/bin:$PATH PASEO_HOME=DIR/paseo AGENT_DESK_CONFIG=DIR/config.toml \
#     AGENT_DESK_HOME=DIR/desk AGENT_DESK_HOST=host-a agent-desk serve --listen 127.0.0.1:7792
set -e
[[ $# -eq 1 && -n "${1}" ]] || { print -u2 "usage: fixture.sh DIR"; exit 2 }
dir=${1:A}
B=${AGENT_DESK_BIN:-agent-desk}
export AGENT_DESK_HOME=${dir}/desk AGENT_DESK_HOST=host-a AI_AGENT=claude-code_x
unset PASEO_AGENT_ID TMUX_PANE TMUX TMUX_SUBAGENT_NODE
[[ -e ${AGENT_DESK_HOME} ]] && { print -u2 "fixture.sh: ${AGENT_DESK_HOME} exists; pick a new DIR"; exit 1 }
# The desk's own config, before the first write: without it every write below
# would run the user's real notify_command, and fabricated questions would
# reach their phone. It names no notify_command; messages go to a stand-in.
mkdir -p ${dir}
print -r -- 'deliver_command = "cat > /dev/null"' > ${dir}/config.toml
export AGENT_DESK_CONFIG=${dir}/config.toml
root=${dir}/src
mkdir -p ${root}/example-proj/.git ${root}/site/.git ${root}/paper-figs/.git
mkdir -p ${dir}/bin ${dir}/paseo/agents/example
cat > ${dir}/bin/paseo <<'P'
#!/bin/sh
# A stand-in for paseo: its send cannot queue, and sends nothing.
case "$*" in
  *--help*) echo 'Usage: paseo send [options] <agent> <prompt>'; echo '  --behavior <b>  steer or interrupt' ;;
  *) echo '{"disposition":"steered"}' ;;
esac
P
chmod +x ${dir}/bin/paseo
export PATH=${dir}/bin:${PATH} PASEO_HOME=${dir}/paseo
paseo_id=11111111-0000-4000-8000-000000000001
print -r -- '{"id":"'${paseo_id}'","title":"Rerun coordinator","labels":{},"persistence":{"nativeHandle":"00000000-0000-4000-8000-000000000001"}}' \
  > ${dir}/paseo/agents/example/${paseo_id}.json
s() {
  if [[ ${1} == 1 ]]; then
    PASEO_AGENT_ID=${paseo_id} CLAUDE_CODE_SESSION_ID="00000000-0000-4000-8000-00000000000${1}" "${@:2}"
  else
    CLAUDE_CODE_SESSION_ID="00000000-0000-4000-8000-00000000000${1}" "${@:2}"
  fi
}
cd ${root}/example-proj
s 1 ${B} join rerun-nov/coord >/dev/null
s 1 ${B} set status $'Seeds 3/5 done. ETA 14:00.\nWaiting: the answer on the split.' >/dev/null
# Tasks: what comes next is the open ones, what is finished their notes.
t1=$(s 1 ${B} task add --title 'Rerun seeds 1 to 3' --brief 'The label fix changed the inputs; rerun the first three seeds.')
t2=$(s 1 ${B} task add --title 'Check the loader cache' --brief 'Make sure the cached batches predate nothing stale.')
t3=$(s 1 ${B} task add --title 'Plot per-seed curves' --brief 'One figure per seed for the appendix.')
s 1 ${B} task add --title 'Finish seeds 4 and 5' --brief 'The last two seeds, then the table.' >/dev/null
s 1 ${B} task add --title 'Write the comparison table' --brief 'Seeds against the baseline, in results.md.' >/dev/null
s 1 ${B} task start ${t1} >/dev/null
s 1 ${B} task done ${t1} --note $'Seeds 1-3 in results/rerun-nov/; all within 0.2% of the baseline.\nChecked against the logs.' >/dev/null
s 1 ${B} task done ${t2} --note 'Cache rebuilt after the label fix (prep.py at a0be15b); batch hashes match.' >/dev/null
s 1 ${B} task drop ${t3} --note 'Superseded by the combined loss figure.' >/dev/null
s 1 ${B} ask --blocked --title 'Which split for the rerun?' >/dev/null <<'Q'
The rerun needs a train/test split, and the cached one predates the
label fix in `prep.py`.

- **A. Reuse the cached split.** Fast, but scores are not comparable with
  runs after the fix.
- **B. Regenerate it.** About an hour longer; consistent with the fix.

**I recommend B**: the rerun exists to compare against post-fix runs.
Q
s 2 ${B} join rerun-nov/coord/eval-lead >/dev/null
s 2 ${B} set status 'Evaluating seed 2 on the held-out set.' >/dev/null
s 3 ${B} join rerun-nov/coord/eval-lead/plots >/dev/null
s 3 ${B} set status 'Plotting loss curves.' >/dev/null
s 3 ${B} set artifacts $'/tmp/example/plots/loss-seed2.png\n/tmp/example/plots/loss-all.png' >/dev/null
s 2 ${B} tell --title 'Seed 2 diverged: bad shard' >/dev/null <<'R'
Shard 17 has duplicated rows; seed 2 drew it. Re-running without it.
R
s 1 ${B} tell --re-chat 'Is the rerun still on track for 14:00?' >/dev/null <<'R'
**Yes, about 14:10.** Seed 2 lost twenty minutes to a bad shard; the rest are on pace.
R
# A conversation: the user messages the agent behind the notice, which
# responds; deliveries go to a stand-in deliver_command.
u() { env -u AI_AGENT -u CLAUDE_CODE_SESSION_ID -u CODEX_THREAD_ID -u CODEX_SESSION_ID -u ANTIGRAVITY_CONVERSATION_ID "$@" }
notice=$(${B} show --format json | python3 -c 'import json,sys; v=json.load(sys.stdin); print(next(i["display_id"] for g in v["new"] for i in g["items"] if i["event"].get("title", "").startswith("Seed 2")))')
msg=$(u ${B} reply --notify-remote always ${notice} 'Skip shard 17 for every seed, not just seed 2.' 2>/dev/null)
s 2 ${B} tell --re ${msg} >/dev/null <<'R'
Done: shard 17 is excluded for all seeds now. Seeds 1 and 3 do not need a rerun; they never drew it.
R
u ${B} pref set notify.remote always --class ask-blocked >/dev/null 2>&1
u ${B} pref set deliver.behavior queue --scope site >/dev/null 2>&1
findings=$(cd ${root}/example-proj && s 1 ${B} set findings $'Seed 2 diverges at step 400.\nSeeds 1 and 3 match the baseline within 0.2%.')
${B} pin ${findings} >/dev/null
cd ${root}/site
s 4 ${B} join adhoc/deploy >/dev/null
s 4 ${B} set status 'Waiting on DNS.' >/dev/null
s 4 ${B} ask --default 'keep the legacy feed for a month' --title 'Drop the legacy feed?' >/dev/null <<'Q'
Nobody has fetched the legacy feed for 30 days.
Dropping it simplifies the build. I will keep it a month unless told otherwise.
Q
s 4 ${B} tell --title 'deploy ok' </dev/null >/dev/null
cd ${root}/paper-figs
# Edits to pick from: Markdown options (a diff in place) beside their context,
# and a question left in literal text.
cat > ${dir}/edits.json <<'J'
{"questions": [
  {"text": "Which wording for the **first sentence**?", "markdown": true, "recommended": "B", "options": [
    {"label": "Keep it", "detail": "The bridge was closed in March because the inspectors found cracks in two of its cables, and it stayed closed until autumn."},
    {"label": "Tighten it", "detail": "The bridge ~~was~~ closed in March ~~because the~~ **after** inspectors found cracks in two ~~of its~~ cables**,** and ~~it~~ stayed closed until autumn."},
    {"label": "Say *when* it ~~closed~~ **reopened**", "detail": "The bridge was closed in March because the inspectors found cracks in two of its cables, and it ~~stayed closed until autumn~~ **reopened on 4 October**. Dates: `logs/bridge_*_~~v2~~.csv`, [the notice](https://example.org/notice)."}]},
  {"text": "Replace the second paragraph?", "markdown": true, "options": [
    {"label": "Keep it", "detail": "Unchanged."},
    {"label": "Rewrite it", "detail": "The town has one other crossing.\n\n~~It is worth noting that the closure had a number of effects on the town, some of which were expected and some of which were not. Shops on the east bank reported fewer visitors, the ferry ran more often than it ever had, and the school moved its opening hour so that children who came from the west bank would have the time to make the longer trip.~~\n\n**The closure cut the town in two. Shops on the east bank lost a third of their visitors. The ferry doubled its runs, and the school opened an hour later so that children from the west bank could make the longer trip.**\n\nThe council met twice that summer."}]},
  {"text": "Which files does the next pass cover?", "multi": true, "options": [
    "drafts/*_v2.md and drafts/**/notes.md", {"label": "~/plans/~~old~~.md", "detail": "the name has the tildes in it"}]}]}
J
s 1 ${B} ask --blocked --title 'Three edits to the bridge article' --choices ${dir}/edits.json >/dev/null <<'Q'
Struck text goes, **bold** text is new, the rest is unchanged.

## First sentence

It is long, and the reader learns why only at the end.

[[choice 1]]

## Second paragraph

It lists effects without saying which mattered.

[[choice 2]]

## Next pass

[[choice 3]]

Nothing changes until you answer.
Q
s 5 ${B} join figs-oct/coord >/dev/null
s 5 ${B} set status 'Finished; see report.' >/dev/null
# A done report, an old quiet run and another host's run, as raw events.
python3 - <<'PY' | ${B} import >/dev/null 2>&1
import json, datetime, random
A = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
def ulid(ts):
    ms = int(datetime.datetime.fromisoformat(ts).timestamp() * 1000)
    t = "".join(A[(ms >> (5 * (9 - i))) & 31] for i in range(10))
    return t + "".join(random.choice(A) for _ in range(16))
def ev(i, ts, host, kind, path, **kw):
    kw["id"] = kw.pop("fixed", None) or ulid(ts)
    m = {"from": {"agent": "claude", "session": "00000000-0000-4000-8000-0000000000%02d" % i}, "source": "cli"}
    m.update(kw.pop("meta", {}))
    e = {"id": kw.pop("id"), "ts": ts, "host": host, "kind": kind, "path": path, "meta": m}
    e.update(kw); print(json.dumps(e))
now = datetime.datetime.now().astimezone()
def t(**d): return (now - datetime.timedelta(**d)).isoformat(timespec="milliseconds")
ev(5, t(seconds=0), "host-a", "done", "paper-figs/figs-oct/coord", id="01KZZZZZZZZZZZZZZZZZZZDN01", title="Figures for the October draft", body="All six figures regenerated.", meta={"report": "/tmp/example/report.org"})
ev(6, t(days=5), "host-a", "join", "paper-figs/old-run/coord", id="01JA0000000000000000000Q01")
ev(6, t(days=5), "host-a", "set", "paper-figs/old-run/coord/status", id="01JA0000000000000000000Q02", body="Paused until the reviewers reply.")
ev(7, t(hours=2), "host-b", "join", "example-proj/gpu-sweep/coord", id="01KY0000000000000000000H01")
ev(7, t(hours=2), "host-b", "set", "example-proj/gpu-sweep/coord/status", id="01KY0000000000000000000H02", body="Sweep 12/40 on the remote box.")
m40 = ulid(t(minutes=40))
ev(0, t(minutes=39), "host-a", "delivered", "example-proj/rerun-nov/coord", id=ulid(t(minutes=39)), ref=m40, meta={"via": "paseo", "behavior": "steer", "disposition": "steered"})
ev(0, t(minutes=40), "host-a", "reply", "example-proj/rerun-nov/coord", fixed=m40, body="What is left after seed 5?", meta={"from": {}, "source": "web", "to": {"agent": "claude", "session": "00000000-0000-4000-8000-000000000001"}, "to_host": "host-a", "behavior": "steer"})
ev(0, t(minutes=10), "host-a", "reply", "example-proj/gpu-sweep/coord", id=ulid(t(minutes=10)), body="Stop at 30 if the loss has flattened.", meta={"from": {}, "source": "web", "to": {"agent": "claude", "session": "00000000-0000-4000-8000-000000000007"}, "to_host": "host-b", "behavior": "steer"})
ev(7, t(hours=1), "host-b", "ask", "example-proj/gpu-sweep/coord", id="01KY0000000000000000000H03", level="blocked", title="Raise the budget cap?", body="The sweep will exceed the cap at run 30.\nA. Raise it.\nB. Stop at 30.\nI recommend B.")
PY
echo fixture ready
