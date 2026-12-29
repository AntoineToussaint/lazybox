package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/availability"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
)

// SetPermission changes a running session's permission mode and remembers it,
// so a resume or a subscription rotation keeps the new mode.
func (b *Bench) SetPermission(ctx context.Context, e *Execution, operationID, mode, exitPlanRequestID string) (agent.Receipt, error) {
	exitPlan := exitPlanRequestID != ""
	if exitPlan && (mode != "yolo" || !planExit(e, e.Engine.Snapshot().Pending[exitPlanRequestID])) {
		return agent.Receipt{}, errors.New("the conversation has no matching plan exit approval")
	}
	if err := b.permissionAllowed(e, mode, exitPlan); err != nil {
		return agent.Receipt{}, err
	}
	r, err := e.Engine.Apply(ctx, agent.Operation{ID: operationID, Kind: agent.Permission, Permission: mode})
	if err != nil || r.Delivery == "failed" {
		return r, err
	}
	if err = b.remember(ctx, e, mode, exitPlan); err != nil {
		return r, err
	}
	// The conversation says what changed, where the person reads it.
	_ = b.Record(e, agent.Event{Type: "permission_changed", Text: mode, Status: "live"})
	if mode == "yolo" {
		b.allowWaiting(ctx, e, operationID)
	}
	return r, nil
}

// allowWaiting approves the requests already waiting that Full access would
// not have asked about. The new mode reaches only the agent's next requests:
// without this, the person who chose Full access on one of several cards
// still had to allow every other one by hand. A request that is settled
// meanwhile, or that the agent no longer waits for, stays as it is: its card
// shows it.
func (b *Bench) allowWaiting(ctx context.Context, e *Execution, operationID string) {
	pending := e.Engine.Snapshot().Pending
	ids := make([]string, 0, len(pending))
	for id, request := range pending {
		if fullAccessCovers(request) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids) // a stable order, for a stable record
	for _, id := range ids {
		// Derived from the permission change, so retrying that change
		// retries these approvals instead of sending new ones.
		sum := sha256.Sum256([]byte(operationID + "\x00" + id))
		r, err := e.Engine.Apply(ctx, agent.Operation{ID: "full-access-" + hex.EncodeToString(sum[:16]), Kind: agent.Approve, RequestID: id, Decision: "accept"})
		if err != nil || r.Error != "" || r.Delivery == "failed" {
			continue
		}
		_ = b.PlanApproved(ctx, e, pending[id])
	}
	b.allowWaitingFollowUps(ctx, e)
	b.allowWaitingRepositories(ctx, e)
}

func (b *Bench) allowWaitingFollowUps(ctx context.Context, e *Execution) {
	for _, r := range b.PendingConversationStarts(e) {
		if r.Peer != nil {
			_, _ = b.sendPendingFollowUp(ctx, r, directFollowUp{session: e.ID})
		}
	}
}

// fullAccessCovers says whether Full access lets request through without
// asking, as the providers apply it to new requests: every tool approval but
// a change to Lazybox's own settings, which always asks, and a request for
// more access that names nothing Lazybox can grant.
func fullAccessCovers(request agent.Event) bool {
	if request.Type != "approval" {
		return false
	}
	var data struct {
		Tool      string `json:"tool"`
		Grantable *bool  `json:"grantable"`
	}
	_ = json.Unmarshal(request.Data, &data)
	if data.Tool == agent.SettingsUpdateTool || strings.HasPrefix(data.Tool, "mcp__lazybox_settings__") {
		return false
	}
	return request.Text != codexPermissionsRequest || (data.Grantable != nil && *data.Grantable)
}

// codexPermissionsRequest is Codex asking for more access than it has.
const codexPermissionsRequest = "item/permissions/requestApproval"

// planExit says whether request is the plan's own exit approval in a Claude
// conversation that is planning.
func planExit(e *Execution, request agent.Event) bool {
	return e.Profile.Provider == "claude" && e.Options.Workflow == "plan" && request.Type == "approval" && request.Text == "ExitPlanMode" && (request.AgentID == "" || request.AgentID == "root")
}

// PlanApproved records that the person approved the plan: the agent leaves
// plan mode whichever allow they chose, so the conversation does too, and a
// later request can offer Full access and a resume does not plan again.
func (b *Bench) PlanApproved(ctx context.Context, e *Execution, request agent.Event) error {
	if !planExit(e, request) {
		return nil
	}
	execute := func(options *accounts.Options) { options.Workflow = "execute" }
	if err := b.History.Amend(ctx, e.ID, func(r *sessionstore.Record) { execute(&r.Options) }); err != nil {
		return err
	}
	e.activity.Lock()
	execute(&e.Options)
	execute(&e.Saved.Options)
	e.activity.Unlock()
	return nil
}

// MissionPermissionCeiling reports the same effective bound for session
// controls and enforcement. An ordinary conversation has no mission limit.
func (b *Bench) MissionPermissionCeiling(session string) string {
	id, role := b.PlannedPrincipal(session)
	if id == "" {
		return ""
	}
	if role == "revoked" {
		return "revoked"
	}
	if role == "consultant" {
		return "read-only"
	}
	st, err := b.Planned.Get(id)
	if err != nil {
		return "revoked"
	}
	runtime := b.Preferences.Snapshot().Permission
	if runtime == "" {
		runtime = b.Config.Defaults.Permission
	}
	return work.NarrowerPermission(st.Permission, runtime)
}

func (b *Bench) permissionAllowed(e *Execution, mode string, exitPlan bool) error {
	if ceiling := b.MissionPermissionCeiling(e.ID); ceiling != "" && (ceiling == "revoked" || work.NarrowerPermission(ceiling, mode) != mode) {
		return errors.New("permission exceeds mission assignment")
	}
	if !agent.PermissionModes[mode] {
		return errors.New("permission must be ask, read-only or yolo")
	}
	if agent.IsAssistant(e.Purpose) {
		return errors.New("assistant conversations are read-only")
	}
	if mode == "yolo" && e.Options.Workflow == "plan" && !exitPlan {
		return errors.New("YOLO is incompatible with plan mode")
	}
	return nil
}

func (b *Bench) remember(ctx context.Context, e *Execution, mode string, exitPlan bool) error {
	update := func(options *accounts.Options) {
		options.Permission = mode
		if exitPlan {
			options.Workflow = "execute"
		}
	}
	if err := b.History.Amend(ctx, e.ID, func(r *sessionstore.Record) { update(&r.Options) }); err != nil {
		return err
	}
	e.activity.Lock()
	update(&e.Options)
	update(&e.Saved.Options)
	e.activity.Unlock()
	return nil
}

// RestartWithPermission changes mode for an agent whose running worker predates
// live permission changes: the agent is ended between turns and the same
// provider conversation resumes in a new agent started in that mode.
func (b *Bench) RestartWithPermission(ctx context.Context, e *Execution, mode string) (*Execution, error) {
	if id, _ := b.PlannedPrincipal(e.ID); id != "" {
		return nil, errors.New("restart requires a new mission assignment")
	}
	if err := b.permissionAllowed(e, mode, false); err != nil {
		return nil, err
	}
	if err := restartable(e); err != nil {
		return nil, err
	}
	state := e.Engine.Snapshot()
	if state.Reference == "" || !state.Capabilities.Resume {
		return nil, errors.New("this conversation cannot be resumed by its provider; start a new conversation with that permission")
	}
	if err := b.remember(ctx, e, mode, false); err != nil {
		return nil, err
	}
	next, err := b.restart(ctx, e)
	if err != nil {
		return nil, err
	}
	_ = b.Record(next, agent.Event{Type: "permission_changed", Text: mode, Status: "restart"})
	if mode == "yolo" {
		b.allowWaitingFollowUps(ctx, next)
	}
	return next, nil
}

// restartable says why a conversation's agent cannot be restarted between
// turns to take a new setting, or nil.
func restartable(e *Execution) error {
	state := e.Engine.Snapshot()
	if state.Closed {
		return errors.New("the conversation has ended; resume it to continue")
	}
	if state.Busy || len(state.Pending) > 0 || state.Queued > 0 {
		return errors.New("wait for the agent to finish its turn, or interrupt it, before restarting it")
	}
	return nil
}

// restart ends e's agent and resumes the same provider conversation in a new
// one, started with the options now remembered.
func (b *Bench) restart(ctx context.Context, e *Execution) (*Execution, error) {
	if err := b.StopExecution(ctx, e.ID); err != nil {
		return nil, err
	}
	return b.Resume(ctx, e.ID, false)
}

// SetModelAndEffort switches a running session's model for its following turns and
// remembers it, so a resume or a subscription rotation keeps the new model.
// Asked for during a turn, the change waits for that turn to end (the
// adapters apply it to the next one), and the conversation says so.
func (b *Bench) SetModelAndEffort(ctx context.Context, e *Execution, operationID, model, effort string) (agent.Receipt, error) {
	if id, _ := b.PlannedPrincipal(e.ID); id != "" {
		return agent.Receipt{}, errors.New("model is pinned by the mission assignment")
	}
	e.modelChange.Lock()
	defer e.modelChange.Unlock()
	if err := agent.ValidEffort(e.Profile.Provider, effort); err != nil {
		return agent.Receipt{}, err
	}
	model, err := availability.ResolveModel(b.Models.Get(), e.Profile.Provider, model)
	if err != nil {
		return agent.Receipt{}, err
	}
	if err = agent.ValidModel(model); err != nil {
		return agent.Receipt{}, err
	}
	when := "live"
	if e.Engine.Snapshot().Busy {
		when = "next_turn"
	}
	r, err := e.Engine.Apply(ctx, agent.Operation{ID: operationID, Kind: agent.Model, Model: model, Effort: effort})
	if err != nil || r.Delivery == "failed" {
		return r, err
	}
	if err = b.rememberModel(ctx, e, model, effort); err != nil {
		return r, err
	}
	_ = b.Record(e, agent.Event{Type: "model_changed", Text: model, Status: when})
	return r, nil
}

// RestartWithModelAndEffort switches the model of an agent whose running worker cannot
// switch live: the agent is ended between turns and the same provider
// conversation resumes in a new agent started with that model.
func (b *Bench) RestartWithModelAndEffort(ctx context.Context, e *Execution, model, effort string) (*Execution, error) {
	e.modelChange.Lock()
	defer e.modelChange.Unlock()
	if err := agent.ValidEffort(e.Profile.Provider, effort); err != nil {
		return nil, err
	}
	model, err := availability.ResolveModel(b.Models.Get(), e.Profile.Provider, model)
	if err != nil {
		return nil, err
	}
	if err = agent.ValidModel(model); err != nil {
		return nil, err
	}
	if err := restartable(e); err != nil {
		return nil, err
	}
	state := e.Engine.Snapshot()
	if state.Reference == "" || !state.Capabilities.Resume {
		return nil, errors.New("this conversation cannot be resumed by its provider; start a new conversation with that model")
	}
	if err := b.rememberModel(ctx, e, model, effort); err != nil {
		return nil, err
	}
	next, err := b.restart(ctx, e)
	if err != nil {
		return nil, err
	}
	_ = b.Record(next, agent.Event{Type: "model_changed", Text: model, Status: "restart"})
	return next, nil
}

func (b *Bench) rememberModel(ctx context.Context, e *Execution, model, effort string) error {
	if effort == "" {
		effort = e.Options.Effort
	}
	if err := b.History.Amend(ctx, e.ID, func(r *sessionstore.Record) { r.Options.Model, r.Options.Effort = model, effort }); err != nil {
		return err
	}
	e.activity.Lock()
	e.Options.Model, e.Options.Effort = model, effort
	e.Saved.Options.Model, e.Saved.Options.Effort = model, effort
	e.activity.Unlock()
	return nil
}
