//go:build !minimal

package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestDocsPage(t *testing.T) {
	f := newFixture(t)
	docs := f.do("GET", "/api/", "", nil)
	f.expect(docs, http.StatusOK)
	if !strings.Contains(docs.Body.String(), "SwaggerUIBundle") || !strings.Contains(docs.Header().Get("Content-Type"), "text/html") {
		t.Error("Swagger page is not served at /api/")
	}
	script := f.do("GET", "/api/docs/swagger-ui-bundle.js", "", nil)
	f.expect(script, http.StatusOK)
	if !strings.HasPrefix(script.Header().Get("Content-Type"), "text/javascript") || script.Body.Len() == 0 {
		t.Error("Swagger script is not served")
	}
}
