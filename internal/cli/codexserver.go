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
