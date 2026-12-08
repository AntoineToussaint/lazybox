package runner

import "testing"

// A lesson review runs at the reviewed work's permission, except read-only:
// a review that cannot write cannot publish its report.
func TestLessonPermissionCarriesOverTheWorksWritablePermission(t *testing.T) {
	for source, want := range map[string]string{"": "", "inherit": "inherit", "ask": "ask", "yolo": "yolo", "read-only": ""} {
		if got := lessonPermission(source); got != want {
			t.Errorf("lessonPermission(%q) = %q, want %q", source, got, want)
		}
	}
}
