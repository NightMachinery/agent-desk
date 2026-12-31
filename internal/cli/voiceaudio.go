package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// A model that hears gets a voice message as the recording itself. Its
// transcript goes along for the reader in Paseo and for a model that cannot
// hear: Paseo decides which of the two a model gets when the turn starts.

// voiceAudioMax is the largest recording Paseo takes.
const voiceAudioMax = 25 << 20

// voiceClip is a recording to send, with what was said in it.
type voiceClip struct{ path, text string }

// voiceClips takes out of a delivery's text the transcripts of the
// recordings it holds, each replaced by a mark that says where it was, and
// lists those recordings. A transcript the user edited stays text, since the
// recording no longer says the same; so does one whose audio is not on this
// machine, and every one when the user asked for text.
func (a *App) voiceClips(j job) (string, []voiceClip) {
	text := j.text
	if asText, _ := desk.Meta(j.msg)["voice_as_text"].(bool); asText {
		return text, nil
	}
	type place struct {
		at, end int
		clip    voiceClip
	}
	var places []place
	for _, id := range j.recordings {
		if !voiceID.MatchString(id) {
			continue
		}
		rec, err := loadRecording(a.st, id)
		if err != nil || rec.Status != voiceReady || strings.TrimSpace(rec.Text) == "" {
			continue
		}
		path := voiceFile(a.Home, id)
		if info, err := os.Stat(path); err != nil || info.Size() == 0 || info.Size() > voiceAudioMax {
			continue
		}
		block := voiceBlock(rec.Text)
		for from := 0; ; {
			i := strings.Index(text[from:], block)
			if i < 0 {
				break
			}
			at, end := from+i, from+i+len(block)
			from = end
			taken := false
			for _, p := range places {
				taken = taken || at < p.end && p.at < end
			}
			if !taken {
				places = append(places, place{at, end, voiceClip{path, strings.TrimSpace(rec.Text)}})
				break
			}
		}
	}
	// In the order they were spoken into the message, which is how Paseo
	// numbers them.
	slices.SortFunc(places, func(x, y place) int { return x.at - y.at })
	var out strings.Builder
	var clips []voiceClip
	last := 0
	for i, p := range places {
		fmt.Fprintf(&out, "%s(voice recording %d)", text[last:p.at], i+1)
		last = p.end
		clips = append(clips, p.clip)
	}
	out.WriteString(text[last:])
	return out.String(), clips
}

// hearsAudio asks Paseo whether an agent's model hears. Anything but a plain
// yes (an older Paseo, a provider that does not say, no answer) is a no.
func (a *App) hearsAudio(ctx context.Context, agent string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := a.runExt(ctx, nil, "paseo", "inspect", agent, "--json")
	if err != nil {
		return false
	}
	var v struct{ HearsAudio *bool }
	if i := strings.Index(out, "{"); i < 0 || json.Unmarshal([]byte(out[i:]), &v) != nil {
		return false
	}
	return v.HearsAudio != nil && *v.HearsAudio
}

// audioRefused reports a refusal of the recordings, after which Paseo has
// sent nothing: the message can go again as text.
func audioRefused(out string) bool {
	var v struct{ Error struct{ Code string } }
	i := strings.Index(out, "{")
	return i >= 0 && json.Unmarshal([]byte(out[i:]), &v) == nil && strings.HasPrefix(v.Error.Code, "AUDIO_")
}

var agentIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// hearsCache spares Paseo a question for every recording: the message box
// asks again whenever it opens.
type hearsCache struct {
	mu sync.Mutex
	m  map[string]hearsAnswer
}

type hearsAnswer struct {
	at    time.Time
	hears bool
}

// apiHears is GET api/hears?paseo=ID: whether that agent gets a voice
// message as the recording.
func (s *server) apiHears(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("paseo")
	if !agentIDPattern.MatchString(id) {
		jsonError(w, 400, "paseo is an agent's id")
		return
	}
	app, _, _ := s.userApp()
	s.hears.mu.Lock()
	old, ok := s.hears.m[id]
	s.hears.mu.Unlock()
	if !ok || time.Since(old.at) > time.Minute {
		old = hearsAnswer{time.Now(), app.hearsAudio(r.Context(), id)}
		s.hears.mu.Lock()
		if s.hears.m == nil {
			s.hears.m = map[string]hearsAnswer{}
		}
		s.hears.m[id] = old
		s.hears.mu.Unlock()
	}
	writeJSON(w, map[string]any{"hears": old.hears})
}

// voiceAsText marks a message whose recordings go as their text.
func voiceAsText(msg store.Event) store.Event {
	m := desk.Meta(msg)
	m["voice_as_text"] = true
	msg.Meta = meta(m)
	return msg
}
