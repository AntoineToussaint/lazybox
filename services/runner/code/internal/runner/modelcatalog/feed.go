package modelcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// How often a feed is asked again, after it answered and after it did not.
const (
	refreshEvery = 6 * time.Hour
	retryEvery   = 15 * time.Minute
)

// watchEvery is how often a fetch under way checks its address is still approved.
const watchEvery = 250 * time.Millisecond

// Feed keeps Current on the catalog at the address an approved extension
// names. The last catalog that address gave is saved, so a restart offline
// keeps it. Follow runs during initialization or under the sync lock.
type Feed struct {
	mu      sync.Mutex
	Current *Current
	// ManualURL is the first-party fallback for an explicit refresh only.
	ManualURL   string
	initialized bool
	// Path is where the last good catalog is kept.
	Path string
	// Address is the approved address now, "" for none.
	Address func() string
	Client  *http.Client
	Now     func() time.Time

	url     string
	next    time.Time
	failing bool
}

// saved is the last good catalog, with the address it came from (another
// address never gets it) and the built-in catalog it went over: a release
// with a newer one is not overridden by what an older release saved.
type saved struct {
	URL     string          `json:"url"`
	Builtin string          `json:"builtin"`
	Catalog json.RawMessage `json:"catalog"`
}

// Follow uses what is saved of the approved address, without the network: the
// last manual sync or the built-in catalog when no extension is enabled.
func (f *Feed) Follow() string {
	address := f.Address()
	if !f.initialized || address != f.url {
		f.initialized = true
		f.url, f.next, f.failing = address, time.Time{}, false
		key := address
		if key == "" && f.ManualURL != "" {
			key = "manual:" + f.ManualURL
		}
		f.Current.Set(f.load(key))
	}
	return address
}

// Sync follows the approved address and asks it again when a check is due. It
// sends nothing about the person, and keeps the last good catalog when the
// feed fails. An address no longer approved ends its fetch and is never used.
func (f *Feed) Sync(ctx context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sync(ctx)
}

// Refresh bypasses the timer and keeps the regular approval and retry rules.
func (f *Feed) Refresh(ctx context.Context) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Follow() == "" && f.ManualURL != "" {
		data, catalog, err := f.fetch(ctx, f.ManualURL)
		if f.Address() != "" {
			f.Follow()
			return "Catalog approval changed during sync."
		}
		if err != nil || ctx.Err() != nil {
			return "Lazybox web catalog unavailable. Kept the previous catalog."
		}
		f.Current.Set(catalog)
		if err = f.save("manual:"+f.ManualURL, data); err != nil {
			return "Lazybox web catalog updated for this run only."
		}
		return "Lazybox web catalog updated."
	}
	f.next = time.Time{}
	f.sync(ctx)
	switch {
	case ctx.Err() != nil:
		return "Catalog sync canceled."
	case f.url == "":
		return "No web catalog enabled. Allow a model catalog in Settings → Extensions."
	case f.failing:
		return "Web catalog unavailable. Kept the previous catalog."
	case f.next.IsZero():
		return "Catalog approval changed during sync."
	default:
		return "Web catalog updated."
	}
}

func (f *Feed) sync(ctx context.Context) {
	now := time.Now
	if f.Now != nil {
		now = f.Now
	}
	address := f.Follow()
	if address == "" || now().Before(f.next) {
		return
	}
	data, catalog, err := f.fetchApproved(ctx, address)
	if ctx.Err() != nil {
		return
	}
	if f.Address() != address {
		f.Follow()
		return
	}
	if err != nil {
		f.next = now().Add(retryEvery)
		if !f.failing {
			log.Printf("model catalog: %v; the last good one stays in use", err)
		}
		f.failing = true
		return
	}
	f.next, f.failing = now().Add(refreshEvery), false
	f.Current.Set(catalog)
	if err = f.save(address, data); err != nil {
		log.Printf("model catalog: not saved, a restart fetches it again: %v", err)
	}
}

// fetchApproved is fetch, ended as soon as address is no longer the approved one.
func (f *Feed) fetchApproved(ctx context.Context, address string) ([]byte, *Catalog, error) {
	ctx, cancel := context.WithCancel(ctx)
	var watch sync.WaitGroup
	watch.Add(1)
	go func() {
		defer watch.Done()
		ticker := time.NewTicker(watchEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if f.Address() != address {
					cancel()
					return
				}
			}
		}
	}()
	defer watch.Wait()
	defer cancel()
	return f.fetch(ctx, address)
}

func (f *Feed) fetch(ctx context.Context, address string) ([]byte, *Catalog, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := http.Client{}
	if f.Client != nil {
		client = *f.Client
	}
	// The person approved this address: a redirect would be another one.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("the feed redirects elsewhere") }
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("the feed at %s answered HTTP %d", host(address), resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return nil, nil, err
	}
	catalog, err := Parse(data)
	return data, catalog, err
}

func host(address string) string {
	if u, err := url.Parse(address); err == nil {
		return u.Host
	}
	return address
}

// load is the catalog saved from address, nil when there is none to use.
func (f *Feed) load(address string) *Catalog {
	if address == "" {
		return nil
	}
	file, err := os.Open(f.Path)
	if err != nil {
		return nil
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 2*MaxBytes))
	if err != nil {
		return nil
	}
	var last saved
	if json.Unmarshal(data, &last) != nil || last.URL != address || last.Builtin != builtinDigest {
		return nil
	}
	catalog, err := Parse(last.Catalog)
	if err != nil {
		return nil
	}
	return catalog
}

func (f *Feed) save(address string, catalog []byte) error {
	data, err := json.Marshal(saved{URL: address, Builtin: builtinDigest, Catalog: catalog})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.Path), ".model-catalog-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.Path)
}
