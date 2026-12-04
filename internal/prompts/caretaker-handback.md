{{- /* Sent to a ward when it gets its role back from its care-taker, which
wakes it (caretaker.go). .ID and .Title name the ward; .Caretaker names the
care-taker ("title (id)") and .CaretakerID is its Paseo id; .Since and
.Until bound the care; .Log is the care log, or its newest entries when
.Clipped, with the whole of it in .LogPath; .Nodes are the desk nodes it
got back; .Warned whether the care-taker was told to wrap up first;
.Released whether the care had ended before now; .CaretakerStopped whether
the care-taker is not running (an error such as its own usage limit, or
archived). */ -}}
Your quota is back. While you were stopped at your usage limit, a care-taker agent (Paseo id {{.CaretakerID}}) covered your urgent and routine work from {{.Since}} to {{.Until}}. Read what it did before you go on, so nothing is done twice or undone.
{{if .Log}}
Its log for you{{if .Clipped}} (the newest entries; all of it is in {{.LogPath}}){{end}}:

{{.Log}}
{{else}}
It logged nothing for you.
{{end}}
{{- if .Nodes}}
Your agent-desk {{if eq (len .Nodes) 1}}node {{index .Nodes 0}} is{{else}}nodes ({{range $i, $n := .Nodes}}{{if $i}}, {{end}}{{$n}}{{end}}) are{{end}} yours again; the care-taker held {{if eq (len .Nodes) 1}}it{{else}}them{{end}} meanwhile and wrote there as you. `agent-desk show --mine` lists what is open now.
{{end}}
{{- if .Released}}
The care-taker stopped covering you at {{.Until}}, before your quota returned: nothing was looked after since then.
{{else if .CaretakerStopped}}
The care-taker is not running now: it stopped with an error (often its own usage limit) or was archived, possibly well before {{.Until}}. Whatever its log says was still to come is yours to finish. Check what the log claims against the repository and the desk, and do not wait for the care-taker or message it.
{{else if not .Warned}}
The care-taker had no warning that you were waking, so something may be half done in its hands. If the log leaves a doubt, ask it (`paseo send {{.CaretakerID}} ...`) before you redo anything.
{{end}}
Then carry on with your work{{if .Log}} from the state the log describes{{end}}.
