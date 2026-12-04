package transport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

type voiceTransport func(*http.Request) (*http.Response, error)

func (f voiceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCloudVoiceCredentialsAndPayloads(t *testing.T) {
	t.Setenv(wisprKey, "wispr-fixture")
	t.Setenv("LAZYBOX_OPENAI_TTS_API_KEY", "speech-fixture")
	calls := 0
	old := voiceHTTP
	t.Cleanup(func() { voiceHTTP = old })
	voiceHTTP = &http.Client{Transport: voiceTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		switch r.URL.Host {
		case "platform-api.wisprflow.ai":
			if r.Header.Get("Authorization") != "Bearer wispr-fixture" || body["duration_secs"] != float64(120) {
				t.Fatal("invalid token request")
			}
			_, _ = w.WriteString(`{"access_token":"short-lived"}`)
		case "api.openai.com":
			if r.Header.Get("Authorization") != "Bearer speech-fixture" || body["input"] != "Reply" || body["voice"] != "marin" || body["response_format"] != "mp3" {
				t.Fatal("invalid synthesis request")
			}
			_, _ = w.WriteString("fixture audio")
		default:
			t.Fatal("unexpected provider")
		}
		return w.Result(), nil
	})}
	service := &Service{}
	ctx := context.Background()
	token, err := service.OpenWisprStream(ctx, &pb.OpenWisprStreamRequest{})
	if err != nil || token.GetToken() != "short-lived" {
		t.Fatalf("stream token: %v", err)
	}
	req := &pb.SynthesizeReplyRequest{Text: "Reply", Voice: "marin", Rate: 1}
	audio, err := service.SynthesizeReply(ctx, req)
	if err != nil || string(audio.GetMp3()) != "fixture audio" {
		t.Fatalf("speech: %v", err)
	}
	req.Voice = "unknown"
	if _, err = service.SynthesizeReply(ctx, req); err == nil {
		t.Fatal("unknown voice accepted")
	}
	t.Setenv(wisprKey, "")
	if _, err = service.OpenWisprStream(ctx, &pb.OpenWisprStreamRequest{}); err == nil {
		t.Fatal("missing key accepted")
	}
	if calls != 2 {
		t.Fatalf("unexpected provider calls: %d", calls)
	}
}
