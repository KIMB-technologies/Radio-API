package api

import (
	"bytes"
	"errors"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/store"
	"kimb-technologies.eu/radio-api/internal/utils/auth"
)

// AdminListUsers returns all users.
func (s *Server) AdminListUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	list, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := make([]User, 0, len(list))
	for _, u := range list {
		out = append(out, userJSON(u))
	}
	writeJSON(w, http.StatusOK, out)
}

// AdminCreateUser creates a user, optionally with admin rights.
func (s *Server) AdminCreateUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var body NewUser
	if !readJSON(w, r, &body) {
		return
	}
	if err := checkUsername(body.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := checkPassword(body.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	isAdmin := body.IsAdmin != nil && *body.IsAdmin
	user, err := s.store.CreateUser(r.Context(), body.Username, hash, isAdmin)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "username already exists")
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, userJSON(user))
}

// AdminUpdateUser changes name and admin rights, and the password if one is given.
// A password change revokes all tokens of the user. Admins cannot remove their own admin rights.
func (s *Server) AdminUpdateUser(w http.ResponseWriter, r *http.Request, id Id) {
	admin, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var body UserUpdate
	if !readJSON(w, r, &body) {
		return
	}
	if err := checkUsername(body.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if id == admin.ID && !body.IsAdmin {
		writeError(w, http.StatusConflict, "admins cannot remove their own admin rights")
		return
	}
	var hash *string
	if body.Password != nil {
		if err := checkPassword(*body.Password); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		h, err := auth.HashPassword(*body.Password)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		hash = &h
	}
	user, err := s.store.UpdateUser(r.Context(), id, body.Username, body.IsAdmin, hash)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "username already exists")
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userJSON(user))
}

// AdminDeleteUser deletes a user with its tokens and radios. Admins cannot delete their own account.
func (s *Server) AdminDeleteUser(w http.ResponseWriter, r *http.Request, id Id) {
	admin, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if id == admin.ID {
		writeError(w, http.StatusConflict, "admins cannot delete their own account")
		return
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AdminExport sends all data as a JSON document. Tokens are not included.
func (s *Server) AdminExport(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	// buffered so that an error can still be answered with a JSON error
	var buf bytes.Buffer
	if err := s.store.Export(r.Context(), &buf); err != nil {
		writeStoreError(w, err)
		return
	}
	writeAttachment(w, exportFileName("admin-export", s.now()), buf.Bytes())
}

// AdminImport replaces all data with a JSON export. This revokes all tokens, including the one of the admin.
func (s *Server) AdminImport(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	limitImport(w, r)
	if err := s.store.Import(r.Context(), r.Body); err != nil {
		writeImportError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AdminImportLegacy imports the radios of an export of the legacy PHP app (see store.ImportLegacy).
func (s *Server) AdminImportLegacy(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	limitImport(w, r)
	res, err := s.store.ImportLegacy(r.Context(), r.Body)
	if err != nil {
		writeImportError(w, err)
		return
	}
	out := LegacyImportResult{Radios: []LegacyImportedRadio{}, Skipped: res.Skipped, Warnings: res.Warnings}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	for _, rd := range res.Radios {
		out.Radios = append(out.Radios, LegacyImportedRadio{
			LegacyId:    rd.LegacyID,
			Id:          rd.ID,
			Code:        rd.Code,
			CodeChanged: rd.CodeChanged,
			Replaced:    rd.Replaced,
			Imported:    importResultJSON(rd.Imported),
		})
	}
	writeJSON(w, http.StatusOK, out)
}
