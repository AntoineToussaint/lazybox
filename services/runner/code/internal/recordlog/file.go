// Package recordlog stores typed records as newline-delimited JSON. Callers serialize access.
package recordlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
)

// File is one append-only JSONL log: one event per line, written and fsynced
// before an append returns. A line without its newline was never
// acknowledged (the Runner stopped mid-write); opening truncates it.
type File[T any] struct {
	path string
	f    *os.File
	size int64
	// limit bounds the file; an append past it is refused.
	limit int64
	// broken is set when a failed append could not be undone: bytes past
	// size may be on disk, so nothing more is written until a rewrite
	// replaces the file.
	broken error
	// unsyncedDir is the directory to sync before acknowledging another
	// record, after creating the log or replacing it during compaction.
	unsyncedDir string
}

// Open reads every complete event of a log and leaves it open for appending.
func Open[T any](path string, limit int64) (*File[T], []T, error) {
	return open[T](path, limit, false)
}

// Read opens existing history without repairing or creating any file.
func Read[T any](path string) ([]T, error) {
	f, rows, err := open[T](path, 0, true)
	if err != nil {
		return nil, err
	}
	return rows, f.Close()
}
func open[T any](path string, limit int64, readOnly bool) (*File[T], []T, error) {
	flags := os.O_CREATE | os.O_RDWR
	if readOnly {
		flags = os.O_RDONLY
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return nil, nil, err
	}
	var events []T
	reader := bufio.NewReaderSize(f, 64<<10)
	var size int64
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			// A torn last line: never acknowledged, so it is not an event.
			if len(line) > 0 && !readOnly {
				if err := f.Truncate(size); err != nil {
					f.Close()
					return nil, nil, err
				}
			}
			break
		}
		if err != nil {
			f.Close()
			return nil, nil, err
		}
		var e T
		if err := json.Unmarshal(bytes.TrimSpace(line), &e); err != nil {
			f.Close()
			return nil, nil, fmt.Errorf("corrupt event at byte %d of %s: %w", size, path, err)
		}
		events = append(events, e)
		size += int64(len(line))
	}
	log := &File[T]{path: path, f: f, size: size, limit: limit}
	if size == 0 {
		// The directory entry may be new. Make its name durable before
		// acknowledging the first record written to it.
		log.unsyncedDir = filepath.Dir(path)
	}
	return log, events, nil
}

// ErrFull: the log reached its bound.
var ErrFull = errors.New("the log is full")

// Append writes the records in one write and fsync. A crash can preserve a prefix
// of a batch. Store a decision and its intent together in a single record.
func (l *File[T]) Append(records ...T) error {
	if l.broken != nil {
		return l.broken
	}
	if l.unsyncedDir != "" {
		if err := atomicfile.SyncDir(l.unsyncedDir); err != nil {
			return fmt.Errorf("the log's directory entry is not durable yet: %w", err)
		}
		l.unsyncedDir = ""
	}
	var buffer bytes.Buffer
	for _, e := range records {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		buffer.Write(line)
		buffer.WriteByte('\n')
	}
	if l.limit > 0 && l.size+int64(buffer.Len()) > l.limit {
		return ErrFull
	}
	n, err := l.f.WriteAt(buffer.Bytes(), l.size)
	if err == nil && n != buffer.Len() {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = l.f.Sync()
	}
	if err != nil {
		// Cut what may have reached the disk, so a later append cannot
		// complete a torn line into an event nobody acknowledged.
		if truncErr := l.f.Truncate(l.size); truncErr != nil {
			l.broken = fmt.Errorf("the log could not be repaired after a failed write, so nothing more is written to it: %w", errors.Join(err, truncErr))
			return l.broken
		}
		return err
	}
	l.size += int64(n)
	return nil
}

// Rewrite replaces the log with the supplied records.
func (l *File[T]) Rewrite(records []T) error {
	path := l.path
	tmp := path + ".tmp"
	var buffer bytes.Buffer
	for _, e := range records {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		buffer.Write(line)
		buffer.WriteByte('\n')
	}
	if err := os.WriteFile(tmp, buffer.Bytes(), 0o600); err != nil {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err = f.Sync(); err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		f.Close()
		return err
	}
	// The new file is the log now, so the rewrite has happened and its caller
	// keeps its result; only the rename's durability may still be owed, and
	// the next append pays it before acknowledging anything.
	_ = l.f.Close()
	l.f, l.size, l.broken, l.unsyncedDir = f, int64(buffer.Len()), nil, ""
	if err = atomicfile.SyncDir(filepath.Dir(path)); err != nil {
		l.unsyncedDir = filepath.Dir(path)
	}
	return nil
}

func (l *File[T]) Close() error { return l.f.Close() }

// Size returns the length of the complete records in bytes.
func (l *File[T]) Size() int64 { return l.size }
