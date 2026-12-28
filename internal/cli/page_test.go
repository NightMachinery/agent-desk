package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// An attached HTML file opens as a page of its own, shut off from the desk;
// its media address stays a download.
func TestHTMLReportOpensAsAPage(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	html := `<!doctype html><title>R</title><script>document.title="ran"</script>`
	must(t, os.WriteFile(filepath.Join(h.cwd, "my report.html"), []byte(html), 0o644))
	must(t, os.WriteFile(filepath.Join(h.cwd, "blob.xyz"), []byte{0, 1, 2}, 0o644))
	id := h.ok(a, "Two files.", "deliverable", "--title", "Report", "--attach", "my report.html", "--caption", "the report",
		"--attach", "blob.xyz", "--caption", "raw")

	s, hd := testServer(t, h)
	_, body, _ := do(t, hd, "GET", "/api/item?id="+id, "", nil)
	var item struct {
		Media []MediaView `json:"media"`
	}
	must(t, json.Unmarshal([]byte(body), &item))
	if len(item.Media) != 2 || !strings.HasSuffix(item.Media[0].Page, "/my%20report.html") || item.Media[1].Page != "" {
		t.Fatalf("media: %s", body)
	}
	code, got, hdr := do(t, hd, "GET", "/"+item.Media[0].Page, "", nil)
	csp := hdr.Get("Content-Security-Policy")
	if code != 200 || got != html || hdr.Get("Content-Type") != "text/html; charset=utf-8" || hdr.Get("Content-Disposition") != "" {
		t.Fatalf("page: %d %q %v", code, got, hdr)
	}
	// With allow-same-origin the page's scripts could answer as the user.
	if !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "allow-same-origin") || strings.Contains(csp, "'self'") ||
		!strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("policy: %s", csp)
	}
	code, _, hdr = do(t, hd, "GET", "/"+item.Media[0].URL, "", nil)
	if code != 200 || !strings.HasPrefix(hdr.Get("Content-Disposition"), "attachment") {
		t.Fatalf("download: %d %v", code, hdr)
	}

	sha := item.Media[0].SHA256
	for _, p := range []string{"/page/" + sha + "/x.txt", "/page/" + item.Media[1].SHA256 + "/blob.xyz", "/page/abc/x.html",
		"/page/..%2f..%2fdesk/x.html", "/page/" + strings.Repeat("a", 64) + "/x.html"} {
		if code, _, _ := do(t, hd, "GET", p, "", nil); code != http.StatusNotFound {
			t.Errorf("%s: %d", p, code)
		}
	}

	// Even if a request got out of such a page, the desk refuses its writes:
	// a browser calls them cross-site, and asks first (a preflight), which
	// the desk never grants.
	r, _ := http.NewRequest("POST", "http://example.com/api/read", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Agent-Desk", "1")
	r.Header.Set("Origin", "null")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if s.sameOrigin(r) == nil {
		t.Error("a cross-site write from an opaque origin passed")
	}
	code, _, hdr = do(t, hd, "OPTIONS", "/api/read", "", map[string]string{"Origin": "null",
		"Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "x-agent-desk"})
	if code/100 == 2 || hdr.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("preflight granted: %d %v", code, hdr)
	}
}

func TestOutsideLoads(t *testing.T) {
	got := outsideLoads([]byte(`<link rel="stylesheet" href="style.css"><link href='https://x.test/f.css' rel=stylesheet>
<link rel="canonical" href="https://x.test/"><script src="https://cdn.test/p.js"></script><script>const src = "no"</script>
<img alt="a" src="data:image/png;base64,AA=="><img src=plot.png><a href="https://ok.test/">x</a>
<style>@import url("https://x.test/i.css"); a { background: url(//x.test/b.png) } b { background: url(#g) }</style>
<script src="https://cdn.test/p.js"></script>`))
	want := []string{"style.css", "https://x.test/f.css", "https://cdn.test/p.js", "plot.png", "https://x.test/i.css", "//x.test/b.png"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestAttachWarnsOfOutsideLoads(t *testing.T) {
	h := newHarness(t)
	must(t, os.WriteFile(filepath.Join(h.cwd, "r.html"), []byte(`<script src="https://cdn.test/p.js"></script>`), 0o644))
	_, errOut, code := h.run(h.as(sessA), "x", "tell", "--title", "T", "--attach", "r.html", "--caption", "c")
	if code != 0 || !strings.Contains(errOut, "will be missing: https://cdn.test/p.js.") {
		t.Fatalf("%d %s", code, errOut)
	}
}

func TestAttachHintsAtUnplacedImages(t *testing.T) {
	h := newHarness(t)
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	for _, n := range []string{"now.png", "next.png"} {
		must(t, os.WriteFile(filepath.Join(h.cwd, n), append(png, n...), 0o644))
	}
	must(t, os.WriteFile(filepath.Join(h.cwd, "c.json"), []byte(`{"questions":[{"text":"Which?","options":["![a](att:1)","![b](att:next.png)"]}]}`), 0o644))
	files := []string{"--attach", "now.png", "--caption", "a", "--attach", "next.png", "--caption", "b"}
	for _, c := range []struct {
		body, want string
		args       []string
	}{
		{"See the pictures.", "where now.png, next.png goes", []string{"tell", "--title", "T"}},
		{"![a](att:1)", "where next.png goes", []string{"done", "--title", "T"}},
		{"x", "where now.png, next.png goes", []string{"deliverable", "--title", "T"}},
		{"![a](att:now.png) ![b](att:2)", "", []string{"tell", "--title", "T"}},
		{"Pick.", "", []string{"ask", "--blocked", "--title", "T", "--choices", "c.json"}},
	} {
		_, errOut, code := h.run(h.as(sessA), c.body, append(c.args, files...)...)
		if code != 0 || (c.want == "") == strings.Contains(errOut, "does not say where") || !strings.Contains(errOut, c.want) {
			t.Errorf("%v %q: %d %s", c.args, c.body, code, errOut)
		}
	}
}
