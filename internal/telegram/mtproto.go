package telegram

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gotd/td/session"
	gotd "github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/styling"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

// MTProtoMaxMB is the largest file a bot may upload over MTProto, which is
// what Telegram's apps use; its Bot API server stops at DefaultMaxMB.
const MTProtoMaxMB = 2000

// uploadThreads is how many parts of a big file go up at once.
const uploadThreads = 8

// MTProto reports whether files and messages go over MTProto: api_id and
// api_hash are set.
func (c Config) MTProto() bool { return c.APIID != 0 && strings.TrimSpace(c.APIHash) != "" }

// sessionFile is where the bot's MTProto session is kept in dir: one per
// bot, named by the bot's id (the token's part before the colon), so a new
// token never reuses another bot's login.
func (c Config) sessionFile(dir string) string {
	id, _, _ := strings.Cut(c.BotToken, ":")
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		id = "bot"
	}
	return filepath.Join(dir, "telegram-"+id+".session")
}

// Peer maps a Bot API chat id to its MTProto peer: a user's id is
// positive, a basic group's is its negative id, and a channel's or
// supergroup's is -100 followed by its id. Users and channels need an
// access hash, which a bot may give as 0 and have Telegram resolve
// (resolvePeer), as Telethon does.
func Peer(chatID string) (tg.InputPeerClass, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(chatID), 10, 64)
	switch {
	case err != nil || id == 0:
		return nil, fmt.Errorf("chat_id %q is not a numeric chat id", chatID)
	case id > 0:
		return &tg.InputPeerUser{UserID: id}, nil
	case id <= -1_000_000_000_000:
		return &tg.InputPeerChannel{ChannelID: -id - 1_000_000_000_000}, nil
	default:
		return &tg.InputPeerChat{ChatID: -id}, nil
	}
}

// resolvePeer asks Telegram for the access hash of a user or channel peer,
// which a bot may look up with a hash of 0.
func resolvePeer(ctx context.Context, api *tg.Client, p tg.InputPeerClass) (tg.InputPeerClass, error) {
	switch p := p.(type) {
	case *tg.InputPeerUser:
		users, err := api.UsersGetUsers(ctx, []tg.InputUserClass{&tg.InputUser{UserID: p.UserID}})
		if err != nil {
			return nil, fmt.Errorf("looking up chat_id: %w", err)
		}
		for _, u := range users {
			if u, ok := u.(*tg.User); ok && u.ID == p.UserID {
				return &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}, nil
			}
		}
		return nil, errors.New("chat_id: Telegram does not know this user to the bot (send the bot a message first)")
	case *tg.InputPeerChannel:
		res, err := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{&tg.InputChannel{ChannelID: p.ChannelID}})
		if err != nil {
			return nil, fmt.Errorf("looking up chat_id: %w", err)
		}
		for _, ch := range res.GetChats() {
			if ch, ok := ch.(*tg.Channel); ok && ch.ID == p.ChannelID {
				return &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, nil
			}
		}
		return nil, errors.New("chat_id: the bot is not in this channel")
	}
	return p, nil
}

// fileSession keeps the session in a file, mode 600, replaced whole on
// each write so a crash never leaves half of one.
type fileSession struct{ path string }

func (f fileSession) LoadSession(context.Context) ([]byte, error) {
	b, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, session.ErrNotFound
	}
	return b, err
}

func (f fileSession) StoreSession(_ context.Context, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".telegram-session-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.path)
}

// lockSession holds an exclusive lock on the session for one send, so
// concurrent sends (an automatic retry, the dashboard's button, the CLI)
// take turns rather than write the file at once. A lock is released when
// its process dies.
func lockSession(ctx context.Context, path string) (unlock func(), err error) {
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, fmt.Errorf("waiting for another Telegram send: %w", ctx.Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// mtproto logs the bot in (once per session file) and runs f with its API
// and the configured chat.
func (c *Client) mtproto(ctx context.Context, f func(ctx context.Context, api *tg.Client, to tg.InputPeerClass) error) error {
	if c.SessionDir == "" {
		return errors.New("telegram: no directory for the MTProto session")
	}
	peer, err := Peer(c.ChatID)
	if err != nil {
		return err
	}
	path := c.sessionFile(c.SessionDir)
	unlock, err := lockSession(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	client := gotd.NewClient(c.APIID, strings.TrimSpace(c.APIHash), gotd.Options{
		SessionStorage: fileSession{path},
		NoUpdates:      true,
	})
	err = client.Run(ctx, func(ctx context.Context) error {
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !st.Authorized {
			if _, err := client.Auth().Bot(ctx, c.BotToken); err != nil {
				return fmt.Errorf("bot login: %w", err)
			}
		}
		api := client.API()
		to, err := resolvePeer(ctx, api, peer)
		if err != nil {
			return err
		}
		return f(ctx, api, to)
	})
	return c.redact(err)
}

func (c *Client) mtprotoMessage(ctx context.Context, text string) error {
	return c.mtproto(ctx, func(ctx context.Context, api *tg.Client, to tg.InputPeerClass) error {
		_, err := message.NewSender(api).To(to).NoWebpage().Text(ctx, text)
		return err
	})
}

func (c *Client) mtprotoDocument(ctx context.Context, path, name, caption string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	// A minute to connect and log in, then at least 1 MB/s.
	ctx, cancel := context.WithTimeout(ctx, time.Minute+time.Duration(st.Size()>>20)*time.Second+5*time.Minute)
	defer cancel()
	return c.mtproto(ctx, func(ctx context.Context, api *tg.Client, to tg.InputPeerClass) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		up := uploader.NewUploader(api).WithThreads(uploadThreads)
		file, err := up.Upload(ctx, uploader.NewUpload(name, f, st.Size()))
		if err != nil {
			return fmt.Errorf("upload: %w", err)
		}
		var opts []message.StyledTextOption
		if caption != "" {
			opts = append(opts, styling.Plain(caption))
		}
		doc := message.UploadedDocument(file, opts...).Filename(name).ForceFile(true)
		_, err = message.NewSender(api).To(to).Media(ctx, doc)
		return err
	})
}
