package modelcatalog

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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
		"malformed effort":  model(`"provider":"claude","id":"a","name":"A","effortLevels":["two words"]`),
		"negative price":    model(`"provider":"claude","id":"a","price":{"version":"v","input":1,"output":1,"cacheRead":-1}`),
		"free price":        model(`"provider":"claude","id":"a","price":{"version":"v","input":0,"output":1}`),
		"unversioned price": model(`"provider":"claude","id":"a","price":{"input":1,"output":1}`),
		"long, no limit":    model(`"provider":"claude","id":"a","price":{"version":"v","input":1,"output":1,"longContext":true}`),
		"twice":             `{"schema":1,"models":[{"provider":"claude","id":"a","name":"A"},{"provider":"claude","id":"a","name":"B"}]}`,
		"id not ascii":      model(`"provider":"claude","id":"a\u202eb","name":"A"`),
		"named an alias":    model(`"provider":"claude","id":"claude-x-1","name":"Opus"`),
		"another's id":      `{"schema":1,"models":[{"provider":"claude","id":"claude-fable-5-2","name":"Claude Opus 5.5"},{"provider":"claude","id":"claude-opus-5-5","name":"Opus 5.5"}]}`,
		"same name":         `{"schema":1,"models":[{"provider":"claude","id":"a1","name":"Opus 5.5"},{"provider":"claude","id":"a2","name":"opus-5-5"}]}`,
		"same id read":      `{"schema":1,"models":[{"provider":"claude","id":"claude-a-5-5","name":"A"},{"provider":"claude","id":"claude-a-5.5","name":"B"}]}`,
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

// A feed that only prices a provider's models leaves its list and order alone.
func TestAPriceOnlyFeedKeepsTheListAndItsOrder(t *testing.T) {
	feed, err := Parse([]byte(`{"schema":1,"models":[{"provider":"codex","id":"gpt-6-luna","price":{"version":"mine","input":7,"output":9}},{"provider":"codex","id":"gpt-only-priced","price":{"version":"mine","input":7,"output":9}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var current Current
	current.Set(feed)
	if got, want := current.Get().Choices("codex"), Builtin().Choices("codex"); !reflect.DeepEqual(got, want) {
		t.Fatalf("listed %+v, want %+v", got, want)
	}
	versions := map[string]string{}
	for _, m := range current.Get().Models {
		if m.Price != nil {
			versions[m.ID] = m.Price.Version
		}
	}
	if versions["gpt-6-luna"] != "mine" || versions["gpt-only-priced"] != "mine" || versions["gpt-6.2-sol"] == "mine" {
		t.Fatalf("prices: %v", versions)
	}
	for _, m := range Builtin().Models {
		if m.Price != nil && m.Price.Version == "mine" {
			t.Fatal("the feed changed the built-in catalog")
		}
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
	approved := ""
	open := func(c *Current) *Feed {
		return &Feed{Current: c, Path: path, Address: func() string { return approved }, Client: server.Client(), Now: func() time.Time { return now }}
	}
	sync := func(f *Feed, address string) { approved = address; f.Sync(context.Background()) }
	feed, address := open(&current), server.URL+"/models.json"
	next := func(c *Current) bool {
		m := c.Get().Choices("claude")
		return len(m) == 1 && m[0].Value == "claude-next-9"
	}

	sync(feed, "")
	if calls.Load() != 0 {
		t.Fatal("no extension, yet the network was used")
	}
	sync(feed, address)
	sync(feed, address)
	if calls.Load() != 1 || !next(&current) {
		t.Fatalf("%d requests, %+v", calls.Load(), current.Get().Choices("claude"))
	}
	// A broken or failing feed keeps the last good catalog, and is asked again sooner.
	now, answer = now.Add(refreshEvery), `{"schema":1,"models":[]}`
	sync(feed, address)
	now, status = now.Add(retryEvery), http.StatusInternalServerError
	sync(feed, address)
	if calls.Load() != 3 || !next(&current) {
		t.Fatalf("%d requests; last good kept: %v", calls.Load(), next(&current))
	}
	// So does a restart while the feed fails, for that address only.
	var restarted Current
	sync(open(&restarted), address)
	if !next(&restarted) {
		t.Fatal("a restart lost the last good catalog")
	}
	var other Current
	sync(open(&other), server.URL+"/other.json")
	if next(&other) {
		t.Fatal("another address got this one's catalog")
	}
	// What an older release saved never goes over a newer release's catalog.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, bytes.Replace(data, []byte(builtinDigest), []byte("older"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	var upgraded Current
	sync(open(&upgraded), address)
	if upgraded.Get() != Builtin() {
		t.Fatal("an older release's feed went over a newer built-in catalog")
	}
	// A redirect is an address nobody approved.
	answer, status = newModel, http.StatusOK
	var moved Current
	before := calls.Load()
	sync(open(&moved), server.URL+"/moved")
	if next(&moved) || calls.Load() != before+1 {
		t.Fatal("followed a redirect")
	}
	// Turned off: back to the built-in catalog, at once.
	sync(feed, "")
	if current.Get() != Builtin() {
		t.Fatal("the feed's catalog outlived its extension")
	}
}

// Turning the extension off ends a fetch under way; what it was getting is
// neither used nor saved.
func TestWithdrawnApprovalEndsTheFetch(t *testing.T) {
	asked, gone := make(chan struct{}), make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(asked)
		<-r.Context().Done()
		close(gone)
	}))
	defer server.Close()
	var current Current
	var approved atomic.Value
	approved.Store(server.URL + "/models.json")
	path := filepath.Join(t.TempDir(), "model-catalog.json")
	feed := &Feed{Current: &current, Path: path, Address: func() string { return approved.Load().(string) }, Client: server.Client()}
	done := make(chan struct{})
	go func() { defer close(done); feed.Sync(context.Background()) }()
	<-asked
	approved.Store("")
	for name, ch := range map[string]chan struct{}{"the request": gone, "Sync": done} {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s went on without approval", name)
		}
	}
	if current.Get() != Builtin() {
		t.Fatal("a withdrawn feed was used")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a withdrawn feed was saved: %v", err)
	}
}

// An answer that arrives as approval is withdrawn is dropped.
func TestAnAnswerAfterApprovalIsWithdrawnIsDropped(t *testing.T) {
	var approved atomic.Value
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		approved.Store("")
		_, _ = w.Write([]byte(newModel))
	}))
	defer server.Close()
	approved.Store(server.URL + "/models.json")
	var current Current
	path := filepath.Join(t.TempDir(), "model-catalog.json")
	(&Feed{Current: &current, Path: path, Address: func() string { return approved.Load().(string) }, Client: server.Client()}).Sync(context.Background())
	if _, err := os.Stat(path); current.Get() != Builtin() || !os.IsNotExist(err) {
		t.Fatalf("a withdrawn feed was used or saved: %v", err)
	}
}

// A body past the limit is refused however much of it is valid.
func TestAnOversizedFeedIsRefused(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(newModel + strings.Repeat(" ", MaxBytes)))
	}))
	defer server.Close()
	var current Current
	(&Feed{Current: &current, Path: filepath.Join(t.TempDir(), "c.json"), Address: func() string { return server.URL + "/models.json" }, Client: server.Client()}).Sync(context.Background())
	if current.Get() != Builtin() {
		t.Fatal("an oversized feed was used")
	}
}

func TestManualRefreshRespectsApprovalAndBypassesTimer(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = w.Write([]byte(newModel))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	address := ""
	feed := Feed{Current: &Current{}, Path: filepath.Join(t.TempDir(), "models.json"), Address: func() string { return address }, Client: server.Client()}
	ctx := context.Background()
	if !strings.Contains(feed.Refresh(ctx), "No web") || calls.Load() != 0 {
		t.Fatal("unapproved sync")
	}
	address = server.URL + "/models.json"
	feed.Sync(ctx)
	if !strings.Contains(feed.Refresh(ctx), "unavailable") || calls.Load() != 2 || feed.Current.Get().Choices("claude")[0].Value != "claude-next-9" {
		t.Fatal("manual refresh did not preserve last good response")
	}
}

func TestOneShotCatalogOnlyOnExplicitRefresh(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected account data")
		}
		_, _ = w.Write([]byte(newModel))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "catalog.json")
	open := func() *Feed {
		return &Feed{Current: &Current{}, Path: path, Address: func() string { return "" }, ManualURL: server.URL + "/models.json", Client: server.Client()}
	}
	f := open()
	ctx := context.Background()
	f.Sync(ctx)
	if calls.Load() != 0 {
		t.Fatal("unexpected background request")
	}
	if status := f.Refresh(ctx); !strings.Contains(status, "updated") {
		t.Fatal(status)
	}
	f.Sync(ctx)
	restarted := open()
	restarted.Sync(ctx)
	if calls.Load() != 1 || !restarted.Current.Get().Has("claude", "claude-next-9") {
		t.Fatal("manual sync should survive restart without enabling polling")
	}
}
