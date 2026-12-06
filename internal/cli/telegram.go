package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/config"
	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/media"
	"github.com/NightMachinery/agent-desk/internal/store"
	"github.com/NightMachinery/agent-desk/internal/telegram"
)

// autoSendRetries are the waits before each new try of an automatic send
// that failed: a machine that just lost its connection gets a while to get
// it back.
var autoSendRetries = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// telegramPath is where telegram.toml is read from: beside config.toml.
func (a *App) telegramPath() string {
	return telegram.Path(config.Path(a.Env.Getenv, a.Env.Home))
}

// telegramConfig reads telegram.toml. A scratch or test store reads none,
// as it runs none of the user's hooks.
func (a *App) telegramConfig() (telegram.Config, bool, error) {
	if a.foreignStore() {
		return telegram.Config{}, false, nil
	}
	return telegram.Load(a.telegramPath())
}

// telegramClient is a client for c that keeps its MTProto session (when
// api_id is set) in the desk's directory, outside any repository.
func (a *App) telegramClient(c telegram.Config) *telegram.Client {
	cl := telegram.New(c)
	cl.SessionDir = a.Home
	return cl
}

// telegramFiles are the files of deliverable e that go to Telegram: those
// the dashboard offers as downloads, or with auto, those auto_send names.
func telegramFiles(c telegram.Config, e store.Event, auto bool) []media.Ref {
	if e.Kind != "deliverable" {
		return nil
	}
	var out []media.Ref
	for _, r := range media.Of(e) {
		if r.Kind() == "file" && (!auto || c.Auto(r.Name)) {
			out = append(out, r)
		}
	}
	return out
}

// sendTelegram sends the files of deliverable e to the user's chat and says
// what it did. A file over the server's limit is not uploaded: a message
// names it instead, with a link to the item when base_url is set.
func (a *App) sendTelegram(ctx context.Context, c telegram.Config, d *desk.Desk, e store.Event, auto bool) (string, error) {
	refs := telegramFiles(c, e, auto)
	switch {
	case e.Kind != "deliverable":
		return "", usagef("%s is not a deliverable", d.Display(e.ID))
	case len(refs) == 0:
		return "", usagef("%s has no file to send", d.Display(e.ID))
	}
	cl := a.telegramClient(c)
	cfg, _ := a.config()
	link := itemURL(cfg, d, e)
	title := e.Title
	if title == "" {
		title = d.Display(e.ID)
	}
	var done []string
	report := func() string {
		if len(done) == 0 {
			return ""
		}
		return strings.Join(done, " ") + " "
	}
	for _, r := range refs {
		if !r.Present(a.Home) {
			return report(), fmt.Errorf("%s%s is not on this machine: deleted by gc, or not fetched yet", report(), r.Name)
		}
		if r.Size > c.MaxBytes() {
			msg := fmt.Sprintf("%s: %s (%s) is over the %d MB a bot may upload, so it was not sent.", title, r.Name, media.Size(r.Size), c.MaxBytes()>>20)
			if link != "" {
				msg += "\nGet it from the desk: " + link
			}
			if err := cl.SendMessage(ctx, msg); err != nil {
				return report(), fmt.Errorf("%s%w", report(), err)
			}
			done = append(done, fmt.Sprintf("%s (%s) is over Telegram's %d MB limit for bots: sent a message naming it instead.", r.Name, media.Size(r.Size), c.MaxBytes()>>20))
			continue
		}
		lines := []string{title}
		if r.Caption != "" && r.Caption != r.Name {
			lines = append(lines, r.Caption)
		}
		lines = append(lines, desk.NodeOf(e)+" · "+d.Display(e.ID))
		if link != "" {
			lines = append(lines, link)
		}
		if err := cl.SendDocument(ctx, r.Path(a.Home), r.Name, strings.Join(lines, "\n")); err != nil {
			return report(), fmt.Errorf("%ssending %s: %w", report(), r.Name, err)
		}
		done = append(done, fmt.Sprintf("Sent %s (%s) to Telegram.", r.Name, media.Size(r.Size)))
	}
	return strings.TrimSpace(report()), nil
}

// autoSend starts sending the auto_send files of the deliverables just
// filed on this machine, in a detached `telegram --auto`, so the upload
// never holds up the agent's command. Each machine sends only its own, so
// a deliverable is sent once however many machines have Telegram set up.
func (a *App) autoSend(evs []store.Event) {
	c, ok, err := a.telegramConfig()
	if err != nil {
		fmt.Fprintf(a.Stderr, "agent-desk: warning: %v\n", err)
		return
	}
	if !ok || len(c.AutoSend) == 0 {
		return
	}
	var ids []string
	for _, e := range evs {
		if e.Host == a.Host && len(telegramFiles(c, e, true)) > 0 {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	if err := a.spawn(append([]string{"telegram", "--auto"}, ids...)); err != nil {
		fmt.Fprintf(a.Stderr, "agent-desk: warning: telegram: %v\n", err)
	}
}

// cmdTelegram sends deliverables' files to Telegram: `telegram <id>...`
// sends every file each offers, `telegram --test` sends a test message,
// and `telegram --auto <id>...` (run by autoSend) sends the files auto_send
// names, trying again for a while when it fails.
func (a *App) cmdTelegram(args []string) error {
	o, err := parse(args, []string{"test", "auto"}, nil, 0, -1)
	if err != nil {
		return err
	}
	c, ok, err := a.telegramConfig()
	if err != nil {
		return err
	}
	if !ok {
		return usagef("Telegram is not set up here: write %s (see Send to Telegram in docs/usage.md)", a.telegramPath())
	}
	ctx := context.Background()
	if o.bools["test"] {
		if err := a.telegramClient(c).SendMessage(ctx, "agent-desk on "+a.Host+" can reach you here."); err != nil {
			return err
		}
		fmt.Fprintln(a.Stdout, "Sent a test message to Telegram.")
		return nil
	}
	if len(o.pos) == 0 {
		return usagef("telegram takes the ids of deliverables, or --test")
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	for _, tok := range o.pos {
		e, err := d.Resolve(tok)
		if err != nil {
			return err
		}
		if !o.bools["auto"] {
			note, err := a.sendTelegram(ctx, c, d, e, false)
			if err != nil {
				return err
			}
			fmt.Fprintln(a.Stdout, note)
			continue
		}
		for try := 0; ; try++ {
			note, err := a.sendTelegram(ctx, c, d, e, true)
			if err == nil {
				fmt.Fprintf(a.Stderr, "agent-desk: telegram: %s: %s\n", d.Display(e.ID), note)
				break
			}
			fmt.Fprintf(a.Stderr, "agent-desk: telegram: %s: %v\n", d.Display(e.ID), err)
			if note != "" || try >= len(autoSendRetries) || a.WaitHooks {
				break // a partial send is not repeated, which would send its first files twice
			}
			time.Sleep(autoSendRetries[try])
		}
	}
	return nil
}

// apiTelegram sends a deliverable's files to Telegram: the dashboard's
// Telegram button. The files go from this machine, which must have them.
func (s *server) apiTelegram(app *App, body request) (any, error) {
	c, ok, err := app.telegramConfig()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, usagef("Telegram is not set up on %s: write %s", app.Host, app.telegramPath())
	}
	d, err := app.load()
	if err != nil {
		return nil, err
	}
	e, err := d.Resolve(body.ID)
	if err != nil {
		return nil, err
	}
	note, err := app.sendTelegram(context.Background(), c, d, e, false)
	if err != nil {
		return nil, err
	}
	return map[string]string{"note": note}, nil
}
