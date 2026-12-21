package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSilentStage(t *testing.T) {
	if os.Getenv("LB_SILENT_HELPER") != "1" {
		return
	}
	in, _ := io.ReadAll(os.Stdin)
	switch os.Args[len(os.Args)-1] {
	case "recognize":
		if string(in) != "clip" {
			os.Exit(2)
		}
		fmt.Print(`{"text":"run desk","elapsed_ms":7}`)
	case "rank":
		if string(in) != `{"text":"run desk","elapsed_ms":7}` {
			os.Exit(2)
		}
		fmt.Print(`{"text":"run tests","alternatives":["run desk"],"ambiguous":true}`)
	case "empty":
		fmt.Print(`{"text":" "}`)
	case "hint":
		fmt.Fprint(os.Stderr, "private clip")
		fmt.Print(`{"publicError":"  Keep your face visible throughout  "}`)
		os.Exit(1)
	case "diagnostic":
		fmt.Print(`{"error":"private clip"}`)
		os.Exit(1)
	case "long":
		json.NewEncoder(os.Stdout).Encode(map[string]string{"publicError": strings.Repeat("x", 257)})
		os.Exit(1)
	case "overflow":
		os.Stdout.Write(make([]byte, 65537))
	default:
		fmt.Fprint(os.Stderr, "private clip")
		os.Exit(1)
	}
	os.Exit(0)
}

func TestSilentDictation(t *testing.T) {
	t.Setenv("LB_SILENT_HELPER", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	configure := func(names ...string) {
		var a [][]string
		for _, n := range names {
			a = append(a, []string{exe, "-test.run=^TestSilentStage$", "--", n})
		}
		data, _ := json.Marshal(a)
		t.Setenv("LAZYBOX_SILENT_COMMANDS", string(data))
	}
	s := &Service{}
	ctx := context.Background()
	clip := &pb.RecognizeSilentRequest{Video: []byte("clip"), MimeType: "video/webm; codecs=vp8"}
	for _, bad := range []string{"", "[]", `[["relative"]]`, `[[]]`} {
		t.Setenv("LAZYBOX_SILENT_COMMANDS", bad)
		if _, err := s.RecognizeSilent(ctx, clip); status.Code(err) != codes.FailedPrecondition {
			t.Fatal(err)
		}
	}
	configure("empty")
	if _, err := s.RecognizeSilent(ctx, clip); status.Code(err) != codes.Unavailable {
		t.Fatal(err)
	}
	configure("recognize")
	s.silentBusy.Lock()
	_, busyErr := s.RecognizeSilent(ctx, clip)
	s.silentBusy.Unlock()
	if status.Code(busyErr) != codes.ResourceExhausted {
		t.Fatal(busyErr)
	}
	single, err := s.RecognizeSilent(ctx, clip)
	if err != nil || single.Text != "run desk" {
		t.Fatal(single, err)
	}
	configure("recognize", "rank")
	for _, bad := range []*pb.RecognizeSilentRequest{{MimeType: "video/webm"}, {Video: clip.Video, MimeType: "audio/mp4"}, {Video: make([]byte, 3<<20+1), MimeType: "video/mp4"}} {
		if _, err := s.RecognizeSilent(ctx, bad); status.Code(err) != codes.InvalidArgument {
			t.Fatal(err)
		}
	}
	got, err := s.RecognizeSilent(ctx, clip)
	if err != nil || got.Text != "run tests" || !got.Ambiguous || len(got.Alternatives) != 1 {
		t.Fatal(got, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.RecognizeSilent(canceled, clip); status.Code(err) != codes.Canceled {
		t.Fatal(err)
	}
	configure("recognize", "diagnostic")
	if _, err := s.RecognizeSilent(ctx, clip); status.Convert(err).Message() != "silent dictation stage 2 failed" {
		t.Fatal(err)
	}
	configure("recognize", "hint")
	if _, err := s.RecognizeSilent(ctx, clip); status.Convert(err).Message() != "Keep your face visible throughout" {
		t.Fatal(err)
	}
	configure("hint")
	if _, err := s.RecognizeSilent(ctx, clip); status.Convert(err).Message() != "Keep your face visible throughout" {
		t.Fatal(err)
	}
	configure("recognize")
	if _, err := s.RecognizeSilent(ctx, &pb.RecognizeSilentRequest{Video: clip.Video, MimeType: "video/x-matroska;codecs=avc1"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"overflow", "fail", "long", "diagnostic"} {
		configure(bad)
		if _, err := s.RecognizeSilent(ctx, clip); status.Convert(err).Message() != "silent dictation stage 1 failed" {
			t.Fatal(err)
		}
	}
}

// Opt-in smoke test for a configured offline model. Use only public test
// footage and an expected excerpt so no transcript is written to the log.
func TestSilentSample(t *testing.T) {
	path := os.Getenv("LAZYBOX_TEST_SILENT_CLIP")
	if path == "" {
		t.Skip("requires a local silent clip and recognizer")
	}
	expected := os.Getenv("LAZYBOX_TEST_SILENT_EXCERPT")
	if expected == "" {
		t.Fatal("set LAZYBOX_TEST_SILENT_EXCERPT")
	}
	video, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mt := "video/mp4"
	if strings.HasSuffix(path, ".webm") {
		mt = "video/webm"
	}
	out, err := (&Service{}).RecognizeSilent(context.Background(), &pb.RecognizeSilentRequest{Video: video, MimeType: mt})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(out.Text), strings.ToLower(expected)) {
		t.Fatal("expected excerpt missing from recognized draft")
	}
}
