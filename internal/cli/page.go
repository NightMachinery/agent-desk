package cli

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/NightMachinery/agent-desk/internal/media"
)

// An attached HTML file opens as a page of the desk, at
// page/<sha256>/<name>. An agent wrote it, perhaps from text it found
// elsewhere, and it is served from the dashboard's own address, so it must
// not be able to act as the user there. The policy below sees to that:
//
//   - sandbox without allow-same-origin gives the page an origin of its own.
//     To the desk's API it is another site: it can read nothing, and its
//     writes are refused (sameOrigin). It has no cookies or storage either.
//   - default-src 'none' lets it load nothing from the network, the desk
//     included: a report carries its scripts, styles, images and data inside.
//
// Scripts, dialogs, downloads and links to other sites work; a site opened
// from it is not sandboxed.
const pagePolicy = "sandbox allow-scripts allow-forms allow-modals allow-downloads allow-popups allow-popups-to-escape-sandbox; " +
	"default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' data: blob:; style-src 'unsafe-inline' data: blob:; " +
	"img-src data: blob:; font-src data: blob:; media-src data: blob:; worker-src data: blob:; connect-src data: blob:; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// pageURL is where the dashboard opens r, relative to the dashboard.
func pageURL(r media.Ref) string { return "page/" + r.SHA256 + "/" + url.PathEscape(r.Name) }

// page serves an attached HTML file.
func (s *server) page(w http.ResponseWriter, r *http.Request) {
	ref := media.Ref{SHA256: r.PathValue("sha"), Name: r.PathValue("name"), MIME: media.Generic}
	if !media.ValidFile(ref.File()) || !ref.Page() {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(ref.Path(s.a.Home))
	if err != nil {
		http.Error(w, "This report is not on this machine: it was deleted with its item's old attachments, or has not been fetched yet.", http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", pagePolicy)
	h.Set("Content-Type", "text/html; charset=utf-8")
	// The address names the content, but the policy may change: ask again.
	h.Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// loads matches what an HTML file loads when it opens: a script, style
// sheet, image, frame or media file, and what its CSS imports. A plain link
// is not one.
var loads = regexp.MustCompile(`(?is)<(?:script|img|iframe|source|video|audio|embed)\b[^>]*?\ssrc\s*=\s*["']?([^"'\s>]+)` +
	`|<link\b[^>]*?\srel\s*=\s*["']?(?:stylesheet|preload|modulepreload)\b[^>]*?\shref\s*=\s*["']?([^"'\s>]+)` +
	`|<link\b[^>]*?\shref\s*=\s*["']?([^"'\s>]+)["']?[^>]*?\srel\s*=\s*["']?(?:stylesheet|preload|modulepreload)\b` +
	`|@import\s+(?:url\(\s*)?["']?([^"'\s);]+)` +
	`|url\(\s*["']?((?:https?:)?//[^"'\s)]+)`)

// outsideLoads are the files html loads from outside itself, which the
// policy blocks, each once.
func outsideLoads(html []byte) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range loads.FindAllSubmatch(html, -1) {
		for _, g := range m[1:] {
			u := string(g)
			l := strings.ToLower(u)
			if u == "" || seen[u] || strings.HasPrefix(l, "data:") || strings.HasPrefix(l, "blob:") || strings.HasPrefix(u, "#") {
				continue
			}
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

// warnPage tells the agent that attaches an HTML file what will be missing
// when the user opens it.
func (a *App) warnPage(r media.Ref) {
	if !r.Page() {
		return
	}
	b, err := os.ReadFile(filepath.Join(media.Dir(a.Home), r.File()))
	if err != nil {
		return
	}
	out := outsideLoads(b)
	if len(out) == 0 {
		return
	}
	names := out
	more := ""
	if len(names) > 3 {
		names, more = names[:3], fmt.Sprintf(" and %d more", len(out)-3)
	}
	fmt.Fprintf(a.Stderr, "agent-desk: warning: the desk opens %s as a page that loads nothing from outside itself, so these will be missing: %s%s. "+
		"Put them inside the file (inline <script> and <style>, data: images) and attach it again\n", r.Name, strings.Join(names, ", "), more)
}
