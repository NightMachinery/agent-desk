{{- /* Sent by Codex rotation to the parent of a Codex agent that stopped at a
usage limit, once per outcome: .ID and .Title name the child, .Restarted that
the desk restarted it on an account with quota, .Resumed that it was also told
to carry on; without .Restarted no account has quota, and .Note says when one
does (.Waiting) or why rotation gave up. Keep the first word: it marks the prompt as automatic. */ -}}
[agent-desk] Your Codex child "{{.Title}}" ({{.ID}}) stopped at a usage limit.
{{- if .Resumed}} The desk has restarted it on an account with quota and told it to carry on. You need do nothing: do not reload, prompt or replace it.
{{- else if .Restarted}} The desk has restarted it on an account with quota, but did not tell it to carry on (its auto-continue is off, or the message failed). Prompt it yourself when you want it to go on; it needs no reload.
{{- else if not .Waiting}} The desk cannot restart it: {{.Note}} The user has to fix that. If the work cannot wait, archive the child first and then give the work to another agent, so that two never write in one place.
{{- else}} {{.Note}} The desk will restart it then, so do not reload or prompt it. If the work cannot wait, archive the child first and then give the work to another agent, so that two never write in one place.
{{- end}} This is an automatic message, not the user; `agent-desk codex status {{.ID}}` says where it stands.
