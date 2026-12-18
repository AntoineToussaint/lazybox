package acp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
)

// Serialize ACP writes, including ordinary fs/write_text_file, across
// conversations sharing a workspace. External editors do not take this lock.
var workspaceWrites sync.Mutex

type writeReceipts struct {
	dir, conversation, profile string
	grants                     map[string]json.RawMessage // one current-turn approval per tool call, guarded by session.mu
}

func (a Adapter) receiptsFor(o agent.Open) writeReceipts {
	if a.State == "" || o.ID == "" || o.Profile == "" {
		return writeReceipts{}
	}
	return writeReceipts{dir: filepath.Join(a.State, "acp-write-receipts"), conversation: o.ID, profile: o.Profile}
}

func (s *session) permissionReply(id json.RawMessage, req permissionRequest, outcome map[string]string) error {
	s.mu.Lock()
	key := s.recordGrant(req, outcome)
	s.mu.Unlock()
	err := s.p.Reply(id, map[string]any{"outcome": outcome})
	if err != nil && key != "" {
		s.mu.Lock()
		delete(s.receipts.grants, key)
		s.mu.Unlock()
	}
	return err
}

// Caller holds s.mu. Bind the grant to the actual permission request, never
// to mutable session/update fields or the agent's later description of it.
func (s *session) recordGrant(req permissionRequest, outcome map[string]string) string {
	if s.receipts.dir == "" || s.state.Turn == "" || req.SessionID != s.ref {
		return ""
	}
	var c toolCall
	if json.Unmarshal(req.ToolCall, &c) != nil || c.ID == "" {
		return ""
	}
	delete(s.receipts.grants, c.ID)
	if c.Kind != "edit" || outcome["outcome"] != "selected" || len(c.RawInput) == 0 {
		return ""
	}
	allowed := false
	for _, o := range req.Options {
		if o.ID == outcome["optionId"] {
			// Either selection grants only this exact edit once. Reject
			// ambiguous option IDs even when both would allow the edit.
			if allowed || (o.Kind != "allow_once" && o.Kind != "allow_always") {
				return ""
			}
			allowed = true
		}
	}
	if !allowed {
		return ""
	}
	if s.receipts.grants == nil {
		s.receipts.grants = make(map[string]json.RawMessage)
	}
	s.receipts.grants[c.ID] = c.RawInput
	return c.ID
}

type writeRequest struct {
	SessionID        string  `json:"sessionId"`
	EffectID         string  `json:"effectId"`
	ToolCallID       string  `json:"toolCallId"`
	Path             string  `json:"path"`
	ExpectedRevision string  `json:"expectedRevision"`
	ContentSHA256    string  `json:"contentSha256"`
	Content          *string `json:"content"`
}

func writeDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func isFileDigest(v string) bool {
	if len(v) != 64 || strings.ToLower(v) != v {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}

func (p writeRequest) current(root *os.Root, path string) (string, error) {
	info, err := root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && p.ExpectedRevision == "absent" {
		return "", nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > fileLimit || p.ExpectedRevision == "absent" {
		return "", clientError{invalidParams, "file revision changed"}
	}
	f, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, fileLimit+1))
	if err != nil || len(b) > fileLimit || writeDigest(b) != p.ExpectedRevision {
		return "", clientError{invalidParams, "file revision changed"}
	}
	return string(b), nil
}

func (p writeRequest) authorized(grant json.RawMessage, cwd, before string) bool {
	var args map[string]*string
	if json.Unmarshal(grant, &args) != nil || args["path"] == nil {
		return false
	}
	name := *args["path"]
	if filepath.IsLocal(name) {
		name = filepath.Join(cwd, name)
	}
	if name != p.Path {
		return false
	}
	if p.ExpectedRevision == "absent" {
		return len(args) == 2 && args["content"] != nil && *args["content"] == *p.Content
	}
	return len(args) == 3 && args["old"] != nil && args["new"] != nil && *args["old"] != "" && strings.Count(before, *args["old"]) == 1 && strings.Replace(before, *args["old"], *args["new"], 1) == *p.Content
}

func (s *session) receiptedFile(raw json.RawMessage, lookup bool) (any, error) {
	var p writeRequest
	if s.receipts.dir == "" || json.Unmarshal(raw, &p) != nil || p.SessionID == "" || p.EffectID == "" || len(p.EffectID) > 512 || !isFileDigest(p.ContentSHA256) || (p.ExpectedRevision != "absent" && !isFileDigest(p.ExpectedRevision)) {
		return nil, clientError{invalidParams, "invalid write receipt request"}
	}
	if !lookup && (p.Content == nil || len(*p.Content) > fileLimit || writeDigest([]byte(*p.Content)) != p.ContentSHA256) {
		return nil, clientError{invalidParams, "missing content or digest mismatch"}
	}
	workspaceWrites.Lock()
	defer workspaceWrites.Unlock()
	s.mu.Lock()
	valid := s.ref == p.SessionID
	grant := s.receipts.grants[p.ToolCallID]
	if !lookup && valid {
		delete(s.receipts.grants, p.ToolCallID)
	}
	s.mu.Unlock()
	if !valid || s.readOnly() {
		return nil, clientError{invalidParams, "write receipts require the same writable session"}
	}
	path, err := s.workspacePath(p.Path, true)
	if err != nil {
		return nil, err
	}
	scope, _ := json.Marshal([]string{s.receipts.conversation, s.receipts.profile, s.cwd, p.SessionID, p.EffectID})
	intent, _ := json.Marshal([]string{p.Path, path, p.ExpectedRevision, p.ContentSHA256})
	key := filepath.Join(s.receipts.dir, writeDigest(scope))
	fingerprint := writeDigest(intent)
	// The exclusive reservation is synced before mutation. A lost response
	// after a committed receipt returns that receipt even if the file changed.
	// A surviving pending reservation is never dispatched again.
	status := func(v string) map[string]string { return map[string]string{"status": v} }
	data, err := os.ReadFile(key)
	if err == nil {
		switch string(data) {
		case "committed " + fingerprint:
			return status("committed"), nil
		case "pending " + fingerprint, "":
			return status("unknown"), nil
		default:
			return nil, clientError{invalidParams, "write effect does not match its receipt"}
		}
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if lookup {
		return status("absent"), nil
	}
	if len(grant) == 0 {
		return nil, clientError{invalidParams, "missing approved write or content mismatch"}
	}
	cwd, err := filepath.EvalSymlinks(s.cwd)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(cwd, path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, clientError{invalidParams, "workspace changed"}
	}
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	before, err := p.current(root, rel)
	if err != nil {
		return nil, err
	}
	if !p.authorized(grant, s.cwd, before) {
		return nil, clientError{invalidParams, "write differs from approval"}
	}
	if err := s.writeApproved(key, fingerprint, path, p); err != nil {
		return nil, err
	}
	return status("committed"), nil
}

func (s *session) writeApproved(key, fingerprint, path string, p writeRequest) error {
	if err := os.MkdirAll(s.receipts.dir, 0700); err != nil {
		return err
	}
	if err := atomicfile.SyncDir(filepath.Dir(s.receipts.dir)); err != nil {
		return err
	}
	if s.readOnly() {
		return clientError{invalidParams, "write receipts require the same writable session"}
	}
	f, err := os.OpenFile(key, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	// Release only our own reservation, and only on a known non-write.
	// A crash must leave pending intact until the outcome is inspected.
	refuse := func(cause error) error {
		if err := os.Remove(key); err != nil {
			return errors.Join(cause, err)
		}
		if err := atomicfile.SyncDir(s.receipts.dir); err != nil {
			return errors.Join(cause, err)
		}
		return cause
	}
	if err = f.Close(); err != nil {
		return refuse(err)
	}
	if err = atomicfile.WriteFile(key, []byte("pending "+fingerprint)); err != nil {
		return refuse(err)
	}
	if s.readOnly() {
		return refuse(clientError{invalidParams, "write receipts require the same writable session"})
	}
	if dispatched, err := s.replaceFile(path, *p.Content, &p); err != nil {
		if !dispatched {
			return refuse(err)
		}
		return err
	}
	if err = atomicfile.SyncDir(filepath.Dir(path)); err != nil {
		return err
	}
	return atomicfile.WriteFile(key, []byte("committed "+fingerprint))
}
