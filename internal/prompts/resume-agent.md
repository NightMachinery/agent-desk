{{- /* Sent to a stopped Paseo agent by Resume (Stopped by an error, or Out of
quota), or by agent-quotas when its pause ends (agent-desk prompt resume):
.ID and .Title name it, .Error is what its failed turn said (empty when it
stopped at a usage limit), .Login whether that is a login error,
.Auto that the desk resumes it on its own (auto-continue), not at the user's
word, .Recheck that it stopped a while ago and should ask its parent (.Parent)
first, .Reserve that it was interrupted to keep an account's reserve (the
account and why), .Paused when the user paused it (empty: nobody did) and
.Ended what ended that pause (empty: someone resumed it). */ -}}
{{if .Paused}}Continue: the user paused you on {{.Paused}}{{if .Ended}}, and that pause has ended: {{.Ended}}{{else}}, and now you are resumed{{end}}. Pick up the work you were doing, checking first what was finished, so nothing is done twice.{{else -}}
Continue: your last turn stopped {{if .Reserve}}because it was interrupted: your account reached the share of its quota kept for the user ({{.Reserve}}), and it has room for you again{{else if .Error}}with an error ("{{.Error}}"){{else}}at your usage limit{{end}}{{if .Login}}, and the user has logged in again{{end}}. {{if .Auto}}Auto-continue is on for you, so the desk resumes you.{{else}}The user asked you to resume.{{end}} Pick up the work that turn was doing, checking first what it finished, so nothing is done twice.{{end}}{{if .Recheck}}

You were stopped for a while, and your parent agent, {{.Parent}}, may have moved on: given your task to another agent, done it itself, or changed its plan. Before doing more, run `paseo inspect` on it. If it is archived or gone, do not message it (a message would wake it): check whether your work was finished or taken over elsewhere, stop if it was or you cannot tell, and tell the user briefly what you found. Otherwise message it with where you stopped and what you would do next, ask whether to go on, then end your turn and wait for its answer.{{end}}
