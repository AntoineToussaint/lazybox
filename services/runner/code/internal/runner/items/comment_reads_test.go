package items

import (
	"path/filepath"
	"testing"
)

func TestCommentReadSurvivesRestartAndExpiresOnEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := GitHubRef("team/api", 1)
	if err = s.MarkComment(ref, "inline/1", "v1", true); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.CommentRead(ref, "inline/1", "v1") || s.CommentRead(ref, "inline/1", "v2") || s.CommentRead(ref, "conversation/1", "v1") {
		t.Fatal("revision or section not isolated")
	}
	if err = s.MarkComment(ref, "inline/1", "v1", false); err != nil || s.CommentRead(ref, "inline/1", "v1") {
		t.Fatal(err)
	}
}
