package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// codexCaller sends one request at a time to Codex.
type codexCaller interface {
	call(method string, params any) error
	close()
}

// codexAt starts Codex's server on the home folder home.
func (a *App) codexAt(ctx context.Context, home string) (codexCaller, error) {
	if a.CodexServer != nil {
		return a.CodexServer(home)
	}
	s, err := startCodexServer(ctx, home)
	if err != nil {
		return nil, err // not a nil *codexServer in the interface
	}
	return s, nil
}

// deleteThread has Codex delete the session id: its transcript, if it is
// still there, and its row in Codex's index. Codex deletes the sessions it
// started too.
func deleteThread(s codexCaller, id string) error {
	err := s.call("thread/delete", map[string]string{"threadId": id})
	if err != nil && strings.Contains(err.Error(), "no rollout found") {
		return nil
	}
	return err
}

// codexServer is a `codex app-server` the desk asks for one thing at a time:
// to write settings, or to delete sessions.
type codexServer struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *json.Decoder
	cancel context.CancelFunc
	id     int
}

func startCodexServer(ctx context.Context, home string) (*codexServer, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, "codex", "app-server")
	cmd.Dir, cmd.WaitDelay = home, 2*time.Second
	cmd.Env = append(envFor("codex", os.Environ()), "CODEX_HOME="+home)
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		return nil, err
	}
	s := &codexServer{cmd: cmd, in: in, out: json.NewDecoder(out), cancel: cancel}
	err = s.call("initialize", map[string]any{"clientInfo": map[string]string{"name": "agent-desk", "version": "1"}})
	if err == nil {
		_, err = in.Write([]byte(`{"method":"initialized"}` + "\n"))
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *codexServer) close() {
	s.in.Close()
	s.cancel()
	_ = s.cmd.Wait()
}

func (s *codexServer) call(method string, params any) error {
	s.id++
	b, err := json.Marshal(map[string]any{"id": s.id, "method": method, "params": params})
	if err != nil {
		return err
	}
	if _, err := s.in.Write(append(b, '\n')); err != nil {
		return err
	}
	for {
		var r struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := s.out.Decode(&r); err != nil {
			return fmt.Errorf("codex app-server: %v", err)
		}
		if r.Method != "" || string(r.ID) != strconv.Itoa(s.id) {
			continue // a notification
		}
		if r.Error != nil {
			return errors.New(strings.Join(strings.Fields(r.Error.Message), " "))
		}
		return nil
	}
}
