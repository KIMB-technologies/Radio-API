//go:build minimal

package api

import (
	"net/http"
	"strings"
	"testing"
)

// The minimal build has a plain page with links to the three specs, and no Swagger UI files.
func TestDocsPage(t *testing.T) {
	f := newFixture(t)
	docs := f.do("GET", "/api/", "", nil)
	f.expect(docs, http.StatusOK)
	if ct := docs.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("docs page Content-Type = %q", ct)
	}
	for _, spec := range []string{"openapi.yaml", "radio-json.yaml", "radio-xml.yaml"} {
		if !strings.Contains(docs.Body.String(), `href="/api/`+spec+`"`) {
			t.Errorf("docs page has no link to %s", spec)
		}
	}
	f.expect(f.do("GET", "/api/docs/swagger-ui-bundle.js", "", nil), http.StatusNotFound)
}
