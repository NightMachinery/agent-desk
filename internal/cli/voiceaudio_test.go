package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
)

// voiceSend records "one two" (the transcript of voiceTestConfig), sends a
// reply made by body from the recording's id, and returns what paseo send was
// given. inspect and refuse are Paseo's answers: to inspect, and to a send
// with a recording ("" accepts it).
func voiceSend(t *testing.T, inspect, refuse string, body func(id string) string) (id string, sends [][]string, hd http.Handler, note string) {
	t.Helper()
	h, _, note := queueFixture(t)
	writeConfig(t, h, voiceTestConfig)
	s, hd := testServer(t, h)
	s.logger = io.Discard
	s.a.Exec = func(_ context.Context, _ []byte, name string, args ...string) (string, error) {
		if name != "paseo" || slices.Contains(args, "--help") {
			return "", nil
		}
		switch args[0] {
		case "inspect":
			return inspect, nil
		case "send":
			sends = append(sends, args)
			if refuse != "" && strings.Contains(strings.Join(args, " "), "--audio=") {
				return refuse, errors.New("exit status 1")
			}
			return `{"disposition":"steered"}`, nil
		}
		return "", nil
	}
	rec := testVoiceRequest(t, hd, "POST", "", `{"node":"example-proj/r1/coord"}`)
	if code, out, _ := do(t, hd, "POST", "/api/recordings/"+rec.ID+"/chunk?offset=0", "\x01\x02", dashboard); code != 200 {
		t.Fatalf("upload: %d %s", code, out)
	}
	testVoiceRequest(t, hd, "POST", "/"+rec.ID, `{"action":"finish"}`)
	testVoiceWait(t, hd, rec.ID, func(r recording) bool { return r.Status == voiceReady })
	req := fmt.Sprintf(`{"to":%q,%s,"voice_recordings":[%q],"send_key":"voice-audio-0001"}`, note, body(rec.ID), rec.ID)
	if code, out, _ := do(t, hd, "POST", "/api/reply", req, dashboard); code != 200 {
		t.Fatalf("reply: %d %s", code, out)
	}
	s.sendQueueStep()
	s.sendQueueStep()
	return rec.ID, sends, hd, note
}

const spokenReply = `"text":"Before.\n\n` + "```speech-to-text\\none two\\n```" + `\n\nAfter."`

func withAudio(args []string) (audio, words string) {
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--audio="); ok {
			audio = v
		}
		if v, ok := strings.CutPrefix(a, "--audio-text="); ok {
			words = v
		}
	}
	return
}

func TestVoiceGoesAsAudioToAModelThatHears(t *testing.T) {
	id, sends, hd, note := voiceSend(t, `{"HearsAudio": true}`, "", func(string) string { return spokenReply })
	if len(sends) != 1 {
		t.Fatalf("sends: %q", sends)
	}
	audio, words := withAudio(sends[0])
	text := sends[0][len(sends[0])-1]
	if !strings.HasSuffix(audio, id+".wav") || words != "one two" {
		t.Errorf("audio %q with the words %q", audio, words)
	}
	if info, err := os.Stat(audio); err != nil || info.Size() == 0 {
		t.Errorf("the recording: %v", err)
	}
	if strings.Contains(text, "one two") || !strings.Contains(text, "Before.\n\n(voice recording 1)\n\nAfter.") {
		t.Errorf("text: %q", text)
	}
	if _, out, _ := do(t, hd, "GET", "/api/item?id="+note, "", dashboard); !strings.Contains(out, "one two") {
		t.Error("the desk's own copy lost the transcript")
	}
	if _, out, _ := do(t, hd, "GET", "/api/item?id="+note, "", dashboard); !strings.Contains(out, `"voice_audio":1`) {
		t.Error("the thread does not say that it went as audio")
	}
}

func TestVoiceStaysText(t *testing.T) {
	refusal := `{"error":{"code":"AUDIO_UPLOAD_FAILED","message":"upload timed out"}}`
	for name, c := range map[string]struct {
		inspect, refuse, body, want string
		sends                       int
	}{
		"the model does not hear":  {`{"HearsAudio": false}`, "", spokenReply, "one two", 1},
		"the provider is silent":   {`{"HearsAudio": null}`, "", spokenReply, "one two", 1},
		"an older Paseo":           {`{"Id": "x"}`, "", spokenReply, "one two", 1},
		"the user asked for text":  {`{"HearsAudio": true}`, "", spokenReply + `,"voice_as_text":true`, "one two", 1},
		"the user edited it":       {`{"HearsAudio": true}`, "", strings.Replace(spokenReply, "one two", "one, two!", 1), "one, two!", 1},
		"Paseo refuses the upload": {`{"HearsAudio": true}`, refusal, spokenReply, "one two", 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, sends, _, _ := voiceSend(t, c.inspect, c.refuse, func(string) string { return c.body })
			if len(sends) != c.sends {
				t.Fatalf("sends: %q", sends)
			}
			last := sends[len(sends)-1]
			if audio, _ := withAudio(last); audio != "" || !strings.Contains(last[len(last)-1], c.want) {
				t.Errorf("sent %q", last)
			}
		})
	}
}

func TestAPIHears(t *testing.T) {
	h, _, _ := queueFixture(t)
	s, hd := testServer(t, h)
	asked := 0
	s.a.Exec = func(_ context.Context, _ []byte, name string, args ...string) (string, error) {
		if name == "paseo" && args[0] == "inspect" {
			asked++
			return `{"HearsAudio": true}`, nil
		}
		return "", nil
	}
	id := "00000000-0000-4000-8000-000000000001"
	for range 2 {
		if code, out, _ := do(t, hd, "GET", "/api/hears?paseo="+id, "", dashboard); code != 200 || !strings.Contains(out, `"hears":true`) {
			t.Fatalf("%d %s", code, out)
		}
	}
	if asked != 1 {
		t.Errorf("asked Paseo %d times", asked)
	}
	if code, _, _ := do(t, hd, "GET", "/api/hears?paseo=--help", "", dashboard); code != 400 {
		t.Errorf("a wrong id: %d", code)
	}
}
