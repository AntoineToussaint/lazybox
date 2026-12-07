package runner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/codecheckpoints"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

type conversationFork struct {
	id, source, profileBinding, provider string
	thread, turn, operation              string
	cursor                               uint64
	history                              []agent.Event
	// message stands in for turn when the turn was recorded without a native
	// id: the provider's id of its last message (agent.Open.ForkAfterMessage).
	message string
	// cut: the fork replaces its source conversation from this cursor on, as
	// the source's successor (RewindConversation), instead of starting a
	// conversation of its own with a copy of the history.
	cut uint64
}

// readForkBoundary already strips provider metadata from inherited replies.
// Keep their text in bounded chunks instead of syncing every streamed token
// separately when the child's journal is created. Prompts and turn boundaries
// stay separate, and the source journal is untouched.
func compactForkHistory(history []agent.Event) []agent.Event {
	var compacted []agent.Event
	for at := 0; at < len(history); {
		event := history[at]
		at++
		if event.Type == "message_delta" {
			var text strings.Builder
			text.WriteString(event.Text)
			for at < len(history) && history[at].Type == "message_delta" && text.Len()+len(history[at].Text) <= 64<<10 {
				text.WriteString(history[at].Text)
				at++
			}
			event.Text = text.String()
		}
		compacted = append(compacted, event)
	}
	return compacted
}

// recordedBy says which turns of e's conversation a fork can be cut after:
// those of a provider session of e's provider and account, each in the
// session that recorded it. After an edit in place (RewindConversation) that
// is not always the conversation's current session.
func recordedBy(e *Execution, timeline *Timeline) func(cursor uint64, session string) bool {
	profile := e.Engine.Snapshot().Profile
	return func(cursor uint64, session string) bool {
		recorded := timeline.attempt(cursor)
		return session != "" && recorded != nil && recorded.Saved.Provider == e.Saved.Provider && recorded.Engine.Snapshot().Profile == profile
	}
}

func conversationForkID(source, after string, before uint64, checkpointFiles bool, requestKey string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("fork:%q:%q:%d:%t:%q", source, after, before, checkpointFiles, requestKey)))
	return fmt.Sprintf("%x", sum[:16])
}

// CheckRestartBoundary verifies the selected prompt without provisioning a child.
func (b *Bench) CheckRestartBoundary(ctx context.Context, source string, before uint64) error {
	e, err := b.Get(source)
	if err != nil {
		return err
	}
	state := e.Engine.Snapshot()
	if (e.Saved.Provider != "codex" && e.Saved.Provider != "claude") || agent.IsAssistant(e.Purpose) || state.Reference == "" {
		return agent.ErrUnsupported
	}
	timeline, err := b.OpenTimeline(source)
	if err != nil {
		return err
	}
	_, err = b.forkBoundary(ctx, e, timeline, "", before, nil)
	return err
}

// ForkConversation starts a separate provider conversation from an ended turn boundary.
func (b *Bench) ForkConversation(ctx context.Context, source, after string, before uint64, checkpointFiles bool, requestKey string) (*Execution, error) {
	if source == "" || (after == "") == (before == 0) {
		return nil, errors.New("select one conversation boundary")
	}
	if requestKey == "" || len(requestKey) > 128 {
		return nil, errors.New("fork request key required (max 128 bytes)")
	}
	// Both the conversation and worktree provisioning are keyed by the request.
	// A client can retry after a lost response without making another branch.
	id := conversationForkID(source, after, before, checkpointFiles, requestKey)
	b.forkMu.Lock()
	defer b.forkMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if existing, err := b.History.Get(ctx, id); err == nil {
		// Claude can open a fresh child before its first prompt assigns a native ID.
		// Only a live execution is evidence that an unreferenced child actually opened.
		b.mu.Lock()
		live := b.items[id]
		b.mu.Unlock()
		if existing.ForkedFrom != source || (existing.Snapshot.Reference == "" && (live == nil || live.Engine.Snapshot().Closed)) {
			return nil, errors.New("the previous fork failed to start; open a new fork to try again")
		}
		return b.Get(id)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	e, err := b.Get(source)
	if err != nil {
		return nil, err
	}
	state := e.Engine.Snapshot()
	if (e.Saved.Provider != "codex" && e.Saved.Provider != "claude") || agent.IsAssistant(e.Purpose) || state.Reference == "" {
		return nil, agent.ErrUnsupported
	}
	timeline, err := b.OpenTimeline(source)
	if err != nil {
		return nil, err
	}
	fork, err := b.forkBoundary(ctx, e, timeline, after, before, nil)
	if err != nil {
		return nil, err
	}
	fork.id, fork.source = id, source
	fork.provider = e.Saved.Provider
	fork.profileBinding = e.Saved.ProfileBindings[state.Profile]
	options := e.Options
	options.NoRotation = true
	options.RotationProfiles = nil
	cwd, collection := e.Cwd, e.CollectionID
	if checkpointFiles {
		collection, err = b.forkCheckpointWorkspace(ctx, e, id, fork.operation, before != 0)
		if err != nil {
			return nil, err
		}
		cwd = ""
	}
	child, err := b.open(state.Profile, cwd, "", options, b.GatewayID(e), "", "", collection, e.Purpose, "", false, fork)
	if err != nil && checkpointFiles {
		return nil, fmt.Errorf("checkpoint workspace %s was created, but the conversation could not start: %w", collection, err)
	}
	return child, err
}

func (b *Bench) forkCheckpointWorkspace(ctx context.Context, e *Execution, key, operation string, before bool) (string, error) {
	if b.Collections == nil || e.CollectionID == "" || operation == "" {
		return "", errors.New("a workspace checkpoint is unavailable for this turn")
	}
	record, err := b.CodeCheckpoints(e.ID)
	if err != nil {
		return "", err
	}
	var point *codecheckpoints.Point
	for i := range record.Turns {
		turn := &record.Turns[i]
		if turn.OperationID == operation {
			point = turn.After
			if before {
				point = &turn.Before
			}
			break
		}
	}
	if point == nil || len(point.Repos) == 0 {
		return "", errors.New("the selected turn has no retained file checkpoint")
	}
	source, err := b.Collections.Get(e.CollectionID)
	if err != nil {
		return "", err
	}
	spec := collections.Spec{Name: "Fork of " + source.Name}
	if len(spec.Name) > 128 {
		spec.Name = "Conversation fork"
	}
	for _, snapshot := range point.Repos {
		if snapshot.Error != "" || snapshot.Commit == "" || snapshot.SkippedCount > 0 || len(snapshot.Skipped) > 0 {
			return "", fmt.Errorf("file checkpoint for %s is incomplete", snapshot.Member)
		}
		var repository string
		for _, member := range source.Members {
			if member.Ready && member.Name == snapshot.Member && member.Path == snapshot.Path {
				repository = member.RepositoryID
				break
			}
		}
		if repository == "" {
			return "", fmt.Errorf("checkpoint repository %s is unavailable", snapshot.Member)
		}
		spec.Members = append(spec.Members, collections.MemberSpec{Name: snapshot.Member, RepositoryID: repository, BaseRef: snapshot.Commit})
	}
	workspace, err := b.Collections.Create(ctx, key, spec)
	return workspace.ID, err
}

var errInheritedBoundary = errors.New("the selected prompt starts immediately after inherited history")

func (b *Bench) forkBoundary(ctx context.Context, e *Execution, timeline *Timeline, after string, before uint64, visited map[string]bool) (conversationFork, error) {
	fork, err := readForkBoundary(ctx, timeline, recordedBy(e, timeline), after, before)
	if !errors.Is(err, errInheritedBoundary) {
		return fork, err
	}
	if e.Saved.ForkedFrom == "" {
		return fork, errors.New("missing source for inherited conversation history")
	}
	if e.Saved.ForkThread != "" && e.Saved.ForkTurn != "" {
		fork.thread, fork.turn = e.Saved.ForkThread, e.Saved.ForkTurn
		return fork, nil
	}
	// Older children only recorded the source timeline cursor.
	if visited == nil {
		visited = make(map[string]bool)
	}
	if visited[e.ID] || e.Saved.ForkCursor == 0 {
		return fork, errors.New("invalid inherited conversation boundary")
	}
	visited[e.ID] = true
	parent, err := b.Get(e.Saved.ForkedFrom)
	if err != nil {
		return fork, err
	}
	parentTimeline, err := b.OpenTimeline(parent.ID)
	if err != nil {
		return fork, err
	}
	cursor := e.Saved.ForkCursor
	if cursor > parentTimeline.Retained() {
		return fork, errors.New("source fork boundary is no longer retained")
	}
	record, err := parentTimeline.Next(ctx, cursor-1)
	if err != nil {
		return fork, err
	}
	var event agent.Event
	if err := json.Unmarshal(record.Value, &event); err != nil {
		return fork, err
	}
	var turn string
	if event.Type == "message_delta" && event.TurnID != "" {
		turn, cursor = event.TurnID, 0
	} else if event.Type != "operation_accepted" {
		return fork, errors.New("source fork boundary unavailable")
	}
	origin, err := b.forkBoundary(ctx, parent, parentTimeline, turn, cursor, visited)
	if err != nil {
		return fork, err
	}
	fork.thread, fork.turn = origin.thread, origin.turn
	return fork, nil
}

// readForkBoundary reads the history a fork keeps and the provider turn it is
// cut after. native says whether the turn that ended at a cursor, in a
// provider session, is one a fork can be cut after (recordedBy).
func readForkBoundary(ctx context.Context, timeline *Timeline, native func(cursor uint64, session string) bool, after string, before uint64) (conversationFork, error) {
	var fork conversationFork
	var lastEnded agent.Event
	// The provider's id of the running turn's latest message, and of the last
	// ended turn's last one: where a turn recorded without a native id ended.
	var message, lastMessage string
	var replyCursor uint64
	var historyLength, turnStartIndex int
	var acknowledged string
	var active, laterTurn, unknownHistory, localTurn bool
	prompts := map[string]agent.Event{}
	for cursor, end := uint64(0), timeline.Retained(); cursor < end; {
		record, err := timeline.Next(ctx, cursor)
		if err != nil {
			return fork, err
		}
		cursor = record.Sequence
		var event agent.Event
		if err := json.Unmarshal(record.Value, &event); err != nil {
			return fork, err
		}
		if cursor == before {
			if unknownHistory && localTurn {
				return fork, errors.New("the previous turn has no retained ended boundary on this provider session")
			}
			if active || laterTurn {
				return fork, errors.New("this prompt arrived before the previous turn completed")
			}
			if event.OperationID == "" || !turnStart(record.Value) {
				break
			}
			var prompt struct {
				ImageCount int `json:"imageCount"`
				Data       struct {
					Files []json.RawMessage `json:"files"`
				} `json:"data"`
			}
			if err := json.Unmarshal(record.Value, &prompt); err != nil {
				return fork, err
			}
			if prompt.ImageCount > 0 || len(prompt.Data.Files) > 0 {
				return fork, errors.New("edit and retry requires a prompt without attachments")
			}
			if lastEnded.SessionID != "" {
				fork.thread, fork.turn = lastEnded.SessionID, lastEnded.TurnID
				if fork.turn == "" {
					fork.message = lastMessage
				}
			}
			if unknownHistory {
				fork.cursor, fork.operation = cursor, event.OperationID
				return fork, errInheritedBoundary
			}
			fork.cursor, fork.history = cursor, fork.history[:historyLength]
			fork.operation = event.OperationID
			return fork, nil
		}
		if event.AgentID != "" && event.AgentID != "root" {
			continue
		}
		switch event.Type {
		case "operation_accepted":
			if turnStart(record.Value) {
				prompt := agent.Event{Type: event.Type, Text: event.Text}
				if event.OperationID == "" {
					fork.history = append(fork.history, prompt)
				} else {
					localTurn, laterTurn = true, true
					prompts[event.OperationID] = prompt
				}
			}
		case "receipt":
			var delivery struct {
				Receipt agent.Receipt `json:"receipt"`
			}
			if err := json.Unmarshal(record.Value, &delivery); err != nil {
				return fork, err
			}
			if prompt, found := prompts[delivery.Receipt.ID]; found {
				if delivery.Receipt.Delivery == "acknowledged" || delivery.Receipt.Delivery == "delivered" {
					if event.Status == "steered" || event.Status == "delegation_requested" {
						fork.history = append(fork.history, prompt)
					} else {
						fork.history = append(fork.history, agent.Event{})
						copy(fork.history[turnStartIndex+1:], fork.history[turnStartIndex:])
						fork.history[turnStartIndex] = prompt
						acknowledged = delivery.Receipt.ID
					}
				}
				delete(prompts, delivery.Receipt.ID)
			}
		case "message_delta":
			if replyCursor == 0 && event.TurnID == after && event.Text != "" {
				replyCursor = cursor
			}
			fork.history = append(fork.history, agent.Event{Type: event.Type, Text: event.Text})
		case "usage":
			var usage struct {
				Data struct {
					RequestID string `json:"requestId"`
				} `json:"data"`
			}
			if json.Unmarshal(record.Value, &usage) == nil && usage.Data.RequestID != "" {
				message = usage.Data.RequestID
			}
		case "turn_started":
			localTurn, active = true, true
		case "turn_ended":
			operation := event.OperationID
			if operation == "" {
				operation = acknowledged
			}
			if prompt, found := prompts[operation]; found {
				fork.history = append(fork.history, agent.Event{})
				copy(fork.history[turnStartIndex+1:], fork.history[turnStartIndex:])
				fork.history[turnStartIndex] = prompt
				delete(prompts, operation)
			}
			active = false
			laterTurn = false
			fork.history = append(fork.history, agent.Event{Type: event.Type, Status: event.Status})
			turnStartIndex, acknowledged = len(fork.history), ""
			ended := message
			message = ""
			// A turn recorded without its native id is still a boundary when it
			// names its last message: the adapter finds where it ended.
			// A stopped or failed turn is a stable fork point too. Success
			// is an outcome, not evidence that the native boundary exists.
			knownEnd := event.Status == "completed" || event.Status == "interrupted" || event.Status == "failed"
			unknownHistory = !native(cursor, event.SessionID) || !knownEnd || (event.TurnID == "" && ended == "")
			if unknownHistory {
				continue
			}
			lastEnded, lastMessage = event, ended
			historyLength = len(fork.history)
			if after != "" && after == event.TurnID {
				fork.thread, fork.turn, fork.cursor, fork.operation = event.SessionID, after, replyCursor, operation
				return fork, nil
			}
		}
	}
	return conversationFork{}, errors.New("this message has no supported ended conversation boundary")
}
