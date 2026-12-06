package artifacts

import (
	"context"
	"time"
)

// ReadFile returns a tracked workspace file's text. problem explains why the
// file cannot be followed right now (removed, not text, too large) without it
// being a failure of the Runner; err is any other failure to read it.
type ReadFile func(ctx context.Context, workspace, path string) (text, problem string, err error)

// StampFile is a cheap mark of a tracked file that changes when its content
// may have (its size, modification time and identity), read through the same
// confinement as ReadFile without reading the file. An error means it cannot
// be told: the file is read, which says why.
type StampFile func(ctx context.Context, workspace, path string) (string, error)

// fullReread is how often every tracked file is read whatever its stamp says:
// a file rewritten in place with the same size and modification time.
const fullReread = time.Minute

// Watch polls every tracked file until ctx ends. A change becomes a version
// once the same new content has been seen for at least debounce, so an agent
// writing a file in several steps produces one version, not one per write.
//
// Between full rereads (fullReread) a file is read only when its stamp
// changed, or while a change of it is still settling (debounce): tracking
// many files reads none of them while nothing changes.
func (s *Store) Watch(ctx context.Context, read ReadFile, stamp StampFile, interval, debounce time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var full time.Time
	for {
		if stamp == nil || time.Since(full) >= fullReread {
			full = time.Now()
			s.poll(ctx, read, nil, debounce)
		} else {
			s.poll(ctx, read, stamp, debounce)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type tracked struct {
	workspace, id, path, digest string
}

// Poll reads every tracked file once.
func (s *Store) Poll(ctx context.Context, read ReadFile, debounce time.Duration) {
	s.poll(ctx, read, nil, debounce)
}

// PollChanged reads the tracked files whose stamp changed since they were
// last read, and those whose change is still settling.
func (s *Store) PollChanged(ctx context.Context, read ReadFile, stamp StampFile, debounce time.Duration) {
	s.poll(ctx, read, stamp, debounce)
}

func (s *Store) poll(ctx context.Context, read ReadFile, stamp StampFile, debounce time.Duration) {
	s.mu.Lock()
	var files []tracked
	for ws, items := range s.items {
		for _, a := range items {
			if a.TrackedPath != "" {
				files = append(files, tracked{ws, a.ID, a.TrackedPath, a.Versions[len(a.Versions)-1].Digest})
			}
		}
	}
	s.mu.Unlock()
	for _, f := range files {
		if ctx.Err() != nil {
			return
		}
		key, mark := f.workspace+"/"+f.id+"\x00"+f.path, ""
		if stamp != nil {
			var err error
			if mark, err = stamp(ctx, f.workspace, f.path); err != nil {
				mark = ""
			}
			s.mu.Lock()
			_, settling := s.pending[f.workspace+"/"+f.id]
			same := mark != "" && s.stamps[key] == mark && !settling
			s.mu.Unlock()
			if same {
				continue
			}
		}
		text, problem, err := read(ctx, f.workspace, f.path)
		if err != nil && problem == "" {
			if ctx.Err() != nil {
				return
			}
			problem = "the file cannot be read: " + err.Error()
		}
		if problem == "" {
			if verr := validContent(text); verr != nil {
				problem = "the file is empty or not text"
			}
		}
		s.observe(f, text, problem, debounce)
		if stamp != nil {
			s.mu.Lock()
			if s.stamps == nil {
				s.stamps = map[string]string{}
			}
			s.stamps[key] = mark
			s.mu.Unlock()
		}
	}
}

func (s *Store) observe(f tracked, text, problem string, debounce time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := f.workspace + "/" + f.id
	a := s.items[f.workspace][f.id]
	// Untracked, retargeted or deleted while the file was being read.
	if a == nil || a.TrackedPath != f.path {
		return
	}
	if problem != "" {
		delete(s.pending, key)
		s.setProblem(a, problem)
		return
	}
	digest := Digest(text)
	if digest == a.Versions[len(a.Versions)-1].Digest {
		delete(s.pending, key)
		s.setProblem(a, "")
		return
	}
	now := s.now()
	seen, ok := s.pending[key]
	if !ok || seen.digest != digest {
		s.pending[key] = sighting{digest: digest, since: now}
		return
	}
	if now.Sub(seen.since) < debounce {
		return
	}
	delete(s.pending, key)
	next := clone(a)
	next.TrackingProblem = ""
	if err := s.append(&next, text, Author{Kind: "file"}, Source{Kind: "file", Path: f.path}, ""); err != nil {
		s.setProblem(a, err.Error())
		return
	}
	*a = next
}

// setProblem records (or clears) why the file is not followed, persisting
// only a change.
func (s *Store) setProblem(a *Artifact, problem string) {
	if a.TrackingProblem == problem {
		return
	}
	next := clone(a)
	next.TrackingProblem = problem
	if err := s.save(&next); err != nil {
		return // not recorded; the next poll tries again
	}
	*a = next
}
