package transport

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Real executable, pipes and transport. The test never uses the user's model.
func fakeRecognizer(t *testing.T, check, body string) {
	t.Helper()
	dir := t.TempDir()
	program := `#!/bin/sh
set -eu
if [ "$1" = "--visual-speech-check" ]; then
 ` + check + `
 exit 0
fi
[ "$1" = "--visual-speech" ]
IFS= read -r context
` + body
	if err := os.WriteFile(filepath.Join(dir, "lazybox-visual-speech"), []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

const goodCheck = "echo visual-speech-v1"

func silentJPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, width, height)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSilentProbe(t *testing.T) {
	for _, check := range []string{"echo ACP", "echo visual-speech-v1; exit 1", goodCheck} {
		fakeRecognizer(t, check, "exit 1")
		b := &silentBridge{}
		p := b.check()
		if b.check() != p {
			t.Fatal("duplicate check")
		}
		<-p.done
		if b.available() != (check == goodCheck) {
			t.Fatal(check)
		}
	}
}

func TestSilentLimits(t *testing.T) {
	s := &Service{}
	for _, words := range [][]string{{"a", "b"}, {strings.Repeat("é", 501)}} {
		if status.Code(s.StreamSilent(&pb.StreamSilentRequest{Context: words}, nil)) != codes.InvalidArgument {
			t.Fatal("accepted oversized context")
		}
	}
	session := &silentSession{ctx: context.Background(), id: "active", count: 200}
	s.silent.active.Store(session)
	if _, err := s.PushSilent(context.Background(), &pb.PushSilentRequest{Id: "active", Frames: [][]byte{silentJPEG(t, 2, 2)}}); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	session.finished.Store(true)
	if _, err := s.PushSilent(context.Background(), &pb.PushSilentRequest{Id: "active", Finish: true}); status.Code(err) != codes.FailedPrecondition {
		t.Fatal(err)
	}
}

func TestSilentOwnerOnly(t *testing.T) {
	f := newAuthorityFixture(t)
	_, _, token := f.open(t)
	ctx := bearer(timeout(t), token)
	stream, err := f.client.StreamSilent(ctx, &pb.StreamSilentRequest{})
	if err == nil {
		_, err = stream.Recv()
	}
	if status.Code(err) != codes.PermissionDenied {
		t.Fatal(err)
	}
	if _, err := f.client.PushSilent(ctx, &pb.PushSilentRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Fatal(err)
	}
}

func TestSilentStreaming(t *testing.T) {
	fakeRecognizer(t, goodCheck, `
[ "$context" = '{"context":["run tests"]}' ]
IFS= read -r batch
case "$batch" in '{"frames":["/9j/'*'"],"finish":false}') ;; *) exit 1 ;; esac
echo '{"text":"run desk"}'
IFS= read -r finish
[ "$finish" = '{"frames":[],"finish":true}' ]
echo '{"text":"run tests","alternatives":["run desk"],"ambiguous":true,"final":true}'
`)
	f := newAuthorityFixture(t)
	ctx := bearer(timeout(t), ownerToken)
	if _, err := f.client.RecognizeSilent(ctx, &pb.RecognizeSilentRequest{}); status.Code(err) != codes.Unimplemented {
		t.Fatal(err)
	}
	req := &pb.StreamSilentRequest{Context: []string{"run tests"}}
	stream, err := f.client.StreamSilent(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	begin, err := stream.Recv()
	if err != nil || begin.Id == "" || begin.Text != "" {
		t.Fatal(begin, err)
	}
	duplicate, err := f.client.StreamSilent(ctx, req)
	if err == nil {
		_, err = duplicate.Recv()
	}
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatal(err)
	}
	frame := silentJPEG(t, 640, 480)
	push := func(id string, frames [][]byte, finish bool) error {
		_, err := f.client.PushSilent(ctx, &pb.PushSilentRequest{Id: id, Frames: frames, Finish: finish})
		return err
	}
	if err := push("wrong", nil, true); status.Code(err) != codes.NotFound {
		t.Fatal(err)
	}
	for _, bad := range [][][]byte{nil, {{0}}, {make([]byte, 128<<10+1)}, {silentJPEG(t, 641, 480)}, {silentJPEG(t, 640, 481)}, make([][]byte, 11)} {
		if err := push(begin.Id, bad, false); status.Code(err) != codes.InvalidArgument {
			t.Fatal(err)
		}
	}
	if err := push(begin.Id, [][]byte{frame}, false); err != nil {
		t.Fatal(err)
	}
	partial, err := stream.Recv()
	if err != nil || partial.Text != "run desk" || partial.Final || partial.Id != begin.Id {
		t.Fatal(partial, err)
	}
	if err := push(begin.Id, nil, true); err != nil {
		t.Fatal(err)
	}
	final, err := stream.Recv()
	if err != nil || !final.Final || final.Text != "run tests" || !final.Ambiguous || len(final.Alternatives) != 1 {
		t.Fatal(final, err)
	}
	if _, err := stream.Recv(); err != io.EOF {
		t.Fatal(err)
	}
	if err := push(begin.Id, nil, true); status.Code(err) != codes.NotFound {
		t.Fatal(err)
	}
}

func TestSilentErrors(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`echo '{"publicError":"  Keep your face visible  "}'`, "Keep your face visible"},
		{`echo '{"publicError":"` + strings.Repeat("x", 257) + `"}'`, ""},
		{`echo '{"error":"private clip"}'`, ""},
		{`echo '{"text":"premature","final":true}'`, ""},
		{`echo private >&2; exit 1`, ""},
		{`echo '` + strings.Repeat("x", 65537) + `'`, ""},
	} {
		fakeRecognizer(t, goodCheck, tc.body)
		f := newAuthorityFixture(t)
		stream, err := f.client.StreamSilent(bearer(timeout(t), ownerToken), &pb.StreamSilentRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = stream.Recv(); err != nil {
			t.Fatal(err)
		}
		_, err = stream.Recv()
		want := tc.want
		if want == "" {
			want = status.Convert(errSilent).Message()
		}
		if status.Code(err) != codes.Unavailable || status.Convert(err).Message() != want {
			t.Fatal(err)
		}
	}
}

func TestSilentCancel(t *testing.T) {
	fakeRecognizer(t, goodCheck, `while read -r line; do :; done`)
	var s *Service
	f := newAuthorityFixture(t, func(service *Service) { s = service })
	ctx, cancel := context.WithCancel(bearer(timeout(t), ownerToken))
	defer cancel()
	stream, err := f.client.StreamSilent(ctx, &pb.StreamSilentRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = stream.Recv(); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err = stream.Recv(); status.Code(err) != codes.Canceled {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for s.silent.active.Load() != nil {
		if time.Now().After(deadline) {
			t.Fatal("stream did not release recognition after cancellation")
		}
		time.Sleep(time.Millisecond)
	}
}

// Optional end-to-end test using a local directory of ordered 25 fps JPEGs.
func TestSilentSample(t *testing.T) {
	dir := os.Getenv("LAZYBOX_TEST_SILENT_FRAMES")
	if dir == "" {
		t.Skip("requires a local frame sequence")
	}
	expected := os.Getenv("LAZYBOX_TEST_SILENT_EXCERPT")
	frames, err := filepath.Glob(filepath.Join(dir, "*.jpg"))
	if err != nil || len(frames) == 0 || expected == "" {
		t.Fatal("provide JPEGs and LAZYBOX_TEST_SILENT_EXCERPT")
	}
	f := newAuthorityFixture(t)
	ctx, cancel := context.WithTimeout(bearer(context.Background(), ownerToken), 25*time.Second)
	defer cancel()
	stream, err := f.client.StreamSilent(ctx, &pb.StreamSilentRequest{})
	if err != nil {
		t.Fatal(err)
	}
	begin, err := stream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	for i, path := range frames {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.client.PushSilent(ctx, &pb.PushSilentRequest{Id: begin.Id, Frames: [][]byte{data}, Finish: i == len(frames)-1}); err != nil {
			t.Fatal(err)
		}
	}
	for {
		result, err := stream.Recv()
		if err != nil {
			t.Fatal(err)
		}
		if result.Final {
			if !strings.Contains(strings.ToLower(result.Text), strings.ToLower(expected)) {
				t.Fatal("expected excerpt missing from draft")
			}
			return
		}
	}
}
