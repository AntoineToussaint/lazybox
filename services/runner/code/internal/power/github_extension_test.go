package power

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type archiveTransport func(*http.Request) (*http.Response, error)

func (fn archiveTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func githubFixture(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	if err := w.WriteHeader(&tar.Header{Name: "pax_global_header", Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": strings.Repeat("a", 40)}}); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		h := &tar.Header{Name: "repo-main/" + name, Size: int64(len(data)), Mode: 0644}
		if data == "link" {
			h.Typeflag = tar.TypeSymlink
			h.Linkname = "index.html"
			h.Size = 0
			data = ""
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGithubExtension(t *testing.T) {
	dir := t.TempDir()
	e := NewExtensions(dir, filepath.Join(t.TempDir(), "extensions.json"))
	defer e.Close()
	sha := strings.Repeat("a", 40)
	archive := githubFixture(t, map[string]string{"board/extension.yaml": boardManifest, "board/index.html": "hello", "other/file": "unrelated"})
	calls := 0
	client := &http.Client{Transport: archiveTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://codeload.github.com/Org/Tool/tar.gz/"+sha || r.Header.Get("Authorization") != "" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(archive))}, nil
	})}
	for _, c := range [][3]string{{"https://other.example/o/r", "", ""}, {"o/..", "", ""}, {"Org/Tool", "main", ""}, {"Org/Tool", "", "../board"}} {
		if _, _, err := e.installGithub(t.Context(), client, c[0], c[1], c[2]); err == nil {
			t.Fatal(c)
		}
	}
	if calls != 0 {
		t.Fatal("invalid input made a request")
	}
	install := func() (string, ExtensionsSnapshot, error) {
		return e.installGithub(t.Context(), client, "https://github.com/Org/Tool.git", sha, "board")
	}
	id, snap, err := install()
	if err != nil {
		t.Fatal(err)
	}
	info, ok := snap.Find(id)
	if !ok || id != "gh-org-tool-board" || info.State != ExtensionNew || info.Runs() {
		t.Fatalf("%+v", info)
	}
	if _, err := e.Open(id, "board", ""); err == nil {
		t.Fatal("opened before approval")
	}
	if _, _, err := install(); err == nil {
		t.Fatal("overwrote existing extension")
	}
	if files, err := os.ReadDir(filepath.Join(dir, id)); err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
}

func TestGithubExtensionRejectsInvalidArchives(t *testing.T) {
	for _, files := range []map[string]string{{"../bad": "x"}, {"link": "link"}, {"large": strings.Repeat("x", maxExtensionFileBytes+1)}} {
		if err := unpackGithub(t.TempDir(), "", bytes.NewReader(githubFixture(t, files))); err == nil {
			t.Fatal("accepted invalid archive")
		}
	}
	e := NewExtensions(t.TempDir(), filepath.Join(t.TempDir(), "extensions.json"))
	defer e.Close()
	client := &http.Client{Transport: archiveTransport(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/tar.gz/HEAD") {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(githubFixture(t, map[string]string{"extension.yaml": boardManifest})))}, nil
	})}
	if _, _, err := e.installGithub(t.Context(), client, "owner/board", "", ""); err == nil {
		t.Fatal("missing panel entry")
	}
	if files, err := os.ReadDir(e.Dir()); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}
