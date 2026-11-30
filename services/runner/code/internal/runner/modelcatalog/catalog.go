// Package modelcatalog is the list of models Lazybox names and prices
// (EXTENSIONS.md, "Model catalog"). models.json is built in, as the fallback
// that works offline; the same file on the main branch is the feed the
// bundled Model catalog extension names, so a new model reaches a Runner
// without a Lazybox release. A catalog is data: it names, describes and
// prices models. It never chooses one, and runs nothing.
package modelcatalog

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Schema is the catalog format this Runner reads. A field added later is
// ignored by older Runners; a change they would misread takes a new number.
const Schema = 1

// Limits of a catalog.
const (
	MaxBytes  = 256 << 10
	maxModels = 256
	// maxListed is per provider, as every other model listing is bounded.
	maxListed = 64
	maxAmount = 1_000_000_000
)

// Price is nanodollars per token (USD per million tokens * 1000).
type Price struct {
	Version      string `json:"version"`
	Input        int64  `json:"input"`
	Output       int64  `json:"output"`
	CacheRead    int64  `json:"cacheRead"`
	CacheWrite5m int64  `json:"cacheWrite5m"`
	CacheWrite1h int64  `json:"cacheWrite1h"`
	MaxInput     int64  `json:"maxInput,omitempty"`
	// LongContext: the published long-context rates apply above MaxInput.
	LongContext bool `json:"longContext,omitempty"`
}

// Model is one model by its exact id. One without a name is priced only: the
// picker does not list it.
type Model struct {
	Provider    string   `json:"provider"`
	ID          string   `json:"id"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Efforts     []string `json:"effortLevels,omitempty"`
	Price       *Price   `json:"price,omitempty"`
}

// Catalog is a checked catalog. It is never changed once parsed.
type Catalog struct {
	Schema int     `json:"schema"`
	Models []Model `json:"models"`
}

//go:embed models.json
var builtin []byte

var parsed = func() *Catalog {
	c, err := Parse(builtin)
	if err != nil {
		panic("built-in model catalog: " + err.Error())
	}
	return c
}()

// Builtin is the catalog this build ships.
func Builtin() *Catalog { return parsed }

// Parse reads a catalog. Any mistake refuses the whole of it, so a price or a
// name is never half-read.
func Parse(data []byte) (*Catalog, error) {
	if len(data) > MaxBytes {
		return nil, fmt.Errorf("the catalog exceeds %d KiB", MaxBytes>>10)
	}
	var c Catalog
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("the catalog is not valid JSON: %w", err)
	}
	if c.Schema != Schema {
		return nil, fmt.Errorf("the catalog has schema %d; this Lazybox reads %d", c.Schema, Schema)
	}
	if len(c.Models) == 0 || len(c.Models) > maxModels {
		return nil, fmt.Errorf("a catalog names 1 to %d models", maxModels)
	}
	seen, listed := map[string]bool{}, map[string]int{}
	for i, m := range c.Models {
		if err := m.check(); err != nil {
			return nil, fmt.Errorf("models[%d]: %w", i, err)
		}
		key := m.Provider + "/" + m.ID
		if seen[key] {
			return nil, fmt.Errorf("models[%d]: %s is listed twice", i, key)
		}
		seen[key] = true
		if m.Name != "" {
			if listed[m.Provider]++; listed[m.Provider] > maxListed {
				return nil, fmt.Errorf("at most %d listed models for %s", maxListed, m.Provider)
			}
		}
	}
	return &c, nil
}

func (m Model) check() error {
	if m.Provider != "claude" && m.Provider != "codex" {
		return fmt.Errorf("unknown provider %q", m.Provider)
	}
	if err := agent.ValidModel(m.ID); err != nil {
		return err
	}
	if len(m.ID) > 128 {
		return errors.New("a model id is at most 128 bytes")
	}
	for _, r := range m.ID {
		if r == '/' {
			return errors.New("a model id has no slash")
		}
	}
	if !line(m.Name, 80) || !line(m.Description, 300) {
		return errors.New("a name (80 bytes) and a description (300) are one line of text")
	}
	if len(m.Efforts) > 8 {
		return errors.New("at most 8 effort levels")
	}
	for _, e := range m.Efforts {
		if e == "" {
			return errors.New("an effort level is empty")
		}
		if err := agent.ValidEffort(m.Provider, e); err != nil {
			return err
		}
	}
	if m.Name == "" && m.Price == nil {
		return errors.New("a model needs a name, a price or both")
	}
	if p := m.Price; p != nil {
		if p.Version == "" || !line(p.Version, 128) || p.Input <= 0 || p.Output <= 0 {
			return errors.New("a price needs a version and positive input and output")
		}
		for _, v := range []int64{p.Input, p.Output, p.CacheRead, p.CacheWrite5m, p.CacheWrite1h, p.MaxInput} {
			if v < 0 || v > maxAmount {
				return errors.New("a price is out of range")
			}
		}
		if p.LongContext && p.MaxInput == 0 {
			return errors.New("long-context rates need maxInput")
		}
	}
	return nil
}

// line is one line of printable text of at most limit bytes; empty is fine.
func line(s string, limit int) bool {
	if len(s) > limit || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// Choices are provider's listed models, in the catalog's order: a new slice.
func (c *Catalog) Choices(provider string) []agent.ModelChoice {
	var out []agent.ModelChoice
	for _, m := range c.Models {
		if m.Provider == provider && m.Name != "" {
			out = append(out, agent.ModelChoice{Value: m.ID, DisplayName: m.Name, Description: m.Description, EffortLevels: append([]string(nil), m.Efforts...)})
		}
	}
	return out
}

// Current holds the catalog in use: the feed's while an extension provides
// one, else the built-in. Its zero value is the built-in one.
type Current struct{ value atomic.Pointer[Catalog] }

// Get is the catalog in use, never nil.
func (c *Current) Get() *Catalog {
	if v := c.value.Load(); v != nil {
		return v
	}
	return Builtin()
}

// Set uses catalog over the built-in one; nil goes back to the built-in one.
func (c *Current) Set(catalog *Catalog) {
	if catalog != nil {
		catalog = over(Builtin(), catalog)
	}
	c.value.Store(catalog)
}

// over is feed with what it leaves out of base. A provider feed lists any
// model for is listed as feed lists it (a retired model goes away); another
// keeps base's list. A price feed does not give keeps base's, so recorded
// usage stays priced.
func over(base, feed *Catalog) *Catalog {
	out := &Catalog{Schema: feed.Schema, Models: append([]Model(nil), feed.Models...)}
	at, lists := map[string]int{}, map[string]bool{}
	for i, m := range out.Models {
		at[m.Provider+"/"+m.ID] = i
		lists[m.Provider] = lists[m.Provider] || m.Name != ""
	}
	for _, m := range base.Models {
		if lists[m.Provider] {
			m.Name, m.Description, m.Efforts = "", "", nil
		}
		if i, ok := at[m.Provider+"/"+m.ID]; !ok {
			if m.Name != "" || m.Price != nil {
				out.Models = append(out.Models, m)
			}
		} else {
			if out.Models[i].Price == nil {
				out.Models[i].Price = m.Price
			}
			if out.Models[i].Name == "" {
				out.Models[i].Name, out.Models[i].Description, out.Models[i].Efforts = m.Name, m.Description, m.Efforts
			}
		}
	}
	return out
}
