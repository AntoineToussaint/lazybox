package power

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtensionPreview(t *testing.T) {
	folder, err := WriteExtension(t.TempDir(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = PreviewExtension(folder, "missing"); err == nil {
		t.Fatal("missing panel")
	}
	address, closePreview, err := PreviewExtension(folder, "main")
	if err != nil {
		t.Fatal(err)
	}
	defer closePreview()
	res, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || !bytes.Contains(body, []byte(`sandbox="allow-scripts"`)) || !bytes.Contains(body, []byte("attention.list")) {
		t.Fatalf("preview: %v %s", err, body)
	}
	entry := strings.Replace(address, "/preview/", "/x/", 1) + "/index.html"
	page, err := http.Get(entry)
	if err != nil {
		t.Fatal(err)
	}
	defer page.Body.Close()
	if page.StatusCode != 200 || !strings.Contains(page.Header.Get("Content-Security-Policy"), "connect-src 'none'") {
		t.Fatalf("isolation: %v", page)
	}
}

func TestPackExtension(t *testing.T) {
	folder, err := WriteExtension(t.TempDir(), "demo", "Demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(folder, ".env"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = PackExtension(folder, &buf); err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"demo/extension.yaml", "demo/app.js", "demo/index.html"} {
		if _, err = r.Open(name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = r.Open("demo/.env"); err == nil {
		t.Fatal("included hidden file")
	}
	if err = os.Symlink("index.html", filepath.Join(folder, "link.html")); err != nil {
		t.Fatal(err)
	}
	if err = PackExtension(folder, io.Discard); err == nil {
		t.Fatal("included symlink")
	}
}
