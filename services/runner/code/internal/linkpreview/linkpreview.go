// Package linkpreview reads the title and picture a public web page offers
// for links to it. The address is the person's but everything after it is the
// site's, so every connection is made only to the internet, without cookies
// or a referrer, and everything read is bounded.
package linkpreview

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // Read a picture's size before a client decodes it.
	_ "image/jpeg" // As above.
	_ "image/png"  // As above.
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/netguard"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/browser"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	// A slow page, then a slow picture, still leave time for the site's icon.
	// Within the 15 seconds a client waits (LinkCards.tsx).
	timeout      = 14 * time.Second
	pageTimeout  = 8 * time.Second
	iconTimeout  = 3 * time.Second
	maxRedirects = 5
	maxURL       = 4096
	maxPage      = 1 << 20
	maxImage     = 5 << 20
	maxIcon      = 256 << 10
	// A small file can hold a huge picture: this bounds what a client decodes.
	maxPixels = 40_000_000
	maxTitle  = 300
	// How many of a page's icons are tried, and how many pictures one may hold.
	maxIcons       = 3
	maxIconEntries = 32
)

var (
	// ErrRefused is an address Lazybox never previews.
	ErrRefused = errors.New("Lazybox only previews public web pages")
	// ErrUnavailable is a site that gave no page to preview. It does not say
	// why: the details are the site's, not the person's.
	ErrUnavailable = errors.New("the site did not return a page to preview")
)

// Preview is what a page offers for a link to it.
type Preview struct {
	Title     string
	Image     []byte
	MediaType string
	// Icon: Image is the site's icon, not a picture of the page.
	Icon bool
}

// Fetcher reads previews.
type Fetcher struct {
	client *http.Client
	check  func(string) (*url.URL, error)
	// How long it all may take, and one icon of it: the page's picture has
	// what is left but that. The constants unless a test shortens them.
	timeout, iconTimeout time.Duration
}

// New is the production fetcher: it connects only to the internet, whatever
// a name resolves to, and never through a proxy (which would resolve the name
// itself).
func New() *Fetcher {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: publicOnly}
	transport := &http.Transport{DialContext: dialer.DialContext, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 5 * time.Second, MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 64 << 10}
	return newFetcher(transport, checkURL)
}

func newFetcher(transport http.RoundTripper, check func(string) (*url.URL, error)) *Fetcher {
	client := &http.Client{Transport: transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return errors.New("too many redirects")
		}
		// The address may hold a secret meant for its own site only.
		r.Header.Del("Referer")
		next, err := check(r.URL.String())
		if err != nil {
			return err
		}
		r.URL = next
		return nil
	}}
	return &Fetcher{client: client, check: check, timeout: timeout, iconTimeout: iconTimeout}
}

// publicOnly judges the address a connection is made to, after its name was
// resolved, so a name cannot answer one way when checked and another when used.
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if !netguard.Public(net.ParseIP(host)) {
		return ErrRefused
	}
	return nil
}

func checkURL(raw string) (*url.URL, error) {
	if len(raw) > maxURL {
		return nil, ErrRefused
	}
	u, err := browser.ParseURL(raw, nil, func() []int { return nil })
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRefused, err)
	}
	return u, nil
}

// Fetch contacts the site of raw, and whatever sites its page names for its
// picture. A page without a usable picture is still a preview.
func (f *Fetcher) Fetch(ctx context.Context, raw string) (*Preview, error) {
	deadline := time.Now().Add(f.timeout)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	pageCtx, pageDone := context.WithTimeout(ctx, pageTimeout)
	defer pageDone()
	response, err := f.get(pageCtx, raw, "text/html,application/xhtml+xml,image/*;q=0.8")
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	contentType := response.Header.Get("Content-Type")
	media, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	media = strings.TrimSpace(media)
	if strings.HasPrefix(media, "image/") {
		data, kind := readImage(response.Body, maxImage)
		if kind == "" {
			return nil, ErrUnavailable
		}
		return &Preview{Image: data, MediaType: kind}, nil
	}
	if media != "" && media != "text/html" && media != "application/xhtml+xml" {
		return nil, ErrUnavailable
	}
	body, err := charset.NewReader(io.LimitReader(response.Body, maxPage), contentType)
	if err != nil {
		return nil, ErrUnavailable
	}
	// Relative addresses are relative to where the redirects ended, or to the
	// base the page names; each is still checked before it is fetched.
	base := response.Request.URL
	head := readHead(body)
	if named, err := base.Parse(strings.TrimSpace(head.base)); err == nil && (named.Scheme == "http" || named.Scheme == "https") {
		base = named
	}
	preview := &Preview{Title: head.title()}
	if preview.Image, preview.MediaType = f.image(ctx, deadline.Add(-f.iconTimeout), base, head.image, maxImage); preview.MediaType != "" {
		return preview, nil
	}
	for _, icon := range append(head.icons, response.Request.URL.ResolveReference(&url.URL{Path: "/favicon.ico"}).String()) {
		if preview.Image, preview.MediaType = f.image(ctx, time.Now().Add(f.iconTimeout), base, icon, maxIcon); preview.MediaType != "" {
			preview.Icon = true
			break
		}
	}
	return preview, nil
}

func (f *Fetcher) get(ctx context.Context, raw, accept string) (*http.Response, error) {
	u, err := f.check(raw)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrRefused
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; LinkPreview/1.0)")
	response, err := f.client.Do(request)
	switch {
	case errors.Is(err, ErrRefused):
		return nil, ErrRefused
	case err != nil:
		return nil, ErrUnavailable
	case response.StatusCode != http.StatusOK:
		_ = response.Body.Close()
		return nil, ErrUnavailable
	}
	return response, nil
}

// image is the picture at ref, or no media type when there is none to show
// by the deadline.
func (f *Fetcher) image(ctx context.Context, deadline time.Time, base *url.URL, ref string, limit int64) ([]byte, string) {
	if ref = strings.TrimSpace(ref); ref == "" {
		return nil, ""
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	u, err := base.Parse(ref)
	if err != nil {
		return nil, ""
	}
	response, err := f.get(ctx, u.String(), "image/png,image/jpeg,image/webp,image/gif,image/x-icon")
	if err != nil {
		return nil, ""
	}
	defer func() { _ = response.Body.Close() }()
	return readImage(response.Body, limit)
}

// readImage accepts what the bytes are, whatever the site calls them. SVG is
// a document, not a picture, and is never accepted.
func readImage(r io.Reader, limit int64) ([]byte, string) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, ""
	}
	kind := http.DetectContentType(data)
	var width, height int
	switch kind {
	case "image/png", "image/jpeg", "image/gif":
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, ""
		}
		width, height = config.Width, config.Height
	case "image/webp":
		width, height = webpSize(data)
	case "image/x-icon":
		if !boundedIcon(data) {
			return nil, ""
		}
		return data, kind
	default:
		return nil, ""
	}
	if !bounded(width, height) {
		return nil, ""
	}
	return data, kind
}

func bounded(width, height int) bool {
	return width > 0 && height > 0 && width <= maxPixels/height
}

// boundedIcon checks every picture an ICO holds, since the client chooses
// which to decode: by what each says of itself (a PNG, or a bitmap's header),
// not by the directory, whose sizes nothing enforces.
func boundedIcon(data []byte) bool {
	if len(data) < 6 {
		return false
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	if count == 0 || count > maxIconEntries || len(data) < 6+16*count {
		return false
	}
	for i := range count {
		entry := data[6+16*i:]
		size, offset := uint64(binary.LittleEndian.Uint32(entry[8:])), uint64(binary.LittleEndian.Uint32(entry[12:]))
		if offset+size > uint64(len(data)) {
			return false
		}
		picture := data[offset : offset+size]
		if bytes.HasPrefix(picture, []byte("\x89PNG\r\n\x1a\n")) {
			config, _, err := image.DecodeConfig(bytes.NewReader(picture))
			if err != nil || !bounded(config.Width, config.Height) {
				return false
			}
			continue
		}
		if len(picture) < 40 || binary.LittleEndian.Uint32(picture) < 40 {
			return false
		}
		// A bitmap's height counts its mask too; negative is top-down.
		width, height := int(int32(binary.LittleEndian.Uint32(picture[4:]))), int(int32(binary.LittleEndian.Uint32(picture[8:])))
		if !bounded(width, max(height, -height)) {
			return false
		}
	}
	return true
}

// webpSize reads a WebP picture's size from its first chunk (RFC 9649); zero
// when it has none.
func webpSize(data []byte) (width, height int) {
	if len(data) < 30 {
		return 0, 0
	}
	b := func(i int) int { return int(data[i]) }
	switch string(data[12:16]) {
	case "VP8X":
		return 1 + (b(24) | b(25)<<8 | b(26)<<16), 1 + (b(27) | b(28)<<8 | b(29)<<16)
	case "VP8L":
		bits := b(21) | b(22)<<8 | b(23)<<16 | b(24)<<24
		return 1 + bits&0x3fff, 1 + bits>>14&0x3fff
	case "VP8 ":
		return (b(26) | b(27)<<8) & 0x3fff, (b(28) | b(29)<<8) & 0x3fff
	}
	return 0, 0
}

type head struct {
	shared, named, image, base string
	icons                      []string
}

// title is the page's sharing title, else its own, on one line.
func (h head) title() string {
	title := h.shared
	if strings.TrimSpace(title) == "" {
		title = h.named
	}
	runes := []rune(strings.Join(strings.Fields(strings.ToValidUTF8(title, "")), " "))
	return string(runes[:min(len(runes), maxTitle)])
}

// readHead reads what a page says about itself, as far as its body. The
// first of each kind counts, and the first few icons that are not SVG.
// Nothing on the page runs.
func readHead(r io.Reader) (h head) {
	set := func(field *string, value string) {
		if *field == "" {
			*field = value
		}
	}
	z := html.NewTokenizer(r)
	z.SetMaxBuf(maxPage)
	inTitle := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			return h
		case html.TextToken:
			if inTitle {
				set(&h.named, string(z.Text()))
			}
		case html.EndTagToken:
			inTitle = false
			if name, _ := z.TagName(); string(name) == "head" {
				return h
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			token := z.Token()
			inTitle = token.Data == "title"
			attributes := map[string]string{}
			for _, a := range token.Attr {
				attributes[a.Key] = a.Val
			}
			switch token.Data {
			case "body":
				return h
			case "meta":
				name := attributes["property"]
				if name == "" {
					name = attributes["name"]
				}
				switch strings.ToLower(name) {
				case "og:title":
					set(&h.shared, attributes["content"])
				case "og:image", "og:image:url", "og:image:secure_url", "twitter:image":
					set(&h.image, attributes["content"])
				}
			case "base":
				set(&h.base, attributes["href"])
			case "link":
				href, _, _ := strings.Cut(strings.ToLower(attributes["href"]), "?")
				if href == "" || strings.HasSuffix(href, ".svg") || strings.Contains(strings.ToLower(attributes["type"]), "svg") {
					continue
				}
				for _, rel := range strings.Fields(strings.ToLower(attributes["rel"])) {
					if (rel == "icon" || rel == "apple-touch-icon") && len(h.icons) < maxIcons {
						h.icons = append(h.icons, attributes["href"])
						break
					}
				}
			}
		}
	}
}
