//go:build !minimal

package api

import (
	_ "embed"
	"net/http"
)

// docsIndex is the Swagger UI page at /api/, docsScript, docsScriptSt and docsStyle the JS and CSS it loads.
//
//go:embed docs/index.html
var docsIndex []byte

//go:embed docs/swagger-ui-bundle.js
var docsScript []byte

//go:embed docs/swagger-ui-standalone-preset.js
var docsScriptSt []byte

//go:embed docs/swagger-ui.css
var docsStyle []byte

// addDocs adds the docs page at /api/ with Swagger UI and its files.
func addDocs(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/{$}", serveStatic(docsIndex, "text/html")) // {$} only "slash"
	mux.HandleFunc("GET /api/docs/swagger-ui.css", serveStatic(docsStyle, "text/css"))
	mux.HandleFunc("GET /api/docs/swagger-ui-bundle.js", serveStatic(docsScript, "text/javascript"))
	mux.HandleFunc("GET /api/docs/swagger-ui-standalone-preset.js", serveStatic(docsScriptSt, "text/javascript"))
}
