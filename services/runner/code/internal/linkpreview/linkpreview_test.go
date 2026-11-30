package linkpreview

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func picture(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// local reaches a test server, which the production fetcher refuses.
func local() *Fetcher { return newFetcher(&http.Transport{}, url.Parse) }

func serve(t *testing.T, pages map[string]http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("%s was sent a referrer or a cookie: %v", r.URL.Path, r.Header)
		}
		if page := pages[r.URL.Path]; page != nil {
			page(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

func send(contentType string, body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(body)
	}
}

func page(body string) http.HandlerFunc { return send("text/html; charset=utf-8", []byte(body)) }

func TestFetchReadsThePagesTitleAndSharingImageAfterARedirect(t *testing.T) {
	pixels := picture(t)
	server := serve(t, map[string]http.HandlerFunc{
		"/start": func(w http.ResponseWriter, r *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "1"})
			http.Redirect(w, r, "/docs/page", http.StatusFound)
		},
		"/docs/page": page(`<html><head><title>Plain</title><meta property="og:title" content=" Fish &amp;
			chips "><meta property="og:image" content="card.png"><link rel="icon" href="/icon.png"></head>
			<body><meta property="og:title" content="Not this"></body></html>`),
		"/docs/card.png": send("application/octet-stream", pixels),
	})
	got, err := local().Fetch(context.Background(), server.URL+"/start?token=secret")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Fish & chips" || !bytes.Equal(got.Image, pixels) || got.MediaType != "image/png" || got.Icon {
		t.Fatalf("got %+v", got)
	}
}

func TestFetchFallsBackToTheIconThenToTheTitleAlone(t *testing.T) {
	pixels := picture(t)
	server := serve(t, map[string]http.HandlerFunc{
		"/icon":     page(`<title>Icon</title><meta property="og:image" content="/bad.svg"><link rel="shortcut icon" href="/icon.png">`),
		"/bad.svg":  send("image/png", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)),
		"/icon.png": send("image/png", pixels),
		"/bare":     page(`<title>Bare</title>`),
	})
	got, err := local().Fetch(context.Background(), server.URL+"/icon")
	if err != nil || got.Title != "Icon" || !got.Icon || !bytes.Equal(got.Image, pixels) {
		t.Fatalf("icon: %+v, %v", got, err)
	}
	got, err = local().Fetch(context.Background(), server.URL+"/bare")
	if err != nil || got.Title != "Bare" || got.Icon || got.Image != nil || got.MediaType != "" {
		t.Fatalf("bare: %+v, %v", got, err)
	}
}

func TestFetchRefusesWhatIsNotAPage(t *testing.T) {
	server := serve(t, map[string]http.HandlerFunc{
		"/archive": send("application/zip", []byte("PK")),
		"/loop":    func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) },
	})
	for _, path := range []string{"/archive", "/missing", "/loop"} {
		if _, err := local().Fetch(context.Background(), server.URL+path); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestFetchSkipsSVGIconsAndUsesThePagesBase(t *testing.T) {
	pixels := picture(t)
	server := serve(t, map[string]http.HandlerFunc{
		"/app/items/42": page(`<base href="/app/"><link rel="icon" href="/icon.svg"><link rel="icon" type="image/svg+xml" href="/icon">
			<link rel="icon" href="gone.png"><link rel="apple-touch-icon" href="touch.png">`),
		"/icon.svg":      func(http.ResponseWriter, *http.Request) { t.Error("asked for an SVG icon") },
		"/app/touch.png": send("image/png", pixels),
	})
	got, err := local().Fetch(context.Background(), server.URL+"/app/items/42")
	if err != nil || !got.Icon || !bytes.Equal(got.Image, pixels) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestASlowPictureLeavesTimeForTheIcon(t *testing.T) {
	pixels := picture(t)
	server := serve(t, map[string]http.HandlerFunc{
		"/":         page(`<title>Slow</title><meta property="og:image" content="/slow.png"><link rel="icon" href="/icon.png">`),
		"/slow.png": func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"/icon.png": send("image/png", pixels),
	})
	fetcher := local()
	fetcher.timeout, fetcher.iconTimeout = 2*time.Second, 1500*time.Millisecond
	got, err := fetcher.Fetch(context.Background(), server.URL)
	if err != nil || got.Title != "Slow" || !got.Icon || !bytes.Equal(got.Image, pixels) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if pageTimeout+2*iconTimeout > timeout {
		t.Error("a slow page and a slow picture leave no time for an icon")
	}
}

func TestAPictureMayTakeTheTimeThatIsLeft(t *testing.T) {
	pixels := picture(t)
	server := serve(t, map[string]http.HandlerFunc{
		"/": page(`<meta property="og:image" content="/card.png">`),
		"/card.png": func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(300 * time.Millisecond)
			send("image/png", pixels)(w, r)
		},
	})
	fetcher := local()
	fetcher.timeout, fetcher.iconTimeout = 10*time.Second, 100*time.Millisecond
	got, err := fetcher.Fetch(context.Background(), server.URL)
	if err != nil || got.Icon || !bytes.Equal(got.Image, pixels) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// ico is an icon file holding pictures, its directory calling each 16 × 16.
func ico(pictures ...[]byte) []byte {
	out := []byte{0, 0, 1, 0, byte(len(pictures)), 0}
	offset := 6 + 16*len(pictures)
	for _, p := range pictures {
		entry := make([]byte, 16)
		entry[0], entry[1] = 16, 16
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(p)))
		binary.LittleEndian.PutUint32(entry[12:], uint32(offset))
		out, offset = append(out, entry...), offset+len(p)
	}
	for _, p := range pictures {
		out = append(out, p...)
	}
	return out
}

func TestImagesAreBoundedByBytesAndPixels(t *testing.T) {
	small := picture(t)
	if _, kind := readImage(bytes.NewReader(small), int64(len(small))); kind != "image/png" {
		t.Fatalf("a picture at the limit: %q", kind)
	}
	if _, kind := readImage(bytes.NewReader(small), int64(len(small))-1); kind != "" {
		t.Fatal("a picture over the byte limit was accepted")
	}
	// The same file, saying it is 50,000 × 50,000 (IHDR and its checksum).
	huge := bytes.Clone(small)
	binary.BigEndian.PutUint32(huge[16:], 50_000)
	binary.BigEndian.PutUint32(huge[20:], 50_000)
	binary.BigEndian.PutUint32(huge[29:], crc32.ChecksumIEEE(huge[12:29]))
	bitmap := make([]byte, 40)
	bitmap[0], bitmap[4], bitmap[8] = 40, 16, 32
	hugeBitmap := bytes.Clone(bitmap)
	binary.LittleEndian.PutUint32(hugeBitmap[4:], 50_000)
	binary.LittleEndian.PutUint32(hugeBitmap[8:], 100_000)
	outside := ico(bitmap)
	binary.LittleEndian.PutUint32(outside[18:], 1<<31)
	if _, kind := readImage(bytes.NewReader(ico(small, bitmap)), maxIcon); kind != "image/x-icon" {
		t.Errorf("an ordinary icon: %q", kind)
	}
	webp := append([]byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00"), 0xff, 0xff, 0, 0xff, 0xff, 0)
	for name, data := range map[string][]byte{"png": huge, "png second in an icon": ico(small, huge), "bitmap in an icon": ico(small, hugeBitmap), "offset in an icon": outside, "icon with no pictures": ico(), "webp": webp} {
		if _, kind := readImage(bytes.NewReader(data), maxImage); kind != "" {
			t.Errorf("a huge %s was accepted as %s", name, kind)
		}
	}
	webp[24], webp[25], webp[27], webp[28] = 99, 0, 49, 0
	if width, height := webpSize(webp); width != 100 || height != 50 {
		t.Errorf("webp size: %d × %d", width, height)
	}
	if _, kind := readImage(bytes.NewReader(webp), maxImage); kind != "image/webp" {
		t.Errorf("a small webp: %q", kind)
	}
}

func TestProductionNeverReachesThisMachineOrItsNetwork(t *testing.T) {
	var reached atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer server.Close()
	_, port, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	fetcher := New()
	for _, raw := range []string{
		server.URL, "http://localhost:" + port, "http://2130706433:" + port, "http://[::ffff:127.0.0.1]:" + port,
		"http://10.0.0.1/", "http://169.254.169.254/latest/meta-data", "http://100.100.100.100/",
		"file:///etc/passwd", "javascript:alert(1)", "https://user:password@example.com/", "", "https://example.com/" + strings.Repeat("a", maxURL),
	} {
		if _, err := fetcher.Fetch(context.Background(), raw); !errors.Is(err, ErrRefused) {
			t.Errorf("%.60q: %v", raw, err)
		}
	}
	// The connection itself is judged, whatever the address's text passed as.
	fetcher = newFetcher(fetcher.client.Transport, url.Parse)
	if _, err := fetcher.Fetch(context.Background(), server.URL); !errors.Is(err, ErrRefused) {
		t.Errorf("a name resolving to this machine: %v", err)
	}
	if reached.Load() != 0 {
		t.Fatal("this machine was contacted")
	}
}

func TestRedirectsAreCheckedBeforeTheyAreFollowed(t *testing.T) {
	var reached atomic.Int32
	server := serve(t, map[string]http.HandlerFunc{
		"/start":  func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/inside", http.StatusFound) },
		"/inside": func(http.ResponseWriter, *http.Request) { reached.Add(1) },
	})
	fetcher := newFetcher(&http.Transport{}, func(raw string) (*url.URL, error) {
		if strings.HasSuffix(raw, "/inside") {
			return nil, ErrRefused
		}
		return url.Parse(raw)
	})
	if _, err := fetcher.Fetch(context.Background(), server.URL+"/start"); !errors.Is(err, ErrRefused) || reached.Load() != 0 {
		t.Fatalf("followed a refused redirect: %v (%d)", err, reached.Load())
	}
}
