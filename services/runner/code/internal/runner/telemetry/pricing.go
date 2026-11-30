package telemetry

import (
	"math"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/modelcatalog"
)

// Rates are nanodollars/token (USD/million tokens * 1000), exact integers.
// Cards are exact model matches. Never guess a new model from a familiar prefix.
type Rate struct {
	Version      string `json:"version"`
	Input        int64  `json:"input"`
	Output       int64  `json:"output"`
	CacheRead    int64  `json:"cacheRead"`
	CacheWrite5m int64  `json:"cacheWrite5m"`
	CacheWrite1h int64  `json:"cacheWrite1h"`
	MaxInput     int64  `json:"maxInput,omitempty"`
	longContext  bool
}
type RateCard map[string]Rate

// DefaultRates are the built-in catalog's prices.
func DefaultRates() RateCard { return CatalogRates(modelcatalog.Builtin()) }

// CatalogRates are catalog's prices, by exact provider and model.
func CatalogRates(catalog *modelcatalog.Catalog) RateCard {
	c := RateCard{}
	for _, m := range catalog.Models {
		if p := m.Price; p != nil {
			c[m.Provider+"/"+m.ID] = Rate{Version: p.Version, Input: p.Input, Output: p.Output, CacheRead: p.CacheRead, CacheWrite5m: p.CacheWrite5m, CacheWrite1h: p.CacheWrite1h, MaxInput: p.MaxInput, longContext: p.LongContext}
		}
	}
	return c
}
func (c RateCard) Price(r Record) Record {
	r.Nanos = nil
	r.Costs = nil
	r.PriceVersion = ""
	if r.Reason != "" {
		return r
	}
	rate, ok := c[r.Scope.Provider+"/"+r.Model]
	if !ok {
		r.Reason = "No exact model price"
		return r
	}
	if rate.Version == "" || rate.Input <= 0 || rate.Output <= 0 {
		r.Reason = "Incomplete rate card"
		return r
	}
	if r.Status != "complete" || r.Tokens.Input == nil || r.Tokens.Output == nil || r.Tokens.CacheRead == nil || r.Tokens.CacheWrite5m == nil || r.Tokens.CacheWrite1h == nil {
		r.Reason = "Incomplete usage"
		return r
	}
	if r.Tier != "" && r.Tier != "default" && r.Tier != "standard" {
		r.Reason = "Unpriced service tier"
		return r
	}
	if rate.MaxInput > 0 && *r.Tokens.Input+*r.Tokens.CacheRead+*r.Tokens.CacheWrite5m+*r.Tokens.CacheWrite1h > rate.MaxInput {
		if !rate.longContext {
			r.Reason = "Long-context price requires an explicit rate"
			return r
		}
		rate.Input *= 2
		rate.CacheRead *= 2
		rate.CacheWrite5m *= 2
		rate.CacheWrite1h *= 2
		rate.Output = rate.Output * 3 / 2
		rate.Version += "-long-context"
	}
	var total int64
	var costs Costs
	for _, part := range []struct {
		tokens, rate int64
		cost         **int64
	}{{*r.Tokens.Input, rate.Input, &costs.Input}, {*r.Tokens.Output, rate.Output, &costs.Output}, {*r.Tokens.CacheRead, rate.CacheRead, &costs.CacheRead}, {*r.Tokens.CacheWrite5m, rate.CacheWrite5m, &costs.CacheWrite5m}, {*r.Tokens.CacheWrite1h, rate.CacheWrite1h, &costs.CacheWrite1h}} {
		if part.rate < 0 || part.tokens < 0 || (part.tokens > 0 && part.rate > (math.MaxInt64-total)/part.tokens) {
			r.Reason = "Invalid or overflowing price"
			return r
		}
		*part.cost = number(part.tokens * part.rate)
		total += part.tokens * part.rate
	}
	r.Nanos = number(total)
	r.Costs = &costs
	r.PriceVersion = rate.Version
	return r
}
