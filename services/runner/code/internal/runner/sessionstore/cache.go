package sessionstore

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
)

// recordCache keeps the bodies Get and Successor last read, with the
// generation they were read at. A write invalidates by moving a generation
// on: the conversation's own for a write that names it (Amend, SaveState),
// every one for the rest (a new attempt, a title, a mark, a deletion). A body
// read before a write committed carries the generation from before it, so it
// is never served after. Bodies are kept as bytes and decoded on each read:
// callers get a Record of their own, never one another reader shares.
type recordCache struct {
	mu      sync.Mutex
	all     uint64
	byConv  map[string]uint64
	entries map[string]cachedRecord
	// queries counts reads that went to the database (tests).
	queries uint64
}

type cachedRecord struct {
	all, conv    uint64
	conversation string
	body         []byte
	missing      bool
}

// maxCachedRecords bounds the cache: past it, it starts afresh.
const maxCachedRecords = 4096

func (c *recordCache) generation(conversation string) uint64 { return c.byConv[conversation] }

// read serves key from the cache while no write touched what it was read
// from, else runs query and keeps its answer.
func (c *recordCache) read(ctx context.Context, key string, query func() *sql.Row) (Record, error) {
	c.mu.Lock()
	if e, ok := c.entries[key]; ok && e.all == c.all && e.conv == c.generation(e.conversation) {
		c.mu.Unlock()
		if e.missing {
			return Record{}, os.ErrNotExist
		}
		return unmarshal(e.body)
	}
	// Generations before the read: a write after it makes this answer stale.
	all, byConv := c.all, c.byConv
	c.queries++
	c.mu.Unlock()
	body, err := scan(query())
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return Record{}, err
	}
	var r Record
	if !missing {
		if r, err = unmarshal(body); err != nil {
			return Record{}, err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// A missing record has no conversation: only a new or moved attempt
	// (changedAll) can make it exist, so it is valid until one.
	entry := cachedRecord{all: all, conversation: r.ConversationID, body: body, missing: missing}
	if !missing {
		entry.conv = byConv[r.ConversationID]
	}
	if c.all == all && (missing || c.generation(r.ConversationID) == entry.conv) {
		if c.entries == nil || len(c.entries) >= maxCachedRecords {
			c.entries = map[string]cachedRecord{}
		}
		c.entries[key] = entry
	}
	if missing {
		return Record{}, os.ErrNotExist
	}
	return r, nil
}

// changed invalidates what was read from conversation's records.
func (c *recordCache) changed(conversation string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := make(map[string]uint64, len(c.byConv)+1)
	for k, v := range c.byConv {
		next[k] = v
	}
	next[conversation]++
	c.byConv = next
}

// changedAll invalidates everything read.
func (c *recordCache) changedAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.all++
}
