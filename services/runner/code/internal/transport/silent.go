package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Only the Runner operator chooses the programs. Video goes to the first
// program alone. An optional second stage gets the transcript as JSON.
func silentCommands() ([][]string, bool) {
	var stages [][]string
	if json.Unmarshal([]byte(os.Getenv("LAZYBOX_SILENT_COMMANDS")), &stages) != nil || len(stages) < 1 || len(stages) > 2 {
		return nil, false
	}
	for _, argv := range stages {
		if len(argv) == 0 || !filepath.IsAbs(argv[0]) {
			return nil, false
		}
		if _, err := exec.LookPath(argv[0]); err != nil {
			return nil, false
		}
	}
	return stages, true
}

type silentOutput struct{ buf bytes.Buffer }

func (b *silentOutput) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > 64<<10 {
		return 0, errors.New("silent draft too large")
	}
	return b.buf.Write(p)
}

func (s *Service) RecognizeSilent(ctx context.Context, r *pb.RecognizeSilentRequest) (*pb.RecognizeSilentResponse, error) {
	stages, ok := silentCommands()
	if !ok {
		return nil, status.Error(codes.FailedPrecondition, "silent dictation is not configured")
	}
	mt, _, err := mime.ParseMediaType(r.MimeType)
	if err != nil || (mt != "video/mp4" && mt != "video/webm" && mt != "video/x-matroska") || len(r.Video) == 0 || len(r.Video) > 3<<20 {
		return nil, status.Error(codes.InvalidArgument, "expected a WebM, Matroska or MP4 clip up to 3 MiB")
	}
	if !s.silentBusy.TryLock() {
		return nil, status.Error(codes.ResourceExhausted, "silent dictation is busy")
	}
	defer s.silentBusy.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 110*time.Second)
	defer cancel()
	input := r.Video
	var result *pb.RecognizeSilentResponse
	for i, argv := range stages {
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.WaitDelay = time.Second
		cmd.Stdin = bytes.NewReader(input)
		var out silentOutput
		cmd.Stdout = &out
		err := cmd.Run()
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		if err != nil {
			// Only an explicit public error on stdout may reach the client.
			// Library diagnostics on stderr can include private paths or data.
			var failure struct {
				PublicError string `json:"publicError"`
			}
			var exit *exec.ExitError
			if errors.As(err, &exit) && json.Unmarshal(out.buf.Bytes(), &failure) == nil {
				hint := strings.TrimSpace(failure.PublicError)
				if hint != "" && len(hint) <= 256 && !strings.ContainsAny(hint, "\r\n") {
					return nil, status.Error(codes.Unavailable, hint)
				}
			}
			return nil, status.Errorf(codes.Unavailable, "silent dictation stage %d failed", i+1)
		}
		result = &pb.RecognizeSilentResponse{}
		if json.Unmarshal(out.buf.Bytes(), result) != nil || strings.TrimSpace(result.Text) == "" {
			return nil, status.Error(codes.Unavailable, "no readable speech detected")
		}
		input = out.buf.Bytes()
	}
	return result, nil
}
