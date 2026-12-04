package telegram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "telegram.toml")
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad(t *testing.T) {
	if _, ok, err := Load(filepath.Join(t.TempDir(), "none.toml")); ok || err != nil {
		t.Fatalf("a missing file: %v %v", ok, err)
	}
	good := "bot_token = \"1:T\"\nchat_id = \"42\"\nauto_send = [\"APK\", \".tar.gz\", \" \"]\n"
	if _, _, err := Load(write(t, good, 0o644)); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("a file others may read: %v", err)
	}
	if _, _, err := Load(write(t, "chat_id = \"42\"\n", 0o600)); err == nil || !strings.Contains(err.Error(), "bot_token") {
		t.Fatalf("no token: %v", err)
	}
	c, ok, err := Load(write(t, good, 0o600))
	if !ok || err != nil {
		t.Fatalf("load: %v %v", ok, err)
	}
	for name, want := range map[string]bool{"app-debug.apk": true, "APP.APK": true, "src.tar.gz": true, "notes.pdf": false, "apk": false, "": false} {
		if c.Auto(name) != want {
			t.Errorf("Auto(%q) = %v", name, !want)
		}
	}
	if c.MaxBytes() != 50<<20 {
		t.Fatalf("default limit %d", c.MaxBytes())
	}
}

// The token is in every request's address, so no error may repeat it.
func TestErrorsHideTheToken(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("no route " + r.URL.Path))
	}))
	defer ts.Close()
	const token = "777:SECRET"
	c := New(Config{BotToken: token, ChatID: "42", APIURL: ts.URL})
	err := c.SendMessage(context.Background(), "hi")
	if err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "<bot_token>") {
		t.Fatalf("server error: %v", err)
	}
	c.APIURL = "http://127.0.0.1:1"
	err = c.SendMessage(context.Background(), "hi")
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("connection error: %v", err)
	}
}
