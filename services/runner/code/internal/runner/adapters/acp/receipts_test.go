package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

func TestWriteReceipts(t *testing.T) {
	for _, kind := range []string{"allow_once", "allow_always"} {
		t.Run(kind, func(t *testing.T) { checkWriteReceipts(t, kind) })
	}
}

func checkWriteReceipts(t *testing.T, kind string) {
	state, cwd := t.TempDir(), t.TempDir()
	open := func() *session {
		r := Adapter{State: state}.receiptsFor(agent.Open{ID: "conversation", Profile: "agent"})
		return &session{cwd: cwd, ref: "session", state: durable{Turn: "turn", Permission: "ask"}, receipts: r}
	}
	s := open()
	body := "private payload"
	path := filepath.Join(cwd, "file")
	p := writeRequest{SessionID: "session", EffectID: "e1", Path: path, Content: &body, ExpectedRevision: "absent", ContentSHA256: writeDigest([]byte(body)), ToolCallID: "call"}
	file := func(lookup bool, want string) {
		t.Helper()
		data, _ := json.Marshal(p)
		v, err := s.receiptedFile(data, lookup)
		if want == "refused" {
			if err == nil {
				t.Fatalf("expected refusal, got %v", v)
			}
			return
		}
		if err != nil || v.(map[string]string)["status"] != want {
			t.Fatalf("want %s, got %v %v", want, v, err)
		}
	}
	approve := func(input map[string]string) {
		t.Helper()
		call, _ := json.Marshal(map[string]any{"toolCallId": "call", "kind": "edit", "rawInput": input})
		if s.recordGrant(permissionRequest{SessionID: "session", ToolCall: call, Options: []permissionOption{{Kind: kind, ID: "yes"}}}, map[string]string{"optionId": "yes", "outcome": "selected"}) == "" {
			t.Fatal("approval not recorded")
		}
	}
	create := map[string]string{"path": "file", "content": body}
	file(true, "absent")
	file(false, "refused")
	approve(map[string]string{"path": "different", "content": body})
	file(false, "refused")
	file(true, "absent")
	// Simulate a competing creator between approval validation and the
	// final preimage check. The exclusive reservation must be released.
	scope, _ := json.Marshal([]string{"conversation", "agent", cwd, p.SessionID, p.EffectID})
	key := filepath.Join(s.receipts.dir, writeDigest(scope))
	resolved, err := s.workspacePath(path, true)
	if err != nil {
		t.Fatal(err)
	}
	intent, _ := json.Marshal([]string{p.Path, resolved, p.ExpectedRevision, p.ContentSHA256})
	approve(create)
	if err := os.WriteFile(path, []byte("competing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.writeApproved(key, writeDigest(intent), resolved, p); err == nil {
		t.Fatal("accepted a changed preimage")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "competing" {
		t.Fatal("changed competing file", err)
	}
	s = open()
	file(true, "absent")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	file(false, "refused")
	approve(create)
	file(false, "committed")
	// Lose the response, change the file externally and restart. The previous
	// result is retrieved by identity without writing or inferring from content.
	if err := os.WriteFile(path, []byte("later"), 0600); err != nil {
		t.Fatal(err)
	}
	s = open()
	file(true, "committed")
	file(false, "committed")
	if b, _ := os.ReadFile(path); string(b) != "later" {
		t.Fatal("replayed an acknowledged write")
	}
	p.ContentSHA256 = writeDigest([]byte("changed"))
	file(true, "refused")
	p.ContentSHA256 = writeDigest([]byte(body))
	s.receipts.profile = "another"
	file(true, "absent")
	s = open()
	s.receipts.conversation = "another"
	file(true, "absent")
	s = open()
	p.SessionID = "another"
	file(true, "refused")
	p.SessionID = "session"
	p.EffectID = "e2"
	old := map[string]string{"path": "file", "old": "later", "new": body}
	approve(old)
	p.ExpectedRevision = writeDigest([]byte("stale"))
	file(false, "refused")
	p.ExpectedRevision = writeDigest([]byte("later"))
	file(false, "refused") // prior approval consumed
	approve(old)
	file(false, "committed")
	if b, _ := os.ReadFile(path); string(b) != body {
		t.Fatal("approved edit was not written")
	}
	entries, err := os.ReadDir(s.receipts.dir)
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	for _, entry := range entries {
		name := filepath.Join(s.receipts.dir, entry.Name())
		b, err := os.ReadFile(name)
		if err != nil || strings.Contains(string(b), body) {
			t.Fatal("receipt contains file data")
		}
		if err = os.WriteFile(name, []byte(strings.Replace(string(b), "committed", "pending", 1)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s = open()
	file(true, "unknown")
	file(false, "unknown")
	s.state.Permission = "read-only"
	file(true, "refused")
}

func TestWriteReceiptWire(t *testing.T) {
	for _, tc := range []struct{ name, decision, always string }{
		{"accept", "accept", ""},
		{"always", "accept", "allow-always"},
		{"decline", "decline", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cwd := workspace(t)
			a := Adapter{State: t.TempDir(), Agent: fakeAgent(t)}
			s, err := a.Open(t.Context(), agent.Open{Cwd: cwd, ID: "test", Profile: "fake", Permission: "ask"})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			_, err = s.Apply(t.Context(), agent.Operation{ID: "send", Kind: agent.Message, Text: "receipt"})
			if err != nil {
				t.Fatal(err)
			}
			events := until(t, s, typed("approval"))
			_, err = s.Apply(t.Context(), agent.Operation{ID: "decision", Kind: agent.Approve, RequestID: events[len(events)-1].RequestID, Decision: tc.decision, Always: tc.always})
			if err != nil {
				t.Fatal(err)
			}
			got := text(until(t, s, typed("turn_ended")))
			data, err := os.ReadFile(filepath.Join(cwd, "receipt.txt"))
			if tc.decision == "decline" {
				if got != "-32602 absent" || !os.IsNotExist(err) {
					t.Fatal(got, err)
				}
			} else if got != "committed committed" || err != nil || string(data) != "approved text" {
				t.Fatal(got, err)
			}
		})
	}
}
