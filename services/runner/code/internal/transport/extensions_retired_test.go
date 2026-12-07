package transport

import (
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
)

// The app learns what the Runner retired, to say so once in Settings.
func TestExtensionsCarryWhatWasRetired(t *testing.T) {
	out := wireExtensions(power.ExtensionsSnapshot{Retired: []power.RetiredExtension{
		{ID: "mailbox", Name: "Mailbox", RetiredAt: 10},
		{ID: "reminders", Name: "Reminders", Edited: true, KeptAt: "/x/.retired/reminders-2026-12-07", RetiredAt: 10},
	}})
	if len(out.Retired) != 2 || out.Retired[0].Id != "mailbox" || out.Retired[0].Edited || !out.Retired[1].Edited || out.Retired[1].KeptAt != "/x/.retired/reminders-2026-12-07" || out.Retired[1].RetiredAtUnixMillis != 10 {
		t.Fatalf("retired %+v", out.Retired)
	}
}
