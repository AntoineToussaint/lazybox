package transport

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The person adds a directory of skills, sees what it offers and chooses:
// nothing is chosen by default, a choice the source does not offer is not
// kept, and a client that does not know skill sources never clears them.
func TestSkillSourcesAreAddedChosenAndKept(t *testing.T) {
	home := t.TempDir()
	skill := func(root, name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "SKILL.md"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	skill(filepath.Join(home, "dev", "team", "skills"), "cr", "---\ndescription: Publish a pull request\n---\n")
	skill(filepath.Join(home, "dev", "team", "skills"), "plan", "---\ndescription: Build a spec\n---\n")
	skill(filepath.Join(home, ".claude", "skills"), "plan", "the person's own")
	env := map[string]string{"HOME": home}
	b, err := runner.New(runner.Config{State: t.TempDir(), MCPEnvironment: func(key string) string { return env[key] }})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s := Service{Bench: b}
	ctx := context.Background()
	settings, err := s.GetRunnerSettings(ctx, &pb.InfoRequest{})
	if err != nil || settings.SkillSources == nil || len(settings.SkillSources.Sources) != 0 {
		t.Fatalf("settings %v (%v)", settings.GetSkillSources(), err)
	}
	// Added from the home directory, with nothing chosen.
	settings.SkillSources.Sources = []*pb.SkillSource{{Path: "~/dev/team"}}
	if settings, err = s.SaveRunnerSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	team := filepath.Join(home, "dev", "team")
	added := settings.SkillSources.Sources
	if len(added) != 1 || added[0].Path != team || len(added[0].Skills) != 0 || added[0].Problem != "" {
		t.Fatalf("added %v", added)
	}
	if mine := settings.SkillSources.Personal; len(mine) != 1 || mine[0].Name != "plan" || !mine[0].Own {
		t.Fatalf("personal %v", mine)
	}
	if offered := added[0].Available; len(offered) != 2 || offered[0].Name != "cr" || offered[0].Description != "Publish a pull request" || offered[0].Own || !offered[1].Own {
		t.Fatalf("offered %v", offered)
	}
	// Chosen; a name the source does not offer is dropped.
	added[0].Skills = []string{"cr", "cr", "missing"}
	if settings, err = s.SaveRunnerSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if got := settings.SkillSources.Sources[0].Skills; len(got) != 1 || got[0] != "cr" {
		t.Fatalf("chosen %v", got)
	}
	// An older client saves without the field.
	settings.SkillSources = nil
	if settings, err = s.SaveRunnerSettings(ctx, settings); err != nil || len(settings.SkillSources.Sources) != 1 || len(settings.SkillSources.Sources[0].Skills) != 1 {
		t.Fatalf("kept %v (%v)", settings.GetSkillSources(), err)
	}
	// A directory without skills, a file and a relative path are refused,
	// and what was saved stays.
	for _, bad := range []string{filepath.Join(home, "dev"), filepath.Join(team, "skills", "cr", "SKILL.md"), "dev/team"} {
		attempt, _ := s.GetRunnerSettings(ctx, &pb.InfoRequest{})
		attempt.SkillSources.Sources = append(attempt.SkillSources.Sources, &pb.SkillSource{Path: bad})
		if _, err = s.SaveRunnerSettings(ctx, attempt); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	// A source that is there but cannot be read for now keeps its choice
	// too: an unrelated save never clears it.
	if os.Geteuid() != 0 {
		if err = os.Chmod(filepath.Join(team, "skills"), 0); err != nil {
			t.Fatal(err)
		}
		settings, _ = s.GetRunnerSettings(ctx, &pb.InfoRequest{})
		locked := settings.SkillSources.Sources[0]
		settings.PlainTitles = !settings.PlainTitles
		settings, err = s.SaveRunnerSettings(ctx, settings)
		if chmodErr := os.Chmod(filepath.Join(team, "skills"), 0700); chmodErr != nil {
			t.Fatal(chmodErr)
		}
		if locked.Problem == "" || len(locked.Available) != 0 {
			t.Fatalf("an unreadable source %v", locked)
		}
		if err != nil || len(settings.SkillSources.Sources[0].Skills) != 1 || len(b.Preferences.Snapshot().SkillSources[0].Skills) != 1 {
			t.Fatalf("unreadable source %v (%v)", settings.GetSkillSources(), err)
		}
	}
	// A source that went missing keeps its choice and says why; saving
	// other settings still works.
	if err = os.Rename(team, team+".moved"); err != nil {
		t.Fatal(err)
	}
	settings, _ = s.GetRunnerSettings(ctx, &pb.InfoRequest{})
	if settings.SkillSources.Sources[0].Problem == "" {
		t.Fatal("a missing source reports no problem")
	}
	settings.PlainTitles = true
	if settings, err = s.SaveRunnerSettings(ctx, settings); err != nil || len(settings.SkillSources.Sources[0].Skills) != 1 {
		t.Fatalf("missing source %v (%v)", settings.GetSkillSources(), err)
	}
	// Removed.
	settings.SkillSources.Sources = nil
	if settings, err = s.SaveRunnerSettings(ctx, settings); err != nil || len(settings.SkillSources.Sources) != 0 || len(b.Preferences.Snapshot().SkillSources) != 0 {
		t.Fatalf("removed %v (%v)", settings.GetSkillSources(), err)
	}
}
