package transport

import (
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func TestStructuredMemorySettings(t *testing.T) {
	b, err := runner.New(runner.Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s := Service{Bench: b}
	settings, err := s.GetRunnerSettings(t.Context(), &pb.InfoRequest{})
	if err != nil || settings.GetStructuredMemory() != "" {
		t.Fatalf("default %v %v", settings, err)
	}
	for _, mode := range []string{"shadow", "", "recall", "sessions", "auto", "off"} {
		settings.StructuredMemory = mode
		settings, err = s.SaveRunnerSettings(t.Context(), settings)
		expected := mode
		if mode == "" {
			expected = "shadow"
		} // client predating the experiment
		if err != nil || settings.GetStructuredMemory() != expected {
			t.Fatalf("saving %q got %q, %v", mode, settings.GetStructuredMemory(), err)
		}
	}
	settings.StructuredMemory = "typo"
	if _, err := s.SaveRunnerSettings(t.Context(), settings); err == nil {
		t.Fatal("invalid mode accepted")
	}
}
