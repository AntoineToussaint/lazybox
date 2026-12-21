package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// This is a separate, explicitly installed text capability. Camera frames
// and chat credentials are not part of its request.
func correctionProgram() string {
	path, err := exec.LookPath("lazybox-draft-correction")
	if err != nil || !filepath.IsAbs(path) {
		return ""
	}
	return path
}

type correctionOutput struct{ buf bytes.Buffer }

func (b *correctionOutput) Write(data []byte) (int, error) {
	if b.buf.Len()+len(data) > 8192 {
		return 0, io.ErrShortWrite
	}
	return b.buf.Write(data)
}

func (s *Service) CorrectDraft(ctx context.Context, req *pb.CorrectDraftRequest) (*pb.CorrectDraftResponse, error) {
	if len(req.Candidates) < 1 || len(req.Candidates) > 4 || len(req.Context) > 5 {
		return nil, status.Error(codes.InvalidArgument, "expected one to four candidates and at most five context lines")
	}
	for _, group := range [][]string{req.Candidates, req.Context} {
		for _, line := range group {
			if strings.TrimSpace(line) == "" || utf8.RuneCountInString(line) > 500 {
				return nil, status.Error(codes.InvalidArgument, "expected nonempty text up to 500 characters")
			}
		}
	}
	path := correctionProgram()
	if path == "" {
		return nil, status.Error(codes.FailedPrecondition, "draft correction is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	input, err := json.Marshal(map[string][]string{"candidates": req.Candidates, "context": append([]string{}, req.Context...)})
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid draft")
	}
	cmd := exec.CommandContext(ctx, path, "--correct-draft")
	cmd.Stdin = bytes.NewReader(input)
	var out correctionOutput
	cmd.Stdout = &out
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	var response struct {
		Suggestion *string `json:"suggestion"`
	}
	if err != nil || json.Unmarshal(out.buf.Bytes(), &response) != nil || response.Suggestion == nil ||
		utf8.RuneCountInString(*response.Suggestion) > 500 || strings.ContainsAny(*response.Suggestion, "\r\n") {
		return nil, status.Error(codes.Unavailable, "draft correction failed")
	}
	return &pb.CorrectDraftResponse{Suggestion: strings.TrimSpace(*response.Suggestion)}, nil
}
