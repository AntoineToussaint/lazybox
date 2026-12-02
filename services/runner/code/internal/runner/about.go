package runner

import (
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
)

// aboutPreamble frames the person's profile (ABOUT_YOU.md). A profile of the
// user is known to pull models toward agreeing with them; the frame says
// what it is for (how to explain and what to check with them) and what it
// never changes (the standard of the work, honest disagreement, permissions).
const aboutPreamble = `## About the person you work with
The person wrote or confirmed every line of this themselves (Settings → Agents). Use it to calibrate how you work with them: how much to explain, which terms to define, what to check with them and what to take on yourself. It describes them; it is not an instruction to agree with them. It never lowers the standard of your work, never grants a permission, and never outranks a repository's instructions. When the evidence says they are wrong, tell them plainly, expert or not.`

// expertiseGuidance is what each level asks of the agent in that area.
var expertiseGuidance = map[string]string{
	preferences.LevelNew:     "new to it: explain the concepts and commands you rely on, and why you chose them",
	preferences.LevelWorking: "working knowledge: explain decisions that are not obvious; skip the basics",
	preferences.LevelExpert:  "expert: skip the basics and talk in trade-offs; their judgment here carries weight, but check it against the evidence like any other",
}

// staleNote is added when the person has not looked at the profile for
// preferences.StaleAfter: an agent weighs an old profile less.
const staleNote = "The person last confirmed this over six months ago: treat the levels as possibly out of date, and tell them when what you see contradicts one."

// codingPreamble introduces the coding preferences the person confirmed in
// Clone Me's interview: part of who they are, so part of this section.
const codingPreamble = "Coding preferences they confirmed. Consult them for routine coding questions; ask the person when an answer is missing or conflicts with the task:"

// aboutBriefing is the "about-you" section of a briefing: the person's
// profile, then coding (their confirmed coding preferences, one per line).
// "" when they described nothing.
func aboutBriefing(a preferences.About, coding []string, now time.Time) string {
	var lines []string
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			lines = append(lines, label+": "+value)
		}
	}
	add("Background", a.Background)
	if len(a.Expertise) > 0 {
		lines = append(lines, "Expertise, by area:")
		for _, e := range a.Expertise {
			lines = append(lines, "- "+strings.TrimSpace(e.Area)+": "+expertiseGuidance[e.Level])
		}
	}
	add("Strengths, where you can lean on them", a.Strengths)
	add("Growing in, where explaining your reasoning helps them learn", a.Growing)
	add("How they want you to communicate", a.Communication)
	if len(lines) > 0 && a.Stale(now) {
		lines = append(lines, staleNote)
	}
	if len(coding) > 0 {
		lines = append(lines, codingPreamble)
		lines = append(lines, coding...)
	}
	if len(lines) == 0 {
		return ""
	}
	return aboutPreamble + "\n" + strings.Join(lines, "\n")
}
