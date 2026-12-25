package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	buildinfo "kimb-technologies.eu/radio-api"
)

func TestRadioExportImport(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)
	alice := f.register("alice", "alice-secret")
	aliceToken := f.login("alice", "alice-secret")
	f.register("bob", "bob-secret")
	bobToken := f.login("bob", "bob-secret")

	src := f.createRadio(adminToken, mac1, rid1, &alice.Id)
	dst := f.createRadio(adminToken, mac2, rid2, &alice.Id)
	base := "/api/radios/" + itoa(src.Id)
	f.expect(f.do("POST", base+"/items", aliceToken, ItemInput{Kind: ItemKindStation, Name: "Station", Url: "https://stream.example.org/s", Type: ItemTypeRadio}), http.StatusCreated)

	rec := f.do("GET", base+"/export", aliceToken, nil)
	f.expect(rec, http.StatusOK)
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="Radio-API_user-export_radio-`+itoa(src.Id)+`_2030-01-01_12-00-00.json"` {
		t.Errorf("Content-Disposition = %q", cd)
	}
	export := rec.Body.Bytes()

	// the export has the form of RadioExport in the spec
	dec := json.NewDecoder(bytes.NewReader(export))
	dec.DisallowUnknownFields()
	var doc RadioExport
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("export does not match RadioExport: %v\n%s", err, export)
	}
	if doc.AppVersion == nil || *doc.AppVersion != buildinfo.Current().Version {
		t.Errorf("app_version = %v, want %q", doc.AppVersion, buildinfo.Current().Version)
	}
	if len(doc.Stations) != 1 || doc.Stations[0].Name != "Station" || doc.Categories == nil || doc.LastStreams == nil {
		t.Errorf("export = %+v", doc)
	}

	// only the owner and admins
	f.expect(f.do("GET", base+"/export", bobToken, nil), http.StatusNotFound)
	f.expect(f.do("GET", base+"/export", "", nil), http.StatusUnauthorized)
	f.expect(f.do("GET", base+"/export", adminToken, nil), http.StatusOK)

	dstImport := "/api/radios/" + itoa(dst.Id) + "/import"
	f.expect(f.raw("POST", dstImport+"?mode=append", bobToken, bytes.NewReader(export)), http.StatusNotFound)
	f.expect(f.raw("POST", dstImport, aliceToken, bytes.NewReader(export)), http.StatusBadRequest)
	f.expect(f.raw("POST", dstImport+"?mode=merge", aliceToken, bytes.NewReader(export)), http.StatusBadRequest)
	f.expect(f.raw("POST", dstImport+"?mode=append", aliceToken, strings.NewReader("{")), http.StatusBadRequest)

	rec = f.raw("POST", dstImport+"?mode=append", aliceToken, bytes.NewReader(export))
	f.expect(rec, http.StatusOK)
	if res := decode[RadioImportResult](t, rec); res.Stations != 1 || res.Warnings == nil {
		t.Errorf("import = %+v, want 1 station", res)
	}
	rec = f.raw("POST", dstImport+"?mode=replace", adminToken, bytes.NewReader(export))
	f.expect(rec, http.StatusOK)
	if items := decode[[]Item](t, f.do("GET", "/api/radios/"+itoa(dst.Id)+"/items", aliceToken, nil)); len(items) != 1 {
		t.Errorf("items after replace = %+v, want 1", items)
	}

	// a merged radio cannot import
	f.expect(f.do("PUT", "/api/radios/"+itoa(dst.Id)+"/merge", aliceToken, MergeInput{TargetCode: src.Code}), http.StatusOK)
	f.expect(f.raw("POST", dstImport+"?mode=append", aliceToken, bytes.NewReader(export)), http.StatusConflict)

	body := strings.NewReader(`{"format":"` + strings.Repeat("a", maxImportBody) + `"}`)
	f.expect(f.raw("POST", base+"/import?mode=append", aliceToken, body), http.StatusRequestEntityTooLarge)
}

func TestAdminImportLegacy(t *testing.T) {
	f := newFixture(t)
	adminToken := f.login(adminUser, adminPW)

	doc := `{"__version__": "v3.0.2", "__date__": "22.12.2026 13:29:25",
		"table.json": {"macs": [], "ids": {"1": ["` + mac1 + `", "Zaaa1", "` + rid1 + `"], "2": ["` + mac2 + `", "Zbbb2"]}, "codes": []},
		"radios_1.json": [{"name": "A", "url": "http://a.example.org", "logo": "", "desc": "", "proxy": false, "type": "radio", "category": "News"}],
		"radios_2.json": [], "podcasts_1.json": [], "podcasts_2.json": [],
		"radiobrowser.json": {"1": [], "2": []}, "unread.json": {"1": ["https://media.example.org/ep.mp3"], "2": []}}`
	rec := f.raw("POST", "/api/admin/import-legacy", adminToken, strings.NewReader(doc))
	f.expect(rec, http.StatusOK)
	res := decode[LegacyImportResult](t, rec)
	if len(res.Radios) != 1 || res.Radios[0].LegacyId != 1 || res.Radios[0].Code != "Zaaa1" || res.Radios[0].Imported.Stations != 1 ||
		res.Radios[0].Imported.FinishedEpisodes != 1 || len(res.Skipped) != 1 || res.Skipped[0] != 2 || res.Warnings == nil {
		t.Errorf("result = %+v", res)
	}

	// the imported radio can be claimed by its legacy GUI code
	f.register("alice", "alice-secret")
	aliceToken := f.login("alice", "alice-secret")
	f.expect(f.do("POST", "/api/radios/claim", aliceToken, Claim{Code: "Zaaa1"}), http.StatusOK)

	f.expect(f.raw("POST", "/api/admin/import-legacy", adminToken, strings.NewReader(`{"radios_1.json": []}`)), http.StatusBadRequest)
}
