// Package webui serves the exported web interface embedded in the binary.
package webui

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
)

// The build copies web/out here; the repository holds only a placeholder.
//
//go:embed all:dist
var embedded embed.FS

var inlineScript = regexp.MustCompile(`(?s)<script(?:\s[^>]*)?>(.*?)</script>`)

func Handler() http.Handler {
	// Next.js ignores its .txt navigation payloads unless they are text/plain,
	// and the system MIME table may not say so.
	mime.AddExtensionType(".txt", "text/plain; charset=utf-8")
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // impossible: the path is fixed at compile time
	}
	return handler(dist)
}

func handler(files fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index"
		}
		status := http.StatusOK
		body, err := fs.ReadFile(files, name)
		if err != nil {
			name += ".html"
			body, err = fs.ReadFile(files, name)
		}
		if err != nil {
			name, status = "404.html", http.StatusNotFound
			if body, err = fs.ReadFile(files, name); err != nil {
				http.Error(w, "The web interface is not included in this build. See CONTRIBUTING.md.", status)
				return
			}
		}
		h := w.Header()
		contentType := mime.TypeByExtension(path.Ext(name))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		h.Set("Content-Type", contentType)
		h.Set("Cache-Control", "no-cache")
		if strings.HasPrefix(name, "_next/static/") {
			h.Set("Cache-Control", "public, max-age=31536000, immutable") // file names contain a hash
		}
		if strings.HasSuffix(name, ".html") {
			h.Set("Content-Security-Policy", policy(body))
		}
		w.WriteHeader(status)
		w.Write(body)
	})
}

// policy allows exactly the inline scripts present in the exported page, so
// injected ones do not run.
func policy(html []byte) string {
	var hashes strings.Builder
	for _, m := range inlineScript.FindAllSubmatch(html, -1) {
		if len(m[1]) == 0 {
			continue // loaded from a file
		}
		sum := sha256.Sum256(m[1])
		hashes.WriteString(" 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'")
	}
	return "default-src 'none'; script-src 'self'" + hashes.String() +
		"; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'" +
		"; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
}
