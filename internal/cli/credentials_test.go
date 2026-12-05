package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestCredentialsProxy(t *testing.T) {
	h := newHarness(t)
	var got []string
	fakeKeeper(t, h, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/credentials":
			w.Write([]byte(`{"schema_version":1,"credentials":[{"name":"openrouter-management","present":false}]}`))
		case r.Method == "POST" && r.URL.Path == "/v1/credentials/openrouter-management":
			var body struct{ Values map[string]string }
			json.NewDecoder(r.Body).Decode(&body)
			if body.Values["key"] == "sk-or-v1-refused000" {
				w.WriteHeader(422)
				w.Write([]byte(`{"error":"Not saved: OpenRouter answered 401","code":"check_failed"}`))
				return
			}
			w.Write([]byte(`{"ok":true,"message":"Works","credential":{"present":true,"last4":"…1234"}}`))
		case r.Method == "DELETE":
			w.Write([]byte(`{"ok":true,"credential":{"present":false}}`))
		default:
			http.NotFound(w, r)
		}
	})
	_, hd := testServer(t, h)
	code, body, _ := do(t, hd, "GET", "/api/credentials", "", nil)
	if code != 200 || !strings.Contains(body, `"available":true`) || !strings.Contains(body, "openrouter-management") {
		t.Fatalf("list: %d %s", code, body)
	}
	// Writes need the dashboard's header.
	save := `{"name":"openrouter-management","values":{"key":"sk-or-v1-fake001234"}}`
	if code, _, _ := do(t, hd, "POST", "/api/credentials", save, map[string]string{"Content-Type": "application/json"}); code != 403 {
		t.Fatalf("no header: %d", code)
	}
	code, body, _ = do(t, hd, "POST", "/api/credentials", save, dashboard)
	if code != 200 || !strings.Contains(body, `"last4":"…1234"`) || strings.Contains(body, "sk-or-v1-fake001234") {
		t.Fatalf("save: %d %s", code, body)
	}
	code, body, _ = do(t, hd, "POST", "/api/credentials", `{"name":"openrouter-management","values":{"key":"sk-or-v1-refused000"}}`, dashboard)
	if code != 422 || !strings.Contains(body, "Not saved: OpenRouter answered 401") || strings.Contains(body, "refused000") {
		t.Fatalf("refused: %d %s", code, body)
	}
	code, _, _ = do(t, hd, "POST", "/api/credentials", `{"name":"openrouter-management","remove":true}`, dashboard)
	if code != 200 || got[len(got)-1] != "DELETE /v1/credentials/openrouter-management" {
		t.Fatalf("remove: %d %v", code, got)
	}
	if code, _, _ := do(t, hd, "POST", "/api/credentials", `{"name":"../x"}`, dashboard); code != 400 {
		t.Fatalf("bad name: %d", code)
	}
}
