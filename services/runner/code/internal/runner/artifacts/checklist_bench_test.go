package artifacts

import (
	"strconv"
	"testing"
)

// Compare the background result lookup before and after sharing the index
// with the Agents panel. Keep setup and disk writes out of both timings.
func BenchmarkChecklistLookup(b *testing.B) {
	s, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		id := strconv.Itoa(i)
		s.workspace("ws")[id] = &Artifact{ID: id, Workspace: "ws", Title: "Definition of done", Kind: "todo-list", OriginSessionID: id, UpdatedAt: int64(i), Versions: []Version{{Number: 1}}}
	}
	b.Run("list", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			items, err := s.List("ws")
			if err != nil {
				b.Fatal(err)
			}
			var id string
			for _, a := range items {
				if a.Retired == nil && a.Title == "Definition of done" && a.Kind == "todo-list" && a.OriginSessionID == "50" {
					id = a.ID
					break
				}
			}
			if id != "50" {
				b.Fatal(id)
			}
		}
	})
	b.Run("indexed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if id := s.ChecklistFor("ws", "50", "").ID; id != "50" {
				b.Fatal(id)
			}
		}
	})
}
