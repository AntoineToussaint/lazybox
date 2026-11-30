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
	"time"
)

// How often a feed is asked again, after it answered and after it did not.
const (
	refreshEvery = 6 * time.Hour
	retryEvery   = 15 * time.Minute
)

// Feed keeps Current on the catalog at the address an approved extension
// names. The last catalog that address gave is saved, so a restart offline
// keeps it. One goroutine calls Sync.
type Feed struct {
	Current *Current
	// Path is where the last good catalog is kept.
	Path   string
	Client *http.Client
	Now    func() time.Time

	url    string
	next   time.Time
	failed string
}

// saved is the last good catalog, with the address it came from: another
// address never gets it.
type saved struct {
	URL     string          `json:"url"`
	Catalog json.RawMessage `json:"catalog"`
}

// Sync follows address, "" for none. It asks the network only when the
// address changed or a check is due, sends nothing about the person, and
// keeps the last good catalog when the feed fails.
func (f *Feed) Sync(ctx context.Context, address string) {
	now := time.Now
	if f.Now != nil {
		now = f.Now
	}
	if address != f.url {
		f.url, f.next, f.failed = address, time.Time{}, ""
		f.Current.Set(nil)
		if address != "" {
			f.Current.Set(f.load(address))
		}
	}
	if address == "" || now().Before(f.next) {
		return
	}
	data, catalog, err := f.fetch(ctx, address)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		f.next = now().Add(retryEvery)
		if f.failed != err.Error() {
			log.Printf("model catalog: %v; the last good one stays in use", err)
		}
		f.failed = err.Error()
		return
	}
	f.next, f.failed = now().Add(refreshEvery), ""
	f.Current.Set(catalog)
	if err = f.save(address, data); err != nil {
		log.Printf("model catalog: not saved, a restart fetches it again: %v", err)
	}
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
	if json.Unmarshal(data, &last) != nil || last.URL != address {
		return nil
	}
	catalog, err := Parse(last.Catalog)
	if err != nil {
		return nil
	}
	return catalog
}

func (f *Feed) save(address string, catalog []byte) error {
	data, err := json.Marshal(saved{URL: address, Catalog: catalog})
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
