package telegram

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/tg"
)

// api_id and api_hash come together; with them the limit is MTProto's.
func TestLoadMTProto(t *testing.T) {
	base := "bot_token = \"1:T\"\nchat_id = \"42\"\n"
	for body, want := range map[string]string{
		base + "api_id = 12345\n":                       "together",
		base + "api_hash = \"abc\"\n":                   "together",
		base + "api_id = -5\napi_hash = \"abc\"\n":      "negative",
		base + "api_id = 12345\napi_hash = \"  \"\n":    "together",
		base + "api_id = \"12345\"\napi_hash = \"a\"\n": "api_id",
	} {
		if _, _, err := Load(write(t, body, 0o600)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want an error naming %q", body, err, want)
		}
	}
	c, ok, err := Load(write(t, base+"api_id = 12345\napi_hash = \"abc\"\n", 0o600))
	if !ok || err != nil || c.APIID != 12345 || c.APIHash != "abc" || !c.MTProto() {
		t.Fatalf("load: %v %v %+v", ok, err, c)
	}
	if c.MaxBytes() != 2000<<20 {
		t.Fatalf("MTProto limit %d", c.MaxBytes())
	}
	c.MaxUploadMB = 100
	if c.MaxBytes() != 100<<20 {
		t.Fatalf("max_upload_mb 100 over MTProto: %d", c.MaxBytes())
	}
	c.MaxUploadMB = 4000
	if c.MaxBytes() != 2000<<20 {
		t.Fatalf("max_upload_mb above MTProto's own limit: %d", c.MaxBytes())
	}
	if plain := (Config{MaxUploadMB: 4000}); plain.MTProto() || plain.MaxBytes() != 4000<<20 {
		t.Fatal("max_upload_mb without MTProto (a local Bot API server) is no longer honoured")
	}
}

func TestPeer(t *testing.T) {
	for id, want := range map[string]tg.InputPeerClass{
		"123456789":      &tg.InputPeerUser{UserID: 123456789},
		" 7 ":            &tg.InputPeerUser{UserID: 7},
		"-4567":          &tg.InputPeerChat{ChatID: 4567},
		"-999999999999":  &tg.InputPeerChat{ChatID: 999999999999},
		"-1001234567890": &tg.InputPeerChannel{ChannelID: 1234567890},
		"-1000000000001": &tg.InputPeerChannel{ChannelID: 1},
	} {
		got, err := Peer(id)
		if err != nil || got.String() != want.String() {
			t.Errorf("Peer(%q) = %v, %v; want %v", id, got, err, want)
		}
	}
	for _, bad := range []string{"", "0", "@someone", "12.5"} {
		if _, err := Peer(bad); err == nil {
			t.Errorf("Peer(%q) took it", bad)
		}
	}
}

// One session file per bot, private, and replaced whole.
func TestSessionFile(t *testing.T) {
	dir := t.TempDir()
	c := Config{BotToken: "777:SECRET"}
	p := c.sessionFile(dir)
	if filepath.Base(p) != "telegram-777.session" || strings.Contains(p, "SECRET") {
		t.Fatalf("session file %s", p)
	}
	if (Config{BotToken: "odd"}).sessionFile(dir) != filepath.Join(dir, "telegram-bot.session") {
		t.Fatal("a token with no numeric id")
	}
	s := fileSession{p}
	if _, err := s.LoadSession(context.Background()); err == nil {
		t.Fatal("a missing session loaded")
	}
	if err := s.StoreSession(context.Background(), []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := s.StoreSession(context.Background(), []byte("two")); err != nil {
		t.Fatal(err)
	}
	b, err := s.LoadSession(context.Background())
	st, _ := os.Stat(p)
	if err != nil || string(b) != "two" || st.Mode().Perm() != 0o600 {
		t.Fatalf("stored %q %v, mode %v", b, err, st.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".telegram-session-*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

// Sends take turns on a session: a second waits for the first.
func TestLockSession(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s")
	unlock, err := lockSession(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	if _, err := lockSession(ctx, p); err == nil || !strings.Contains(err.Error(), "another Telegram send") {
		t.Fatalf("a held lock was taken: %v", err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		u, err := lockSession(context.Background(), p)
		if err != nil {
			t.Error(err)
			return
		}
		u()
	}()
	time.Sleep(100 * time.Millisecond)
	unlock()
	wg.Wait()
}

// An MTProto error never repeats the bot token or the api_hash.
func TestScrubHidesAPIHash(t *testing.T) {
	c := New(Config{BotToken: "777:SECRET", APIID: 1, APIHash: "feedface"})
	if s := c.scrub("x 777:SECRET y feedface"); strings.Contains(s, "SECRET") || strings.Contains(s, "feedface") {
		t.Fatalf("scrubbed: %q", s)
	}
}
