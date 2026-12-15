package power

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed preview.html
var previewHTML string

// PreviewExtension serves an isolated sample inbox. The content handler uses
// the real SDK and sandbox. This one session has no Runner, bearer or hosts.
func PreviewExtension(folder, panel string) (string, func(), error) {
	info := InspectExtension(folder)
	if info.State == ExtensionBroken {
		return "", nil, errors.New(firstProblem(info))
	}
	var entry string
	for _, p := range info.Manifest.Panels {
		if panel == "" || p.ID == panel {
			entry = p.Entry
			break
		}
	}
	if entry == "" {
		return "", nil, fmt.Errorf("no matching panel in %s", info.ID)
	}
	page, err := template.New("preview").Parse(previewHTML)
	if err != nil {
		return "", nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	host := ln.Addr().String()
	origin := "http://" + host
	token := randomToken(24)
	path := "/preview/" + token
	base := origin + "/x/" + token + "/"
	ext := &Extensions{dir: filepath.Dir(folder), sessions: map[string]*ExtensionSession{token: {Extension: info.ID, Base: base}}}
	content := &contentServer{ext: ext, host: host, origin: origin}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || r.Host != host {
			content.ServeHTTP(w, r)
			return
		}
		nonce := randomToken(24)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-src "+base+"; frame-ancestors 'none'; script-src 'nonce-"+nonce+"'; style-src 'nonce-"+nonce+"'; base-uri 'none'; form-action 'none'")
		_ = page.Execute(w, struct {
			Name, URL, Nonce string
			Attention        bool
		}{info.Manifest.Name, base + (&url.URL{Path: entry}).EscapedPath(), nonce, HasGrant(info.Manifest.Grants, GrantReadAttention)})
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second}
	go func() { _ = server.Serve(ln) }()
	return origin + path, func() { _ = server.Close() }, nil
}

// PackExtension writes a validated installable folder, without dotfiles,
// development dependencies, symlinks or private Runner state.
func PackExtension(folder string, out io.Writer) error {
	info := InspectExtension(folder)
	if info.State == ExtensionBroken {
		return errors.New(firstProblem(info))
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer root.Close()
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	var total int64
	count := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() || strings.Contains(name, "\\") {
			return fmt.Errorf("cannot package %s", name)
		}
		if name != ExtensionManifestName && name != "lazybox.d.ts" && servedTypes[strings.ToLower(filepath.Ext(name))] == "" {
			return fmt.Errorf("unsupported extension asset %s", name)
		}
		count++
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		w, err := archive.Create(info.ID + "/" + name)
		if err != nil {
			return err
		}
		n, err := io.Copy(w, io.LimitReader(f, maxExtensionFileBytes+1))
		total += n
		if n > maxExtensionFileBytes || total > maxExtensionBytes || count > maxExtensionFiles {
			return errors.New("extension exceeds the file limits")
		}
		return err
	})
	if err != nil {
		return err
	}
	if err = archive.Close(); err != nil {
		return err
	}
	_, err = buf.WriteTo(out)
	return err
}
