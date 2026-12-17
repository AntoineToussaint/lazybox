package runner

import (
	"log"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
)

// shareSubscription links p's private provider directory to the store every
// subscription shares (accounts.Share): before an agent starts on p, it sees
// the memory, skills, sub-agents, commands and instructions any of the
// person's subscriptions wrote, and the person's own configuration
// (accounts.Personal): their instructions, skills, sub-agents, commands and
// settings without account keys, and the skills chosen from skill sources
// (SKILLS.md). A failure is logged and the agent starts
// anyway: what it misses is shared at its next start.
func (b *Bench) shareSubscription(p accounts.Profile) {
	if b.Config.SubscriptionState == "" {
		return
	}
	// The person's own configuration is located the way their tools locate
	// it (Config.MCPEnvironment); a Runner told no environment, as tests
	// are, reads none of it.
	report, err := accounts.ShareWith(accounts.SharedStore(b.Config.SubscriptionState), p, accounts.PersonalDirs(b.Config.MCPEnvironment), b.skillSources())
	if err != nil {
		log.Printf("subscription %s: sharing memory and skills: %v", p.ID, err)
	}
	if report.Adopted+report.Merged+report.BackedUp+report.Personal+report.Sources > 0 {
		log.Printf("subscription %s: %s", p.ID, report)
	}
}

// memoryDirectory is the shared auto-memory directory of a Claude session on
// p in cwd. Only a subscription Lazybox keeps shares it: the person's own
// sign-in keeps the memory of their own ~/.claude.
func (b *Bench) memoryDirectory(p accounts.Profile, cwd string) string {
	if b.Config.SubscriptionState == "" || p.Provider != "claude" || p.Isolation != "environment" || p.Home == "" {
		return ""
	}
	return accounts.MemoryDirectory(accounts.SharedStore(b.Config.SubscriptionState), cwd)
}
