package missionv2

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

type CheckRun struct {
	Epoch                                                                         uint64
	ID, Criterion, Subject, Manifest, Recipe, Verifier, Workspace, Status, Detail string
	Exit                                                                          int
	Signalled                                                                     bool
}

func (s State) Subject(id, digest string) ([]Member, []Criterion, string, error) {
	if s.Approved == nil || s.Status != "approved" || s.Held {
		return nil, nil, "", ErrConflict
	}
	p, err := s.ActivePlan()
	if err != nil {
		return nil, nil, "", err
	}
	if c := s.Candidate; c != nil && c.ID == id && c.Digest == digest && c.Status == "ready" {
		return slices.Clone(c.Members), p.DoneWhen, c.Workspace, nil
	}
	for _, a := range s.Attempts {
		if a.ID != id || a.Status != "reported" || a.Plan != s.Approved.Digest || a.OutputDigest() != digest {
			continue
		}
		for _, t := range p.Tasks {
			if t.ID == a.Task {
				return slices.Clone(a.Outputs), t.DoneWhen, a.Workspace, nil
			}
		}
	}
	return nil, nil, "", errors.New("subject must identify the current reported attempt or ready candidate")
}
func (s State) Criterion(subject, manifest, id string) (Criterion, []Member, string, error) {
	members, criteria, workspace, err := s.Subject(subject, manifest)
	if err != nil {
		return Criterion{}, nil, "", err
	}
	for _, c := range criteria {
		if c.ID == id && c.Check != nil {
			return c, members, workspace, nil
		}
	}
	return Criterion{}, nil, "", fmt.Errorf("no approved check for criterion %q on this subject", id)
}

// Report-only work has no repository verifier. Its pinned recipe runs on
// copies of the attested reports in an isolated directory.
func (c Check) ReportRecipe() bool {
	return c.Member == "reports" && slices.Equal(c.Inputs, []string{"@recipe"})
}
func RecipeDigest(check Check) string { b, _ := json.Marshal(check); return Digest(string(b)) }
func (s State) Passed(subject, manifest string, c Criterion) bool {
	if len(s.VerifierChanges[c.ID]) != 0 {
		return false
	}
	for i := len(s.Checks) - 1; i >= 0; i-- {
		r := s.Checks[i]
		if r.Epoch == s.VerifierEpoch[c.ID] && r.Subject == subject && r.Manifest == manifest && r.Criterion == c.ID && r.Recipe == RecipeDigest(*c.Check) && r.Verifier == s.Verifiers[c.ID] {
			return r.Status == "passed" && r.Exit == 0 && !r.Signalled
		}
	}
	return false
}

// Inputs names tracked files in the approved verifier. Both the pathname and
// the Git object entry (mode, type and object ID) contribute to the digest.
func (c Check) InputsForRecipe() []string {
	inputs := slices.Clone(c.Inputs)
	switch path.Base(c.Argv[0]) {
	case "npm", "pnpm", "yarn":
		inputs = append(inputs, "package.json", "package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml", "pnpm-workspace.yaml", "yarn.lock", "vitest.config.*", "jest.config.*", "vite.config.*", ".npmrc")
	case "go":
		inputs = append(inputs, "go.mod", "go.sum", "go.work", "go.work.sum")
	case "make", "gmake":
		inputs = append(inputs, "Makefile", "makefile", "GNUmakefile", "**/*.mk")
	}
	for _, arg := range c.Argv[1:] {
		arg = strings.TrimPrefix(arg, "./")
		if dir, ok := strings.CutSuffix(arg, "/..."); ok && dir != "" {
			inputs = append(inputs, dir+"/**/*_test.go")
		}
		if strings.HasPrefix(arg, "test/") || strings.HasPrefix(arg, "tests/") || strings.HasPrefix(arg, ".github/") || arg == "test" || arg == "tests" {
			inputs = append(inputs, arg)
		}
	}
	return inputs
}
func MatchesInput(pattern, file string) bool {
	if pattern == file || strings.HasPrefix(file, pattern+"/") {
		return true
	}
	// ** consumes zero or more whole components.
	parts, names := strings.Split(pattern, "/"), strings.Split(file, "/")
	seen := map[[2]int]bool{}
	var match func(int, int) bool
	match = func(i, j int) bool {
		if i == len(parts) {
			return j == len(names)
		}
		key := [2]int{i, j}
		if seen[key] {
			return false
		}
		seen[key] = true
		if parts[i] == "**" {
			return match(i+1, j) || j < len(names) && match(i, j+1)
		}
		if j == len(names) {
			return false
		}
		ok, _ := path.Match(parts[i], names[j])
		return ok && match(i+1, j+1)
	}
	return match(0, 0)
}
