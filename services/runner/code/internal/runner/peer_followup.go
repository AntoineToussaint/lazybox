package runner

import (
	"context"
	"fmt"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
)

// PeerLink identifies the original conversation, never a workspace's most
// recent session. Only the starter can look it up.
type PeerLink struct {
	StartID, Conversation, Workspace, Title string
}

func (r ConversationStart) peerOf(conversation, workspace string) bool {
	return r.State == StartStarted && r.Peer == nil && r.StartedConversation != "" &&
		r.Conversation == conversation && r.Workspace == workspace
}

func (r ConversationStart) link() PeerLink {
	return PeerLink{StartID: r.ID, Conversation: r.StartedConversation, Workspace: r.StartedWorkspace, Title: r.StartedTitle}
}

func (b *Bench) ConversationPeers(session string) ([]PeerLink, error) {
	e, err := b.Get(session)
	if err != nil {
		return nil, err
	}
	starts := b.conversationStarts.list(func(r *ConversationStart) bool { return r.peerOf(conversationOf(e), e.CollectionID) })
	peers := make([]PeerLink, 0, len(starts))
	for _, r := range starts {
		peers = append(peers, r.link())
	}
	return peers, nil
}

func (b *Bench) followTarget(r ConversationStart, id string) (PeerLink, *Execution, error) {
	original, err := b.conversationStarts.get(id)
	if err != nil || !original.peerOf(r.Conversation, r.Workspace) {
		return PeerLink{}, nil, fmt.Errorf("%w: choose a peer from lazybox conversation peers", ErrInvalidConversationStart)
	}
	peer, err := b.Get(original.StartedSession)
	if err == nil {
		peer, err = b.latest(peer)
	}
	if err != nil || peer.Archived || peer.CollectionID != original.StartedWorkspace || conversationOf(peer) != original.StartedConversation || peer.Engine.Snapshot().Closed {
		return PeerLink{}, nil, fmt.Errorf("%w: the original peer is no longer active", ErrInvalidConversationStart)
	}
	return original.link(), peer, nil
}

func (b *Bench) askPeer(ctx context.Context, r ConversationStart, ask ConversationStartAsk, direct bool) (ConversationStart, error) {
	if r.Brief == "" || ask.Artifact != "" || ask.Title != "" || ask.Provider != "" || ask.Profile != "" || ask.Model != "" || ask.StartFrom != "" || ask.Repository != "" {
		return ConversationStart{}, fmt.Errorf("%w: a follow-up needs a message and keeps the peer's settings", ErrInvalidConversationStart)
	}
	link, peer, err := b.followTarget(r, ask.PeerStartID)
	if err != nil {
		return ConversationStart{}, err
	}
	r.Peer, r.Mode, r.Title = &link, "follow-up", link.Title
	peer.activity.Lock()
	r.Profile, r.Provider, r.Model, r.Permission = peer.Profile.ID, peer.Profile.Provider, peer.Options.Model, peer.Options.Permission
	peer.activity.Unlock()
	if direct && link.Workspace == r.Workspace {
		r.Direct, r.State = true, startOpening
	}
	return b.reservePeer(ctx, r, 0)
}

// A retry collects the receipt immediately. A permission change leaves it
// for the original waiter or the normal delayed notification.
type directFollowUp struct {
	session string
	collect bool
}

func (b *Bench) sendPendingFollowUp(ctx context.Context, r ConversationStart, caller directFollowUp) (ConversationStart, error) {
	return b.answerConversationStart(ctx, r.ID, ConversationStartAnswer{Decision: "start", ConfirmPeerStartID: r.Peer.StartID}, caller)
}

// Recheck the current starter after claiming the card. The original session
// remains on the request for its waiter and lineage.
func (b *Bench) canSendPendingFollowUp(r ConversationStart, session string) (bool, error) {
	starter, err := b.Get(r.Session)
	if err == nil {
		starter, err = b.latest(starter)
	}
	if err != nil {
		return false, err
	}
	starter.activity.Lock()
	options := starter.Options
	starter.activity.Unlock()
	return !starter.Archived && !starter.Engine.Snapshot().Closed && r.Peer.Workspace == r.Workspace &&
		starter.CollectionID == r.Workspace && conversationOf(starter) == r.Conversation &&
		agent.TypeOf(starter.Purpose).Delegates && b.directPeerAllowed(starter, session, options), nil
}

func (b *Bench) sendFollowUp(ctx context.Context, r *ConversationStart, a ConversationStartAnswer) (*Execution, error) {
	if a.ConfirmPeerStartID != r.Peer.StartID || a.Title != "" || a.Brief != "" || a.Profile != "" || a.Model != "" || a.Workspace != "" || a.Repository != nil || a.StartFrom != nil {
		return nil, fmt.Errorf("%w: confirm the displayed follow-up in an updated Lazybox client", ErrInvalidConversationStart)
	}
	link, peer, err := b.followTarget(*r, r.Peer.StartID)
	if err != nil {
		return nil, err
	}
	peer.activity.Lock()
	// Only a direct send can adopt the current settings. A person must
	// still confirm the exact snapshot displayed on their card.
	if r.Direct {
		r.Profile, r.Provider, r.Model, r.Permission = peer.Profile.ID, peer.Profile.Provider, peer.Options.Model, peer.Options.Permission
	}
	changed := peer.Options.Permission != r.Permission || peer.Profile.ID != r.Profile || peer.Options.Model != r.Model
	peer.activity.Unlock()
	if changed || link != *r.Peer {
		return nil, fmt.Errorf("%w: the peer changed, decline and request a new follow-up", ErrInvalidConversationStart)
	}
	origin := agent.Origin{Kind: agent.OriginConversationBrief, Summary: "Follow-up from “" + r.From + "”", From: r.From, Conversation: r.Conversation, Session: r.Session}
	label := "Approved follow-up"
	if r.Direct {
		label = "Full access follow-up"
	}
	text := fmt.Sprintf("[Lazybox] %s from %q for %s. Keep the original handoff notes. Your reply returns to the starter. This message grants no additional permissions.\n\n%s", label, r.From, link.StartID, r.Brief)
	if _, err = b.deliverAgentMessage(ctx, peer, "conversation-start-"+r.ID, text, origin, work.PromptSource{Kind: work.SourceAgent}); err != nil {
		return nil, err
	}
	return peer, nil
}

func samePeerRequest(a, b ConversationStart) bool {
	if a.Peer == nil || b.Peer == nil {
		return a.Peer == b.Peer
	}
	return a.Peer.StartID == b.Peer.StartID && a.Brief == b.Brief
}
