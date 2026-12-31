package power

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	githubRepository = regexp.MustCompile(`^(?:https://github\.com/)?([a-zA-Z0-9][a-zA-Z0-9-]{0,38})/([a-zA-Z0-9_.-]{1,100})/?$`)
	githubCommit     = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
	idSeparators     = regexp.MustCompile(`[^a-z0-9-]+`)
)

// InstallGithub takes a snapshot without cloning, building or using the owner's
// GitHub account. Only GitHub's archive service can receive this request.
func (e *Extensions) InstallGithub(ctx context.Context, repository, commit, directory string) (string, ExtensionsSnapshot, error) {
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return e.installGithub(ctx, client, repository, commit, directory)
}

func (e *Extensions) installGithub(ctx context.Context, client *http.Client, repository, commit, directory string) (string, ExtensionsSnapshot, error) {
	parts := githubRepository.FindStringSubmatch(strings.TrimSpace(repository))
	if parts == nil {
		return "", ExtensionsSnapshot{}, refuse("enter a public GitHub repository as https://github.com/owner/repo or owner/repo")
	}
	owner, repo := parts[1], strings.TrimSuffix(parts[2], ".git")
	if strings.Trim(repo, ".") == "" {
		return "", ExtensionsSnapshot{}, refuse("enter a GitHub repository name")
	}
	if commit == "" {
		commit = "HEAD"
	} else if !githubCommit.MatchString(commit) {
		return "", ExtensionsSnapshot{}, refuse("use a full 40-character commit SHA or leave it blank")
	}
	prefix := ""
	name := owner + "-" + repo
	if directory != "" {
		if !fs.ValidPath(directory) || hiddenPath(directory) || strings.ContainsAny(directory, "\\:") {
			return "", ExtensionsSnapshot{}, refuse("choose a relative extension directory inside the repository")
		}
		prefix = directory + "/"
		name += "-" + path.Base(directory)
	}
	id := "gh-" + idSeparators.ReplaceAllString(strings.ToLower(name), "-")
	if len(id) > 48 {
		digest := sha256.Sum256([]byte(id))
		id = fmt.Sprintf("%s-%x", id[:35], digest[:6])
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://codeload.github.com/"+owner+"/"+repo+"/tar.gz/"+commit, nil)
	if err != nil {
		return "", ExtensionsSnapshot{}, err
	}
	res, err := client.Do(req)
	if err != nil {
		return "", ExtensionsSnapshot{}, refuse("cannot download the public GitHub archive: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", ExtensionsSnapshot{}, refuse("GitHub returned HTTP %d. Check the public repository and commit", res.StatusCode)
	}
	if err = os.MkdirAll(e.dir, 0700); err != nil {
		return "", ExtensionsSnapshot{}, err
	}
	stage, err := os.MkdirTemp(e.dir, ".github-")
	if err != nil {
		return "", ExtensionsSnapshot{}, err
	}
	defer os.RemoveAll(stage)
	folder := filepath.Join(stage, id)
	if err = os.Mkdir(folder, 0700); err != nil {
		return "", ExtensionsSnapshot{}, err
	}
	if err = unpackGithub(folder, prefix, res.Body); err != nil {
		return "", ExtensionsSnapshot{}, refuse("cannot install GitHub extension: %v", err)
	}
	if info := InspectExtension(folder); info.State != ExtensionNew {
		return "", ExtensionsSnapshot{}, refuse("check the extension directory: %s", firstProblem(info))
	}
	// Serialize publication with catalog discovery. Never reuse a prior approval.
	e.mu.Lock()
	defer e.mu.Unlock()
	snap, _ := e.reloadLocked()
	if len(snap.Extensions) >= maxExtensions {
		return "", snap, refuse("the extension catalog is full")
	}
	target := filepath.Join(e.dir, id)
	if _, ok := e.approvals[id]; ok {
		return "", snap, refuse("%s already has saved permissions", id)
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		return "", snap, refuse("%s already exists or is inaccessible", id)
	}
	if err = ctx.Err(); err != nil {
		return "", snap, err
	}
	if err = os.Rename(folder, target); err != nil {
		return "", snap, err
	}
	snap, _ = e.reloadLocked()
	return id, snap, nil
}

// Bound the whole archive, including skipped repository files, separately
// from the existing extension limits. GitHub adds one enclosing directory.
func unpackGithub(folder, prefix string, body io.Reader) error {
	gz, err := gzip.NewReader(io.LimitReader(body, 32<<20))
	if err != nil {
		return err
	}
	defer gz.Close()
	expanded := &io.LimitedReader{R: gz, N: 64 << 20}
	tr := tar.NewReader(expanded)
	files, total := 0, int64(0)
	root := ""
	for {
		h, err := tr.Next()
		if expanded.N == 0 {
			return refuse("repository archive exceeds 64 MiB expanded")
		}
		if err == io.EOF {
			if _, err = io.Copy(io.Discard, expanded); err != nil {
				return err
			}
			if expanded.N == 0 {
				return refuse("repository archive exceeds 64 MiB expanded")
			}
			return nil
		}
		if err != nil {
			return err
		}
		// Git archives can start with a global PAX commit comment.
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		top, rel, ok := strings.Cut(h.Name, "/")
		if !ok || !fs.ValidPath(strings.TrimSuffix(h.Name, "/")) || strings.ContainsAny(h.Name, "\\:") || top == "." || root != "" && top != root {
			return refuse("invalid repository archive path")
		}
		root = top
		if h.Typeflag == tar.TypeDir || !strings.HasPrefix(rel, prefix) {
			continue
		}
		rel = strings.TrimPrefix(rel, prefix)
		if !fs.ValidPath(rel) || rel == "." || h.Typeflag != tar.TypeReg {
			return refuse("only regular extension files are supported")
		}
		if hiddenPath(rel) {
			continue
		}
		files++
		total += h.Size
		if files > maxExtensionFiles || h.Size > maxExtensionFileBytes || total > maxExtensionBytes {
			return refuse("extension exceeds its file count or size limit")
		}
		dest := filepath.Join(folder, filepath.FromSlash(rel))
		if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
}
