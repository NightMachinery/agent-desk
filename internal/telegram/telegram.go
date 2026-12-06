// Package telegram sends files and messages to the user's Telegram chat
// as a bot, configured by telegram.toml beside config.toml:
//
//	bot_token = "123456:ABC..."   # from @BotFather
//	chat_id   = "123456789"       # your chat with the bot: your numeric user id
//	auto_send = [".apk"]          # deliverable files sent as soon as they are filed
//	api_id    = 1234567           # optional, from my.telegram.org: with api_hash,
//	api_hash  = "0123abcd..."     # send over MTProto, files up to 2000 MB
//
// Without api_id and api_hash it uses the HTTP Bot API (api.telegram.org),
// which takes files up to 50 MB. With them, everything goes over MTProto
// (gotd/td) with the same bot token, logged in once per session file
// (SessionDir). The file holds the bot's token, so it must be private
// (mode 600).
package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// DefaultAPI is Telegram's Bot API server.
const DefaultAPI = "https://api.telegram.org"

// DefaultMaxMB is the largest upload Telegram's own Bot API server takes. A
// local Bot API server (api_url) takes up to 2000 MB.
const DefaultMaxMB = 50

// captionMax is the most a file's caption may hold, in characters.
const captionMax = 1024

// Config is telegram.toml.
type Config struct {
	BotToken string `toml:"bot_token"`
	ChatID   string `toml:"chat_id"`
	// AutoSend: file extensions (".apk") whose files a deliverable filed on
	// this machine sends at once.
	AutoSend []string `toml:"auto_send"`
	// APIURL is the Bot API server (default DefaultAPI); MaxUploadMB the
	// largest file it takes (default DefaultMaxMB).
	APIURL      string `toml:"api_url"`
	MaxUploadMB int    `toml:"max_upload_mb"`
	// APIID and APIHash are an application's MTProto credentials (from
	// my.telegram.org). With both, sends go over MTProto (MTProto).
	APIID   int    `toml:"api_id"`
	APIHash string `toml:"api_hash"`
}

// Path is telegram.toml in the directory of config.toml at configPath.
func Path(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "telegram.toml")
}

// Load reads the file at path. A missing file is not an error: ok is false.
func Load(path string) (c Config, ok bool, err error) {
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if st.Mode().Perm()&0o077 != 0 {
		return c, false, fmt.Errorf("%s holds a bot token, so others must not read it: chmod 600 %s", path, path)
	}
	if _, err := toml.DecodeFile(path, &c); err != nil {
		return c, false, fmt.Errorf("%s: %w", path, err)
	}
	switch {
	case strings.TrimSpace(c.BotToken) == "":
		return c, false, fmt.Errorf("%s: bot_token is empty", path)
	case strings.TrimSpace(c.ChatID) == "":
		return c, false, fmt.Errorf("%s: chat_id is empty", path)
	case c.MaxUploadMB < 0:
		return c, false, fmt.Errorf("%s: max_upload_mb is negative", path)
	case (c.APIID != 0) != (strings.TrimSpace(c.APIHash) != ""):
		return c, false, fmt.Errorf("%s: give api_id and api_hash together (or neither)", path)
	case c.APIID < 0:
		return c, false, fmt.Errorf("%s: api_id is negative", path)
	}
	for i, x := range c.AutoSend {
		x = strings.ToLower(strings.TrimSpace(x))
		if x != "" && !strings.HasPrefix(x, ".") {
			x = "." + x
		}
		c.AutoSend[i] = x
	}
	return c, true, nil
}

// Auto reports whether a file called name is sent as soon as it is filed.
func (c Config) Auto(name string) bool {
	name = strings.ToLower(name)
	for _, x := range c.AutoSend {
		if len(x) > 1 && strings.HasSuffix(name, x) {
			return true
		}
	}
	return false
}

// MaxBytes is the largest file sent: max_upload_mb when set, else 2000 MB
// over MTProto and 50 MB over the Bot API.
func (c Config) MaxBytes() int64 {
	mb := c.MaxUploadMB
	switch {
	case mb == 0 && c.MTProto():
		mb = MTProtoMaxMB
	case mb == 0:
		mb = DefaultMaxMB
	case c.MTProto() && mb > MTProtoMaxMB:
		mb = MTProtoMaxMB
	}
	return int64(mb) << 20
}

// Client sends to the configured chat.
type Client struct {
	Config
	HTTP *http.Client
	// SessionDir is where the MTProto session file is kept (the desk's
	// directory); only MTProto sends need it.
	SessionDir string
}

// New is a client for c.
func New(c Config) *Client {
	return &Client{Config: c, HTTP: &http.Client{Timeout: 10 * time.Minute}}
}

// SendMessage sends text.
func (c *Client) SendMessage(ctx context.Context, text string) error {
	if c.MTProto() {
		return c.mtprotoMessage(ctx, text)
	}
	body, err := json.Marshal(map[string]any{"chat_id": c.ChatID, "text": text, "link_preview_options": map[string]bool{"is_disabled": true}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.method("sendMessage"), strings.NewReader(string(body)))
	if err != nil {
		return c.redact(err)
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

// SendDocument sends the file at path as a document called name, with
// caption under it (cut to Telegram's limit).
func (c *Client) SendDocument(ctx context.Context, path, name, caption string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if r := []rune(caption); len(r) > captionMax {
		caption = string(r[:captionMax-1]) + "…"
	}
	if c.MTProto() {
		f.Close()
		return c.mtprotoDocument(ctx, path, name, caption)
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		err := mw.WriteField("chat_id", c.ChatID)
		if err == nil && caption != "" {
			err = mw.WriteField("caption", caption)
		}
		if err == nil {
			var part io.Writer
			if part, err = mw.CreateFormFile("document", name); err == nil {
				_, err = io.Copy(part, f)
			}
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.method("sendDocument"), pr)
	if err != nil {
		pr.Close()
		return c.redact(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	err = c.do(req)
	pr.Close()
	return err
}

func (c *Client) method(name string) string {
	base := strings.TrimRight(c.APIURL, "/")
	if base == "" {
		base = DefaultAPI
	}
	return base + "/bot" + c.BotToken + "/" + name
}

// do sends req and reads the Bot API's answer.
func (c *Client) do(req *http.Request) error {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return c.redact(err)
	}
	defer resp.Body.Close()
	var out struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("telegram: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(c.scrub(string(raw))))
	}
	if !out.OK {
		return fmt.Errorf("telegram: %s", c.scrub(out.Description))
	}
	return nil
}

// redact keeps the token out of an error, whose text names the request's
// address.
func (c *Client) redact(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(c.scrub(err.Error()))
}

func (c *Client) scrub(s string) string {
	if c.BotToken != "" {
		s = strings.ReplaceAll(s, c.BotToken, "<bot_token>")
	}
	if h := strings.TrimSpace(c.APIHash); h != "" {
		s = strings.ReplaceAll(s, h, "<api_hash>")
	}
	return s
}
