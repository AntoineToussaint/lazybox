package diskcleanup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

func revision(st unix.Stat_t) string {
	return fmt.Sprintf("%d:%d:%d:%d", st.Dev, st.Ino, st.Ctim.Sec, st.Ctim.Nsec)
}

// Resolve each component relative to its open parent. Never follow a link,
// including when a directory is swapped between listing and opening it.
func child(parent *os.File, name string, st unix.Stat_t, owned bool) (*os.File, unix.Stat_t, error) {
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_DIRECTORY|unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, st, err
	}
	var next unix.Stat_t
	err = unix.Fstat(fd, &next)
	if err == nil && (next.Dev != st.Dev || owned && next.Uid != uint32(os.Geteuid())) {
		err = errors.New("mounted or differently owned directory")
	}
	if err != nil {
		unix.Close(fd)
		return nil, st, err
	}
	return os.NewFile(uintptr(fd), name), next, nil
}

func openDirectory(home, path string, owned bool) (*os.File, unix.Stat_t, error) {
	var st unix.Stat_t
	rel, err := filepath.Rel(home, path)
	if err != nil || !filepath.IsLocal(rel) || !filepath.IsAbs(home) || filepath.Clean(home) == "/" {
		return nil, st, errors.New("invalid home directory")
	}
	dir, err := os.Open(home)
	if err != nil {
		return nil, st, err
	}
	if err = unix.Fstat(int(dir.Fd()), &st); err != nil {
		dir.Close()
		return nil, st, err
	}
	if rel != "." {
		for _, name := range strings.Split(rel, "/") {
			parent := dir
			dir, st, err = child(parent, name, st, owned)
			parent.Close()
			if err != nil {
				return nil, st, err
			}
		}
	}
	return dir, st, nil
}

// Work in bounded batches, never materializing an entire cache in memory.
// Unlinkat removes links themselves. It cannot recurse through their targets.
func walk(ctx context.Context, dir *os.File, st unix.Stat_t, clear bool) (int64, error) {
	var size int64
	for {
		if ctx.Err() != nil {
			return size, ctx.Err()
		}
		names, err := dir.Readdirnames(256)
		if err == io.EOF {
			return size, nil
		}
		if err != nil {
			return size, err
		}
		for _, name := range names {
			if ctx.Err() != nil {
				return size, ctx.Err()
			}
			var info unix.Stat_t
			fd := int(dir.Fd())
			if err := unix.Fstatat(fd, name, &info, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return size, err
			}
			if info.Dev != st.Dev {
				return size, errors.New("nested mount skipped")
			}
			flags := 0
			if info.Mode&unix.S_IFMT == unix.S_IFDIR {
				sub, next, err := child(dir, name, st, clear)
				if err != nil {
					return size, err
				}
				n, err := walk(ctx, sub, next, clear)
				sub.Close()
				if err != nil {
					return size, err
				}
				size += n
				flags = unix.AT_REMOVEDIR
			}
			size += info.Blocks * 512
			if clear {
				if ctx.Err() != nil {
					return size, ctx.Err()
				}
				if err := unix.Unlinkat(fd, name, flags); err != nil {
					return size, err
				}
			}
		}
	}
}

// Explore emits read-only rows with no cache keys or revisions.
func Explore(ctx context.Context, home, dir string) ([]Candidate, error) {
	if dir != "" && (!filepath.IsLocal(dir) || filepath.Clean(dir) != dir) {
		return nil, errors.New("invalid directory")
	}
	parent, st, err := openDirectory(home, filepath.Join(home, dir), false)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	entries, err := parent.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var rows []Candidate
	var warning error
	for _, entry := range entries {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		sub, next, err := child(parent, name, st, false)
		var size int64
		if err == nil {
			size, err = walk(ctx, sub, next, false)
			sub.Close()
		}
		if err != nil {
			warning = errors.New("Some folders could not be measured. Sizes may be low.")
		}
		rows = append(rows, Candidate{Label: name, Path: filepath.Join(dir, name), Bytes: &size})
	}
	sort.Slice(rows, func(i, j int) bool { return *rows[i].Bytes > *rows[j].Bytes })
	if len(rows) > 200 {
		rows = rows[:200]
	}
	return rows, warning
}
