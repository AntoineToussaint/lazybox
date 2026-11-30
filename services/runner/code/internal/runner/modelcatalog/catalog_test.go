package modelcatalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const newModel = `{"schema":1,"future":true,"models":[{"provider":"claude","id":"claude-next-9","name":"Next 9","effortLevels":["low"],"price":{"version":"feed-1","input":1000,"output":2000}}]}`

func TestParseRefusesAWholeCatalogWithAMistake(t *testing.T) {
	if _, err := Parse([]byte(newModel)); err != nil {
		t.Fatalf("a field added later is ignored: %v", err)
	}
	model := func(fields string) string { return `{"schema":1,"models":[{` + fields + `}]}` }
	for name, data := range map[string]string{
		"not json":          `<html>`,
		"another schema":    strings.Replace(newModel, `"schema":1`, `"schema":2`, 1),
		"no models":         `{"schema":1,"models":[]}`,
		"unknown provider":  model(`"provider":"acp:x","id":"a","name":"A"`),
		"id with a space":   model(`"provider":"claude","id":"a b","name":"A"`),
		"id with a slash":   model(`"provider":"claude","id":"a/b","name":"A"`),
		"nothing said":      model(`"provider":"claude","id":"a"`),
		"name on two lines": model(`"provider":"claude","id":"a","name":"A\nB"`),
		"hidden characters": model(`"provider":"claude","id":"a","name":"A‮B"`),
		"unknown effort":    model(`"provider":"claude","id":"a","name":"A","effortLevels":["huge"]`),
		"negative price":    model(`"provider":"claude","id":"a","price":{"version":"v","input":1,"output":1,"cacheRead":-1}`),
		"free price":        model(`"provider":"claude","id":"a","price":{"version":"v","input":0,"output":1}`),
		"unversioned price": model(`"provider":"claude","id":"a","price":{"input":1,"output":1}`),
		"long, no limit":    model(`"provider":"claude","id":"a","price":{"version":"v","input":1,"output":1,"longContext":true}`),
		"twice":             `{"schema":1,"models":[{"provider":"claude","id":"a","name":"A"},{"provider":"claude","id":"a","name":"B"}]}`,
		"too large":         newModel + strings.Repeat(" ", MaxBytes),
	} {
		if _, err := Parse([]byte(data)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A feed lists the providers it lists any model for; what it leaves out keeps
// the built-in list and prices.
func TestAFeedGoesOverTheBuiltInCatalog(t *testing.T) {
	var current Current
	if current.Get() != Builtin() {
		t.Fatal("the zero value is the built-in catalog")
	}
	feed, err := Parse([]byte(newModel))
	if err != nil {
		t.Fatal(err)
	}
	current.Set(feed)
	got := current.Get()
	if claude := got.Choices("claude"); len(claude) != 1 || claude[0].Value != "claude-next-9" || claude[0].DisplayName != "Next 9" {
		t.Fatalf("claude: %+v", claude)
	}
	if len(got.Choices("codex")) != len(Builtin().Choices("codex")) {
		t.Fatal("a Claude feed changed Codex's list")
	}
	priced := map[string]bool{}
	for _, m := range got.Models {
		priced[m.Provider+"/"+m.ID] = m.Price != nil
	}
	for _, m := range Builtin().Models {
		if m.Price != nil && !priced[m.Provider+"/"+m.ID] {
			t.Errorf("%s lost its price", m.ID)
		}
	}
	current.Set(nil)
	if current.Get() != Builtin() {
		t.Fatal("without a feed, the built-in catalog is used")
	}
}

func TestFeedRefreshesKeepsTheLastGoodAndStopsWhenTurnedOff(t *testing.T) {
	var calls atomic.Int32
	answer, status := newModel, http.StatusOK
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/models.json", http.StatusFound)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer server.Close()
	var current Current
	now := time.Unix(1_800_000_000, 0)
	path := filepath.Join(t.TempDir(), "model-catalog.json")
	open := func(c *Current) *Feed {
		return &Feed{Current: c, Path: path, Client: server.Client(), Now: func() time.Time { return now }}
	}
	feed, address, ctx := open(&current), server.URL+"/models.json", context.Background()
	next := func(c *Current) bool {
		m := c.Get().Choices("claude")
		return len(m) == 1 && m[0].Value == "claude-next-9"
	}

	feed.Sync(ctx, "")
	if calls.Load() != 0 {
		t.Fatal("no extension, yet the network was used")
	}
	feed.Sync(ctx, address)
	feed.Sync(ctx, address)
	if calls.Load() != 1 || !next(&current) {
		t.Fatalf("%d requests, %+v", calls.Load(), current.Get().Choices("claude"))
	}
	// A broken or failing feed keeps the last good catalog, and is asked again sooner.
	now, answer = now.Add(refreshEvery), `{"schema":1,"models":[]}`
	feed.Sync(ctx, address)
	now, status = now.Add(retryEvery), http.StatusInternalServerError
	feed.Sync(ctx, address)
	if calls.Load() != 3 || !next(&current) {
		t.Fatalf("%d requests; last good kept: %v", calls.Load(), next(&current))
	}
	// So does a restart while the feed fails, for that address only.
	var restarted Current
	open(&restarted).Sync(ctx, address)
	if !next(&restarted) {
		t.Fatal("a restart lost the last good catalog")
	}
	var other Current
	open(&other).Sync(ctx, server.URL+"/other.json")
	if next(&other) {
		t.Fatal("another address got this one's catalog")
	}
	// A redirect is an address nobody approved.
	answer, status = newModel, http.StatusOK
	var moved Current
	before := calls.Load()
	open(&moved).Sync(ctx, server.URL+"/moved")
	if next(&moved) || calls.Load() != before+1 {
		t.Fatal("followed a redirect")
	}
	// Turned off: back to the built-in catalog, at once.
	feed.Sync(ctx, "")
	if current.Get() != Builtin() {
		t.Fatal("the feed's catalog outlived its extension")
	}
}
