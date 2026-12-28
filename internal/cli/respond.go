package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// responding is how an agent item responds to the user, whatever its kind
// (desk.AgentItem): to a message or an answer on the desk (--re), or to
// something asked in chat (--re-chat). Either puts the item in that
// thread. tell, done and deliverable share it; ask has its own because a
// question response also needs a level.
type responding struct {
	re, asked string
}

func respondingOf(o opts) (responding, error) {
	r := responding{re: strings.TrimSpace(o.vals["re"]), asked: strings.TrimSpace(o.vals["re-chat"])}
	if o.set["re"] && r.re == "" {
		return r, usagef("--re needs the id of the message or answer you respond to")
	}
	if o.set["re-chat"] && r.asked == "" {
		return r, usagef("--re-chat needs what the user asked in chat, quoted or in a line")
	}
	if r.re != "" && r.asked != "" {
		return r, usagef("give --re (a message on the desk) or --re-chat (a question asked in chat), not both")
	}
	return r, nil
}

func (r responding) on() bool { return r.re != "" || r.asked != "" }

// node is the node to write at: nodeArg when given, else the node of the
// message or answer responded to when this session holds it.
func (a *App) respondingNode(r responding, nodeArg string) (string, error) {
	if r.re == "" || nodeArg != "" {
		return nodeArg, nil
	}
	node, err := a.reNode(r.re)
	if err != nil {
		return "", err
	}
	if node != "" {
		return node, nil
	}
	return nodeArg, nil
}

// apply records the response on extra and returns the ref and a default
// title ("Re: <what it responds to>"). It refuses a --re that is not a
// message or answer sent to node.
func (r responding) apply(d *desk.Desk, node string, extra map[string]any) (ref, title string, err error) {
	if r.asked != "" {
		extra["asked"] = r.asked
		return "", "Re: " + clipLine(r.asked, 60), nil
	}
	if r.re == "" {
		return "", "", nil
	}
	return linkResponse(d, r.re, node, extra)
}

// cmdDeliverable files a deliverable: something the user can open or
// download now (a deployment, an Android package, a release), with how to
// try it on stdin. It is listed in Deliverables, above Responses, and may
// respond to a message like any agent item.
func (a *App) cmdDeliverable(args []string) error {
	o, err := parse(args, []string{"quiet"}, append([]string{"title", "url", "key", "replaces", "project", "node", "re", "re-chat"}, attachOpts...), 0, 0)
	if err != nil {
		return err
	}
	r, err := respondingOf(o)
	if err != nil {
		return err
	}
	if o.bools["quiet"] && !r.on() {
		return usagef("--quiet goes with --re or --re-chat")
	}
	title := strings.TrimSpace(o.vals["title"])
	if title == "" {
		return usagef("deliverable needs --title: what it is, such as 'Android APK 1.4.2' or 'Site deployed to staging'")
	}
	link := strings.TrimSpace(o.vals["url"])
	if link != "" && !desk.OpenableURL(link) {
		return usagef("--url must be an http or https address, or an app link such as myapp://open?x=1 (not javascript:, vbscript:, file: or data:), not %q", link)
	}
	hasFile := false
	for _, kv := range o.seq {
		hasFile = hasFile || kv[0] == "attach"
	}
	if link == "" && !hasFile {
		return usagef("a deliverable is something to open or download: give --url, --attach FILE --caption '...', or both (anything else is a tell)")
	}
	body, err := a.stdinText()
	if err != nil {
		return err
	}
	extra := map[string]any{}
	if link != "" {
		extra["url"] = link
	}
	if err := keyOpt(o, extra); err != nil {
		return err
	}
	if o.bools["quiet"] {
		extra["quiet"] = true
	}
	if err := a.attach(o, extra); err != nil {
		return err
	}
	nodeArg, err := a.respondingNode(r, o.vals["node"])
	if err != nil {
		return err
	}
	var retired retiredItems
	if err := a.agentWrite(o.vals["project"], nodeArg, "deliverable", func(from ident.From, node string, d *desk.Desk) ([]store.Event, error) {
		ref, _, err := r.apply(d, node, extra)
		if err != nil {
			return nil, err
		}
		if err := retired.replaces(a, o, d, from, "deliverable", extra); err != nil {
			return nil, err
		}
		e := a.event("deliverable", node, from, "cli", extra)
		e.Title, e.Body, e.Ref = title, body, ref
		retired.note(d, e)
		return []store.Event{e}, nil
	}); err != nil {
		return err
	}
	retired.report(a)
	a.hintUnplaced(extra, body)
	return nil
}

// keyOpt stores --key in meta.key: a newer item of the same kind and key in
// the project supersedes this one (desk.SupersededBy).
func keyOpt(o opts, extra map[string]any) error {
	if !o.set["key"] {
		return nil
	}
	k := strings.TrimSpace(o.vals["key"])
	if k == "" {
		return usagef("--key needs a name, such as ypaseo-merge")
	}
	extra["key"] = k
	return nil
}

// retiredItems remembers which items a new item supersedes, by --key or
// --replaces, to say so once it is committed.
type retiredItems struct {
	ids      []string // by key
	key      string
	replaced []string // by --replaces
	kept     []string // answered questions --replaces named
}

func (r *retiredItems) note(d *desk.Desk, e store.Event) {
	r.key = desk.KeyOf(e)
	r.ids = nil
	for _, id := range d.Retires(e) {
		if !slices.Contains(r.replaced, d.Display(id)) {
			r.ids = append(r.ids, d.Display(id))
		}
	}
}

// replaces checks --replaces and stores the items it names in
// meta.replaces: items of the same kind on a node this session holds (its
// own, or one it took over) or filed by this session. An answered
// question is left out: it keeps its answer.
func (r *retiredItems) replaces(a *App, o opts, d *desk.Desk, from ident.From, kind string, extra map[string]any) error {
	r.replaced, r.kept = nil, nil
	delete(extra, "replaces")
	var toks []string
	for _, kv := range o.seq {
		if kv[0] == "replaces" {
			toks = append(toks, strings.Split(kv[1], ",")...)
		}
	}
	if len(toks) == 0 {
		return nil
	}
	held := map[string]bool{}
	for _, j := range a.held(d, from) {
		held[j.Path] = true
	}
	var ids []string
	for _, tok := range toks {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			if o.set["replaces"] && len(toks) == 1 {
				return usagef("--replaces needs the id of the %s it revises", kindNoun(kind))
			}
			continue
		}
		x, err := d.Resolve(tok)
		if err != nil {
			return err
		}
		switch {
		case x.Kind != kind:
			return usagef("--replaces %s: that is not a %s; a %s replaces only another %s", tok, kindNoun(kind), kindNoun(kind), kindNoun(kind))
		case !held[x.Path] && (from.Session == "" || sessionOf(x) != from.Session):
			return usagef("--replaces %s: it is %s's, a node this session does not hold; replace only your own nodes' items (or take the node over first)", d.Display(x.ID), x.Path)
		case kind == "ask" && d.AnswerID(x.ID) != "":
			r.kept = append(r.kept, d.Display(x.ID))
			continue
		}
		if !slices.Contains(ids, x.ID) {
			ids = append(ids, x.ID)
			r.replaced = append(r.replaced, d.Display(x.ID))
		}
	}
	if len(ids) > 0 {
		extra["replaces"] = ids
	}
	return nil
}

func kindNoun(kind string) string {
	switch kind {
	case "ask":
		return "question"
	case "done":
		return "done report"
	}
	return kind
}

// report prints the retired items, once the write went through.
func (r *retiredItems) report(a *App) {
	if len(r.replaced) > 0 {
		fmt.Fprintf(a.Stderr, "agent-desk: replaces %s\n", strings.Join(r.replaced, ", "))
	}
	if len(r.ids) > 0 {
		fmt.Fprintf(a.Stderr, "agent-desk: retires %s (same key %s)\n", strings.Join(r.ids, ", "), r.key)
	}
	for _, id := range r.kept {
		fmt.Fprintf(a.Stderr, "agent-desk: %s is answered already, so it keeps its answer\n", id)
	}
}
