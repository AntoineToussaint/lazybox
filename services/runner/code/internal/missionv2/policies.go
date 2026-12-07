package missionv2

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// MaxPolicyFiles bounds how many installed policy files are listed; the rest,
// by name, are ignored.
const MaxPolicyFiles = 64

// PolicyEntry is one policy a mission can pin: the built-in one or a file in
// the Runner's policies folder. A file that cannot be used is listed with
// Error and no digest, so the person sees why instead of losing it.
type PolicyEntry struct {
	File                          string // empty for the built-in policy
	Builtin                       bool
	ID, Name, Description, Digest string
	Version                       uint32
	Roles                         []string
	Content, Error                string
}

// ListPolicies returns the built-in policy followed by every *.json file in
// dir, sorted by name. The folder is read on every call, so an installed or
// edited file shows at the next list. A missing folder lists only the
// built-in policy. Only regular files count: links, subdirectories and
// hidden files are skipped.
func ListPolicies(dir string) ([]PolicyEntry, error) {
	out := []PolicyEntry{policyEntry("", DefaultPolicy)}
	out[0].Builtin = true
	if dir == "" {
		return out, nil
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".") // sorted by name
	if err != nil {
		return nil, err
	}
	listed := 0
	for _, entry := range entries {
		name := entry.Name()
		if listed == MaxPolicyFiles {
			break
		}
		if strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".json") {
			continue
		}
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		listed++
		raw, err := readPolicyFile(root, name, info)
		if err != nil {
			out = append(out, PolicyEntry{File: name, Error: err.Error()})
			continue
		}
		out = append(out, policyEntry(name, raw))
	}
	return out, nil
}

func policyEntry(file, raw string) PolicyEntry {
	m, pin, err := ParsePolicy(raw)
	if err != nil {
		return PolicyEntry{File: file, Error: err.Error()}
	}
	e := PolicyEntry{File: file, ID: m.ID, Name: m.Name, Description: m.Description, Digest: pin.Digest, Version: m.Version, Content: raw}
	for _, c := range m.Consultants {
		e.Roles = append(e.Roles, c.Role)
	}
	return e
}

func readPolicyFile(root *os.Root, name string, listed fs.FileInfo) (string, error) {
	if listed.Size() > 64<<10 {
		return "", errors.New("larger than 64 KiB")
	}
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, listed) {
		return "", errors.New("file changed while it was read")
	}
	data, err := io.ReadAll(io.LimitReader(f, 64<<10+1))
	if err != nil {
		return "", err
	}
	if len(data) > 64<<10 {
		return "", errors.New("larger than 64 KiB")
	}
	return string(data), nil
}

// ResolvePolicy returns the bytes of the listed policy with this digest; an
// empty digest selects the built-in policy. The caller pins these bytes, so a
// later edit of the file never changes a mission that pinned them.
func ResolvePolicy(dir, digest string) (string, error) {
	if digest == "" {
		return DefaultPolicy, nil
	}
	all, err := ListPolicies(dir)
	if err != nil {
		return "", err
	}
	for _, e := range all {
		if e.Error == "" && e.Digest == digest {
			return e.Content, nil
		}
	}
	return "", fmt.Errorf("mission policy %s is not installed (it may have been edited); choose a listed policy", digest)
}
