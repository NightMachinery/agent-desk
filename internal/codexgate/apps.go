package codexgate

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
)

// An access token also opens the apps its owner connected in ChatGPT (Gmail,
// a calendar), whatever the gate lets through. So an account with such an app
// is never sent, and one that gets one is taken away from the gate.

const (
	appsURL     = "https://chatgpt.com/backend-api/ps/mcp"
	appsTimeout = 30 * time.Second
	appsMax     = 16 << 20
	// builtIn starts the link id of an app that is OpenAI's own and that
	// every account has; one the user connected has a link of its own.
	builtIn = "implicit_link::"
)

// Apps asks ChatGPT which apps an account has connected. It lists their
// tools and calls none. The zero value asks the real server.
type Apps struct {
	URL  string
	HTTP *http.Client
}

// Connected names the apps acc's owner connected.
func (a Apps) Connected(ctx context.Context, acc codexacct.Access) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, appsTimeout)
	defer cancel()
	session := ""
	ask := func(method string, params any) (json.RawMessage, error) {
		return a.ask(ctx, acc, &session, method, params)
	}
	if _, err := ask("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "agent-desk", "version": "1"}}); err != nil {
		return nil, err
	}
	out, tools, cursor := []string{}, 0, ""
	for range 20 {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		b, err := ask("tools/list", params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools []struct {
				Name string `json:"name"`
				Meta struct {
					Link string `json:"link_id"`
					App  string `json:"connector_name"`
				} `json:"_meta"`
			} `json:"tools"`
			Next string `json:"nextCursor"`
		}
		if json.Unmarshal(b, &page) != nil {
			return nil, errors.New("ChatGPT's list of apps is unreadable")
		}
		tools += len(page.Tools)
		for _, t := range page.Tools {
			if strings.HasPrefix(t.Meta.Link, builtIn) {
				continue
			}
			name := t.Meta.App
			if name == "" {
				name = t.Name
			}
			out = append(out, clean(name, 60))
		}
		if cursor = page.Next; cursor == "" {
			if tools == 0 {
				// Every account has the built-in ones, so this list says nothing.
				return nil, errors.New("ChatGPT's list of apps is empty")
			}
			slices.Sort(out)
			return slices.Compact(out), nil
		}
	}
	return nil, errors.New("ChatGPT's list of apps does not end")
}

func (a Apps) ask(ctx context.Context, acc codexacct.Access, session *string, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	url := a.URL
	if url == "" {
		url = appsURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+acc.Token)
	req.Header.Set("ChatGPT-Account-ID", acc.AccountID)
	req.Header.Set("User-Agent", "agent-desk")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if *session != "" {
		req.Header.Set("Mcp-Session-Id", *session)
	}
	hc := http.Client{}
	if a.HTTP != nil {
		hc = *a.HTTP
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := hc.Do(req)
	if err != nil {
		return nil, errors.New("ChatGPT could not be reached")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ChatGPT answered with status %d", resp.StatusCode)
	}
	if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
		*session = s
	}
	// The answer is JSON, or an event stream that holds it.
	var got struct {
		Result json.RawMessage `json:"result"`
	}
	in := io.LimitReader(resp.Body, appsMax)
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		lines := bufio.NewScanner(in)
		lines.Buffer(nil, appsMax)
		for lines.Scan() {
			if data, ok := bytes.CutPrefix(lines.Bytes(), []byte("data:")); ok && json.Unmarshal(data, &got) == nil && got.Result != nil {
				return got.Result, nil
			}
		}
	} else if json.NewDecoder(in).Decode(&got) == nil && got.Result != nil {
		return got.Result, nil
	}
	return nil, errors.New("ChatGPT gave no readable answer about its apps")
}
