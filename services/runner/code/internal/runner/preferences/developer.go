package preferences

import "errors"

// Experiments are Runner-wide. A feature gate never replaces authorization.
const (
	LiveUI        = "live-ui"
	Factory       = "factory"
	Memory        = "memory"
	ArtifactStyle = "artifact-style"
	Feedback      = "workspace-feedback"
)

type Experiment struct {
	ID, Title, Description, Graduation string
	Default                            bool
}

func Experiments() []Experiment {
	return []Experiment{
		{Factory, "Factory", "Start new Factory projects. Existing projects remain accessible when paused.", "Graduate after supervised delivery and recovery are reliable across providers.", true},
		{Memory, "Structured memory", "Use the memory mode selected for this Runner. Turning this off resets the index.", "Graduate after recall accuracy and isolation are verified across providers.", true},
		{ArtifactStyle, "Artifact design preferences", "Suggest a consistent style to agents. Explicit requests and repository guidance take priority.", "Graduate when generated documents consistently respect repository themes.", false},
		{LiveUI, "Let agents request a live UI test", "Only the selected desktop conversation can ask for a screenshot or open Settings, shortcuts, the inbox or the command palette. Review every request separately.", "Keep opt-in until supervised desktop testing is validated.", false},
		{Feedback, "Workspace feedback", "After each future archive, collect local event counts in one workspace. No prompt text, commands or model calls.", "Graduate after validating signal quality and privacy on real archives.", false},
	}
}

type Developer struct {
	FeedbackChannel string          `json:"feedbackChannel,omitempty"`
	Mode            string          `json:"mode,omitempty"`
	DefaultEnabled  bool            `json:"-"`
	Choices         map[string]bool `json:"choices,omitempty"`
	Style           string          `json:"artifactStyle,omitempty"`
	Workspace       string          `json:"feedbackWorkspace,omitempty"`
}

func (d Developer) Active() bool {
	return d.Mode == "on" || (d.Mode == "" || d.Mode == "default") && d.DefaultEnabled
}
func (d Developer) Selected(e Experiment) bool {
	if choice, ok := d.Choices[e.ID]; ok {
		return choice
	}
	return e.Default
}
func (d Developer) Enabled(id string) bool {
	if d.Active() {
		for _, e := range Experiments() {
			if e.ID == id {
				return d.Selected(e)
			}
		}
	}
	return false
}
func (d Developer) validate() error {
	switch d.Mode {
	case "", "default", "on", "off":
	default:
		return errors.New("invalid Developer Mode")
	}
	if len(d.Style) > 4096 {
		return errors.New("artifact design guidance exceeds 4096 bytes")
	}
	if d.Choices[Feedback] && d.Workspace == "" {
		return errors.New("choose a feedback workspace")
	}
	return nil
}
func (d Data) effectiveMemory() string {
	if !d.Developer.Enabled(Memory) {
		return ""
	}
	return d.StructuredMemory
}
