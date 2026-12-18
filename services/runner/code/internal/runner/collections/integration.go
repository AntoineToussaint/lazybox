package collections

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
)

// MergeReviewed merges an immutable worker commit only when it descends from
// the approved base. The caller supplies a member of a fresh candidate.
func (m *Manager) MergeReviewed(ctx context.Context, member Member, base, head string) error {
	if _, err := m.git(ctx, member.Path, "merge-base", "--is-ancestor", base, head); err != nil {
		return fmt.Errorf("member %s no longer descends from its approved base: %w", member.Name, err)
	}
	_, err := m.git(ctx, member.Path, "-c", "user.name=Lazybox", "-c", "user.email=mission@localhost", "-c", "commit.gpgSign=false", "-c", "core.hooksPath=/dev/null", "merge", "--no-edit", "--no-stat", head)
	return err
}

// RetainCandidate keeps accepted objects reachable after candidate worktrees
// are archived. Each candidate gets its own refs, including duplicate repo members.
func (m *Manager) RetainCandidate(ctx context.Context, id string, heads map[string]string) error {
	ws, err := m.Get(id)
	if err != nil {
		return err
	}
	if len(ws.Members) != len(heads) {
		return fmt.Errorf("candidate membership changed")
	}
	for _, member := range ws.Members {
		head := heads[member.Name]
		if head == "" {
			return fmt.Errorf("missing tested revision for %s", member.Name)
		}
		if _, err = m.git(ctx, member.Path, "update-ref", "refs/lazybox/missions/"+id+"/"+member.Name, head); err != nil {
			return err
		}
	}
	return nil
}

// RetainMissionOutput verifies descent from the assigned immutable input and
// keeps each member separately. Replaying an existing ref may only retain the same SHA.
func (m *Manager) RetainMissionOutput(ctx context.Context, workspace, mission, attempt string, input, output map[string]string) error {
	if !component.MatchString(mission) || !component.MatchString(attempt) {
		return fmt.Errorf("invalid mission retention identity")
	}
	if err := m.VerifyMissionOutput(ctx, workspace, input, output); err != nil {
		return err
	}
	ws, err := m.Get(workspace)
	if err != nil {
		return err
	}
	for _, member := range ws.Members {
		head := output[member.Name]
		ref := "refs/lazybox/missions/" + mission + "/" + attempt + "/" + member.Name
		if _, err := m.git(ctx, member.Path, "update-ref", ref, head, ""); err != nil {
			if old, lookup := m.git(ctx, member.Path, "rev-parse", "--verify", ref); lookup != nil || old != head {
				return fmt.Errorf("retain %s: %w", member.Name, err)
			}
		}
	}
	return nil
}

// CitedLine verifies that the named line exists in the specified immutable blob.
func (m *Manager) CitedLine(ctx context.Context, workspace, key, sha, file string, line int) error {
	if line <= 0 || !fs.ValidPath(file) || file == "." {
		return fmt.Errorf("invalid citation path or line")
	}
	ws, err := m.Get(workspace)
	if err != nil {
		return err
	}
	for _, member := range ws.Members {
		if member.Name != key || member.BaseCommit != sha {
			continue
		}
		var count lineCount
		if err := m.gitOutput(ctx, member.Path, &count, "cat-file", "blob", sha+":"+file); err != nil {
			return err
		}
		lines := count.lines
		if count.partial {
			lines++
		}
		if line > lines {
			return fmt.Errorf("line %d exceeds %d", line, lines)
		}
		return nil
	}
	return fmt.Errorf("citation must name a member and commit in the review snapshot")
}

type lineCount struct {
	lines   int
	partial bool
}

func (c *lineCount) Write(p []byte) (int, error) {
	if len(p) > 0 {
		c.lines += bytes.Count(p, []byte{'\n'})
		c.partial = p[len(p)-1] != '\n'
	}
	return len(p), nil
}

func (m *Manager) VerifyMissionOutput(ctx context.Context, workspace string, input, output map[string]string) error {
	ws, err := m.Get(workspace)
	if err != nil {
		return err
	}
	if len(ws.Members) != len(input) || len(input) != len(output) {
		return fmt.Errorf("output membership changed")
	}
	for _, member := range ws.Members {
		base, head := input[member.Name], output[member.Name]
		if base == "" || head == "" {
			return fmt.Errorf("missing member %s", member.Name)
		}
		if _, err := m.git(ctx, member.Path, "merge-base", "--is-ancestor", base, head); err != nil {
			return fmt.Errorf("member %s does not descend from its input: %w", member.Name, err)
		}
	}
	return nil
}

// ReadReviewObject reads one object at the reserved commit; a Git symlink is
// returned as blob text, never followed into the host filesystem.
func (m *Manager) ReadReviewObject(ctx context.Context, workspace, key, sha, file string, list bool) (string, error) {
	ws, err := m.Get(workspace)
	if err != nil {
		return "", err
	}
	for _, mbr := range ws.Members {
		if mbr.Name != key || mbr.BaseCommit != sha {
			continue
		}
		return m.readGitObject(ctx, mbr.Path, sha, file, list)
	}
	return "", fmt.Errorf("missing member of review snapshot")
}

type boundedObject struct{ buffer bytes.Buffer }

func (b *boundedObject) String() string { return b.buffer.String() }

func (b *boundedObject) Write(p []byte) (int, error) {
	if b.buffer.Len()+len(p) > 256<<10 {
		return 0, fmt.Errorf("review object exceeds 256 KiB; select a smaller path")
	}
	return b.buffer.Write(p)
}

// ReadAuditObject reads a Runner-resolved commit without checking it out or
// exposing the repository path, Git credentials or a writable branch.
func (m *Manager) ReadAuditObject(ctx context.Context, repository, sha, file string, list bool) (string, error) {
	m.mu.Lock()
	repo, ok := m.repos[repository]
	m.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("audit source unavailable")
	}
	return m.readGitObject(ctx, repo.Path, sha, file, list)
}

func (m *Manager) readGitObject(ctx context.Context, path, sha, file string, list bool) (string, error) {
	object := sha
	if file != "" {
		if !fs.ValidPath(file) || file == "." {
			return "", fmt.Errorf("invalid member path")
		}
		object += ":" + file
	}
	var out boundedObject
	args := []string{"cat-file", "blob", object}
	if list {
		args = []string{"ls-tree", "--name-only", object}
	}
	err := m.gitOutput(ctx, path, &out, append([]string{"--no-replace-objects"}, args...)...)
	if err != nil {
		return "", err
	}
	return out.String(), nil
}
