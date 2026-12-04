package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

var voiceHTTP = &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}

func postVoice(ctx context.Context, url, key string, payload any, limit int64) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, err := voiceHTTP.Do(req)
	if err != nil {
		return nil, errors.New("voice provider could not be reached")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("voice provider rejected the request: " + http.StatusText(res.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, errors.New("invalid voice provider response")
	}
	return data, nil
}

func (s *Service) OpenWisprStream(ctx context.Context, _ *pb.OpenWisprStreamRequest) (*pb.OpenWisprStreamResponse, error) {
	key := strings.TrimSpace(os.Getenv(wisprKey))
	if key == "" {
		return nil, grpcError(codes.FailedPrecondition, errors.New("configure a Wispr Flow API key on this Runner"))
	}
	clientID := instance
	if s.Bench != nil && s.Bench.History != nil {
		id, err := s.Bench.History.Identity(ctx)
		if err != nil {
			return nil, rpcError(err)
		}
		clientID = id
	}
	data, err := postVoice(ctx, "https://platform-api.wisprflow.ai/api/v1/dash/generate_access_token", key, map[string]any{"client_id": clientID, "duration_secs": 120}, 32<<10)
	if err != nil {
		return nil, rpcError(err)
	}
	var response struct {
		Token string `json:"access_token"`
	}
	if json.Unmarshal(data, &response) != nil || response.Token == "" {
		return nil, grpcError(codes.Unavailable, errors.New("Wispr Flow returned no stream token"))
	}
	return &pb.OpenWisprStreamResponse{Token: response.Token}, nil
}

func (s *Service) SynthesizeReply(ctx context.Context, r *pb.SynthesizeReplyRequest) (*pb.SynthesizeReplyResponse, error) {
	switch r.Voice {
	case "coral", "marin", "cedar":
	default:
		return nil, grpcError(codes.InvalidArgument, errors.New("unknown OpenAI speech voice"))
	}
	if strings.TrimSpace(r.Text) == "" || utf8.RuneCountInString(r.Text) > 1200 || !(r.Rate >= 0.5 && r.Rate <= 2) {
		return nil, grpcError(codes.InvalidArgument, errors.New("invalid reply text or speed"))
	}
	key := strings.TrimSpace(os.Getenv("LAZYBOX_OPENAI_TTS_API_KEY"))
	if key == "" {
		return nil, grpcError(codes.FailedPrecondition, errors.New("set LAZYBOX_OPENAI_TTS_API_KEY on this Runner for OpenAI voices"))
	}
	data, err := postVoice(ctx, "https://api.openai.com/v1/audio/speech", key, map[string]any{"model": "gpt-4o-mini-tts", "input": r.Text, "voice": r.Voice, "speed": r.Rate, "response_format": "mp3"}, 3<<20)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.SynthesizeReplyResponse{Mp3: data}, nil
}
