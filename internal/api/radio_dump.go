package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"kimb-technologies.eu/radio-api/internal/store"
)

// exportFileName returns the name of an export file, Radio-API_<kind>_<date>_<time>.json, with the time in UTC.
// kind tells the exports apart: admin-export for the whole database, user-export_radio-<id> for one radio.
func exportFileName(kind string, t time.Time) string {
	return "Radio-API_" + kind + "_" + t.UTC().Format("2006-01-02_15-04-05") + ".json"
}

// writeAttachment sends body as a JSON file to download with the given name.
func writeAttachment(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.WriteHeader(http.StatusOK)
	w.Write(body)
}

// limitImport caps the body of an import at maxImportBody.
func limitImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody)
}

// writeImportError answers the error of an import: 413 for a body above maxImportBody, else as writeStoreError.
func writeImportError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "import file too large")
		return
	}
	writeStoreError(w, err)
}

// importResultJSON converts the result of an import into a radio to the API type.
func importResultJSON(res store.ImportResult) RadioImportResult {
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return RadioImportResult{
		Categories:         res.Categories,
		Stations:           res.Stations,
		Podcasts:           res.Podcasts,
		FinishedEpisodes:   res.FinishedEpisodes,
		LastStreams:        res.LastStreams,
		RadioBrowserLatest: res.BrowserLatest,
		Warnings:           warnings,
	}
}

// ExportRadio sends the stations, podcasts, categories, finished episodes and last streams of a radio as a JSON
// file. A merged radio exports the content it uses.
func (s *Server) ExportRadio(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	// a merged radio exports the content it uses, that of its target
	key, err := s.store.ContentRadioID(r.Context(), rd.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	d, err := s.store.ExportRadio(r.Context(), key)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "\t")
	if err := enc.Encode(d); err != nil {
		writeStoreError(w, err)
		return
	}
	writeAttachment(w, exportFileName("user-export_radio-"+strconv.Itoa(rd.ID), s.now()), buf.Bytes())
}

// ImportRadio imports an export of a radio into a radio, replacing its content or adding to it. A merged radio
// cannot import (the store checks it in its transaction).
func (s *Server) ImportRadio(w http.ResponseWriter, r *http.Request, id Id, params ImportRadioParams) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	if !params.Mode.Valid() {
		writeError(w, http.StatusBadRequest, "mode must be replace or append")
		return
	}
	limitImport(w, r)
	res, err := s.store.ImportRadio(r.Context(), rd.ID, r.Body, params.Mode == Replace)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "radio uses the stations and podcasts of another radio")
		return
	}
	if err != nil {
		writeImportError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, importResultJSON(res))
}
