//go:build minimal

package api

import (
	_ "embed"
	"net/http"
)

// docsIndex is the page at /api/: links to the specs. Swagger UI (about 2.3 MB) is part of the full build only.
//
//go:embed docs/index-minimal.html
var docsIndex []byte

// addDocs adds the docs page at /api/.
func addDocs(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/{$}", serveStatic(docsIndex, "text/html")) // {$} only "slash"
}
