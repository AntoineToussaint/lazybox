package artifacts

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A tracked file whose stamp has not changed since it was read is not read
// again; a changed stamp, a change still settling, or a stamp that cannot be
// taken is.
func TestPollReadsOnlyFilesWhoseStampChanged(t *testing.T) {
	s, c := open(t, t.TempDir())
	doc, err := s.Track("alpha", "api/PLAN.md", "", "plan", "# Plan\nv1", person)
	if err != nil {
		t.Fatal(err)
	}
	file, mark := "# Plan\nv1", "stamp-1"
	var stampErr error
	reads := 0
	read := func(context.Context, string, string) (string, string, error) { reads++; return file, "", nil }
	stamp := func(context.Context, string, string) (string, error) { return mark, stampErr }
	ctx := context.Background()
	const debounce = 2 * time.Second
	latest := func() Artifact { d, _ := s.Get("alpha", doc.ID, 0); return d.Artifact }
	polled := func(step string, want int) {
		t.Helper()
		before := reads
		s.PollChanged(ctx, read, stamp, debounce)
		if got := reads - before; got != want {
			t.Fatalf("%s: read %d times, want %d", step, got, want)
		}
	}

	polled("first sight", 1)
	polled("unchanged", 0)
	polled("still unchanged", 0)

	// Changed: read, then read again while it settles, even with the same stamp.
	file, mark = "# Plan\nv2", "stamp-2"
	polled("changed", 1)
	polled("settling", 1)
	c.t = c.t.Add(3 * time.Second)
	polled("settled", 1)
	if latest().Latest() != 2 {
		t.Fatal("the change was not recorded")
	}
	polled("unchanged again", 0)

	// A stamp that cannot be taken: the file is read, which says why.
	stampErr = errors.New("cannot stat")
	polled("no stamp", 1)
	stampErr = nil

	// Poll (a full reread) reads whatever the stamp says.
	before := reads
	s.Poll(ctx, read, debounce)
	if reads == before {
		t.Fatal("a full reread skipped the file")
	}
}
