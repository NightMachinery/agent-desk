{{- /* What the desk tells a care-taker about its wards, as things happen
(caretaker.go). .Care is the care id; .Events what happened, each with
.Kind (warn, returned, still, gone or ended), .ID, .Short, .Title, .When
(the reset, for warn and still), .Why and .Warned (returned: it was warned
first); .Remaining the wards it still covers (.ID, .Short, .Title). */ -}}
From the desk, about your wards (care {{.Care}}):
{{range .Events}}
{{- if eq .Kind "warn"}}
- {{.Title}} ({{.ID}}): its quota returns {{.When}}. Finish or park what you are doing for it now, then write its final note (`agent-desk caretaker note {{.Short}}`): what is done, what is in flight, what it should do first. At the reset the desk gives it its role back and wakes it with your log.
{{- else if eq .Kind "returned"}}
- {{.Title}} ({{.ID}}) has its role back ({{.Why}}): its desk nodes are its own again and it was sent your log. Stop working for it.{{if not .Warned}} You had no warning of this, so if something of its work is in flight in your hands, tell it directly (`paseo send {{.ID}} ...`).{{end}}
{{- else if eq .Kind "still"}}
- {{.Title}} ({{.ID}}) is still out of quota after the reset you were warned of{{if .When}}; its quota now returns {{.When}}{{end}}. Go on covering it.
{{- else if eq .Kind "gone"}}
- {{.Title}} ({{.ID}}) was archived. Stop working for it; leave its desk nodes (`agent-desk leave PATH`) unless the user tells you otherwise.
{{- else if eq .Kind "ended"}}
- The user ended your care of {{.Title}} ({{.ID}}): its desk nodes are its own again, and it gets your log when it wakes. Stop working for it.
{{- end}}
{{- end}}
{{if .Remaining}}
You still cover: {{range $i, $w := .Remaining}}{{if $i}}; {{end}}{{$w.Title}} ({{$w.Short}}){{end}}.
{{- else}}
No ward remains: your care is over. If the user gave you other work (a care-taker started by hand often has some), carry on with it. Otherwise go dormant: run `agent-desk standby` where agent-quotas runs, then end your turn.
{{- end}}
