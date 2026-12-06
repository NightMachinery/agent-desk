package cli

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

// SecretStore keeps the values of the secrets agents ask for (secrets.go),
// one item per name, on this machine only. The desk itself keeps only
// their metadata: a value never becomes an event.
type SecretStore interface {
	Put(name, value string) error
	Get(name string) (string, error)
	Delete(name string) error
}

// errNoSecret: the store has no item of that name.
var errNoSecret = errors.New("no such secret in the Keychain")

// keychainService names the desk's items in the login Keychain.
const keychainService = "agent-desk-secret"

// keychain is the macOS login Keychain, through /usr/bin/security. A value
// never appears in a command line, where ps would show it: it is written
// by piping the command to `security -i`, base64-encoded so no quoting can
// break it, and read back from find-generic-password's output.
type keychain struct{}

func (keychain) run(stdin string, args ...string) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("secrets are kept in the macOS Keychain, and this machine is not a Mac")
	}
	cmd := exec.Command("/usr/bin/security", args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		var exit *exec.ExitError
		// 44: errSecItemNotFound.
		if errors.As(err, &exit) && exit.ExitCode() == 44 {
			return "", errNoSecret
		}
		return "", fmt.Errorf("security %s: %v: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

func (k keychain) Put(name, value string) error {
	if !secretName.MatchString(name) {
		return fmt.Errorf("bad secret name %q", name)
	}
	enc := base64.StdEncoding.EncodeToString([]byte(value))
	line := fmt.Sprintf("add-generic-password -U -s %s -a %s -l \"agent-desk secret %s\" -w \"b64:%s\"\n", keychainService, name, name, enc)
	// Neither security's output nor its error is passed on: either could
	// echo the command, value included. Reading it back is the check.
	_, err := k.run(line, "-i")
	if got, gerr := k.Get(name); err != nil || gerr != nil || got != value {
		return errors.New("the Keychain did not keep the secret (is the login Keychain locked?)")
	}
	return nil
}

func (k keychain) Get(name string) (string, error) {
	out, err := k.run("", "find-generic-password", "-s", keychainService, "-a", name, "-w")
	if err != nil {
		return "", err
	}
	s := strings.TrimRight(out, "\n")
	enc, ok := strings.CutPrefix(s, "b64:")
	if !ok {
		return "", errors.New("the Keychain item was not written by agent-desk")
	}
	b, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", errors.New("the Keychain item is unreadable")
	}
	return string(b), nil
}

func (k keychain) Delete(name string) error {
	_, err := k.run("", "delete-generic-password", "-s", keychainService, "-a", name)
	if errors.Is(err, errNoSecret) {
		return nil
	}
	return err
}

// memSecrets is an in-memory SecretStore, for tests.
type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func newMemSecrets() *memSecrets { return &memSecrets{m: map[string]string{}} }

func (s *memSecrets) Put(name, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[name] = value
	return nil
}

func (s *memSecrets) Get(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[name]
	if !ok {
		return "", errNoSecret
	}
	return v, nil
}

func (s *memSecrets) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, name)
	return nil
}

// secretStore is where this App keeps secret values: the Keychain unless a
// test set another.
func (a *App) secretStore() SecretStore {
	if a.Secrets != nil {
		return a.Secrets
	}
	return keychain{}
}
