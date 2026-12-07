package cli

// Tap diagnostics: the dashboard records the presses on its buttons and what
// they did (lib/tapdiag.js) and posts them here in batches, so a press that
// seems lost on a phone can be found afterwards. Each event is a line of
// diag/taps.jsonl in the desk's home, with the page's build and browser;
// the file is kept under diagMaxBytes by moving it to taps.1.jsonl. No
// typed text is recorded, only what was pressed.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

const diagMaxBytes = 20 << 20

var diagMu sync.Mutex

func (s *server) apiDiag(w http.ResponseWriter, r *http.Request) {
	if err := s.sameOrigin(r); err != nil {
		jsonError(w, http.StatusForbidden, err.Error())
		return
	}
	var body struct {
		Build  string            `json:"build"`
		UA     string            `json:"ua"`
		Page   string            `json:"page"`
		Events []json.RawMessage `json:"events"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		jsonError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	var b bytes.Buffer
	for _, e := range body.Events {
		line, err := json.Marshal(map[string]any{"build": body.Build, "ua": body.UA, "page": body.Page, "e": e})
		if err == nil {
			b.Write(append(line, '\n'))
		}
	}
	if err := appendDiag(s.a.Home, b.Bytes()); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]int{"recorded": len(body.Events)})
}

func appendDiag(home string, lines []byte) error {
	if len(lines) == 0 {
		return nil
	}
	diagMu.Lock()
	defer diagMu.Unlock()
	dir := filepath.Join(home, "diag")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "taps.jsonl")
	if st, err := os.Stat(path); err == nil && st.Size()+int64(len(lines)) > diagMaxBytes {
		_ = os.Rename(path, filepath.Join(dir, "taps.1.jsonl"))
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(lines); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
