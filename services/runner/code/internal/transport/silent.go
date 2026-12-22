package transport

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/processguard"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Browsers can consume server streams but cannot send a streaming request.
// A random, short-lived id binds uploads to the single live response stream.
type silentBridge struct {
	active atomic.Pointer[silentSession]
	mu     sync.Mutex
	probe  *silentProbe
}

type silentProbe struct {
	started time.Time
	done    chan struct{}
	file    os.FileInfo
	binary  string // published by closing done
}

// Info polls every three seconds. Probe asynchronously, once per successful
// installation: the check loads the model to confirm it's usable. A missing
// bundle can be installed alongside an existing binary, so retry failures.
func (b *silentBridge) check() *silentProbe {
	b.mu.Lock()
	defer b.mu.Unlock()
	binary, err := exec.LookPath("lazybox-visual-speech")
	var file os.FileInfo
	if err == nil && filepath.IsAbs(binary) {
		file, _ = os.Stat(binary)
	}
	if p := b.probe; p != nil {
		select {
		case <-p.done:
			same := file != nil && p.file != nil && os.SameFile(file, p.file) && file.ModTime().Equal(p.file.ModTime())
			if p.binary != "" && p.binary == binary && same {
				return p
			}
			if p.binary == "" && time.Since(p.started) < time.Minute && (file == nil && p.file == nil || same) {
				return p
			}
		default:
			return p
		}
	}
	p := &silentProbe{started: time.Now(), file: file, done: make(chan struct{})}
	b.probe = p
	if file == nil {
		close(p.done)
		return p
	}
	go func() {
		defer close(p.done)
		cmd := exec.Command(binary, "--visual-speech-check")
		var marker silentMarker
		cmd.Stdout = &marker
		guard, err := processguard.Start(cmd)
		if err != nil {
			return
		}
		timer := time.AfterFunc(10*time.Second, func() { guard.Stop() })
		defer timer.Stop()
		outcome, err := guard.Wait()
		if err == nil && outcome.Started && outcome.ExitCode == 0 && !outcome.Cancelled && strings.TrimSpace(string(marker)) == "visual-speech-v1" {
			p.binary = binary
		}
	}()
	return p
}

// An incompatible binary might write arbitrary output instead of a marker.
type silentMarker []byte

func (m *silentMarker) Write(data []byte) (int, error) {
	if len(*m)+len(data) > 64 {
		return 0, io.ErrShortWrite
	}
	*m = append(*m, data...)
	return len(data), nil
}

func (b *silentBridge) available() bool {
	p := b.check()
	select {
	case <-p.done:
		return p.binary != ""
	default:
		return false
	}
}

type silentSession struct {
	id       string
	ctx      context.Context
	cancel   context.CancelFunc
	input    io.WriteCloser
	mu       sync.Mutex
	count    int
	finished atomic.Bool
}

var errSilent = status.Error(codes.Unavailable, "The recognizer could not transcribe this recording")

func (s *Service) StreamSilent(r *pb.StreamSilentRequest, stream grpc.ServerStreamingServer[pb.SilentUpdate]) (result error) {
	if len(r.Context) > 1 || (len(r.Context) == 1 && utf8.RuneCountInString(r.Context[0]) > 500) {
		return status.Error(codes.InvalidArgument, "expected up to 500 characters of draft context")
	}
	ctx, cancel := context.WithTimeout(stream.Context(), 45*time.Second)
	defer cancel()
	probe := s.silent.check()
	select {
	case <-ctx.Done():
		return status.FromContextError(ctx.Err()).Err()
	case <-probe.done:
	}
	if probe.binary == "" {
		return status.Error(codes.FailedPrecondition, "Visual speech recognition is unavailable")
	}

	cmd := exec.Command(probe.binary, "--visual-speech")
	reader, in, err := os.Pipe()
	if err != nil {
		return errSilent
	}
	defer in.Close()
	defer reader.Close()
	out, writer, err := os.Pipe()
	if err != nil {
		return errSilent
	}
	defer out.Close()
	defer writer.Close()
	session := &silentSession{id: rand.Text(), ctx: ctx, cancel: cancel, input: in}
	if !s.silent.active.CompareAndSwap(nil, session) {
		return status.Error(codes.ResourceExhausted, "silent dictation is busy")
	}
	cmd.Stdin = reader
	cmd.Stdout = writer
	guard, err := processguard.Start(cmd)
	reader.Close()
	writer.Close()
	if err != nil {
		s.silent.active.Store(nil)
		return errSilent
	}
	// Cancellation must unblock a pipe write even if the model stopped reading.
	stop := func() { guard.Stop(); out.Close(); in.Close() }
	stopOnCancel := context.AfterFunc(ctx, stop)
	defer func() {
		stopOnCancel()
		stop()
		_, err := guard.Wait()
		// Recheck the installation on a protocol failure. A public error
		// (such as a missing face) still confirms a working installation.
		if result == errSilent {
			s.silent.mu.Lock()
			if s.silent.probe == probe {
				s.silent.probe = nil
			}
			s.silent.mu.Unlock()
		}
		// Do not admit another recording without confirmation of process cleanup.
		if !errors.Is(err, processguard.ErrCleanupUnconfirmed) {
			s.silent.active.Store(nil)
		}
	}()
	if err := json.NewEncoder(in).Encode(map[string][]string{"context": append([]string{}, r.Context...)}); err != nil {
		return errSilent
	}
	if err := stream.Send(&pb.SilentUpdate{Id: session.id}); err != nil {
		return err
	}
	scanner := bufio.NewScanner(out)
	for scanner.Scan() {
		var msg struct {
			Text         string
			Alternatives []string
			Ambiguous    bool
			Final        bool
			PublicError  string
		}
		if json.Unmarshal(scanner.Bytes(), &msg) != nil {
			return errSilent
		}
		if msg.PublicError != "" {
			hint := strings.TrimSpace(msg.PublicError)
			if hint == "" || len(hint) > 256 || strings.ContainsAny(hint, "\r\n") {
				return errSilent
			}
			return status.Error(codes.Unavailable, hint)
		}
		if strings.TrimSpace(msg.Text) == "" || (msg.Final && !session.finished.Load()) {
			return errSilent
		}
		update := &pb.SilentUpdate{Id: session.id, Text: msg.Text, Alternatives: msg.Alternatives, Ambiguous: msg.Ambiguous, Final: msg.Final}
		if err := stream.Send(update); err != nil {
			return err
		}
		if msg.Final {
			return nil
		}
	}
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	return errSilent
}

func (s *Service) PushSilent(ctx context.Context, r *pb.PushSilentRequest) (*pb.PushSilentResponse, error) {
	session := s.silent.active.Load()
	if session == nil || session.id != r.Id || session.ctx.Err() != nil {
		return nil, status.Error(codes.NotFound, "silent recording ended")
	}
	if !session.mu.TryLock() {
		return nil, status.Error(codes.FailedPrecondition, "wait for the previous frame batch")
	}
	defer session.mu.Unlock()
	if session.finished.Load() {
		return nil, status.Error(codes.FailedPrecondition, "recording already finished")
	}
	n := len(r.Frames)
	if n > 10 || session.count+n > 200 || (n == 0 && !r.Finish) {
		return nil, status.Error(codes.InvalidArgument, "expected at most ten frames per batch and 200 per recording")
	}
	for _, frame := range r.Frames {
		if len(frame) > 128<<10 {
			return nil, status.Error(codes.InvalidArgument, "JPEG frame exceeds 128 KiB")
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(frame))
		if err != nil || cfg.Width > 640 || cfg.Height > 480 || cfg.Width == 0 || cfg.Height == 0 {
			return nil, status.Error(codes.InvalidArgument, "expected JPEG frames up to 640 by 480")
		}
	}
	if ctx.Err() != nil {
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	// A canceled write might have delivered a partial line. Discard the
	// recording instead of accepting a retry with duplicate or reordered frames.
	stop := context.AfterFunc(ctx, session.cancel)
	defer stop()
	session.count += n
	session.finished.Store(r.Finish)
	batch := struct {
		Frames [][]byte `json:"frames"`
		Finish bool     `json:"finish"`
	}{append([][]byte{}, r.Frames...), r.Finish}
	if err := json.NewEncoder(session.input).Encode(batch); err != nil {
		session.cancel()
		return nil, errSilent
	}
	if r.Finish {
		session.input.Close()
	}
	return &pb.PushSilentResponse{}, nil
}

// RecognizeSilent remains on the wire for older clients. Never pass a
// recorded clip to a program that expects the frame streaming protocol.
func (s *Service) RecognizeSilent(context.Context, *pb.RecognizeSilentRequest) (*pb.RecognizeSilentResponse, error) {
	return nil, status.Error(codes.Unimplemented, "Update Lazybox to use streaming silent dictation")
}
