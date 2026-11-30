package runner

import (
	"path/filepath"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/modelcatalog"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/telemetry"
)

// The model catalog (EXTENSIONS.md, "Model catalog"): the models /model names
// and their prices. The built-in one stands until an enabled extension names
// a feed; turning that extension off goes back to it.

// modelCatalogPoll is how often the Runner looks whether an extension names a
// feed. The feed itself is asked far less often (modelcatalog.Feed).
const modelCatalogPoll = 2 * time.Second

// modelCatalogFeed is the address the first such extension, by id, names; ""
// for none.
func (b *Bench) modelCatalogFeed() string {
	if b.power.Extensions == nil {
		return ""
	}
	for _, e := range b.power.Extensions.Snapshot().Extensions {
		if address := e.ModelCatalog(); address != "" {
			return address
		}
	}
	return ""
}

func (b *Bench) watchModelCatalog() {
	feed := &modelcatalog.Feed{Current: &b.Models, Path: filepath.Join(b.Config.State, "model-catalog.json"), Address: b.modelCatalogFeed}
	// What is saved is in use before anything resolves a name or prices usage.
	feed.Follow()
	b.watchers.Add(1)
	go func() {
		defer b.watchers.Done()
		ticker := time.NewTicker(modelCatalogPoll)
		defer ticker.Stop()
		for {
			feed.Sync(b.ctx)
			select {
			case <-b.ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// basePrices are the rates the person's own override: the catalog's, then the
// Runner configuration's.
func (b *Bench) basePrices() telemetry.RateCard {
	rates := telemetry.CatalogRates(b.Models.Get())
	for model, rate := range b.Config.MeterPrices {
		rates[model] = rate
	}
	return rates
}
