package api

import (
	"context"
	"errors"
	"net/http"

	"kimb-technologies.eu/radio-api/internal/store"
)

// ownRadio returns the radio with id if the user of the token manages it, that is its owner or an admin.
// Radios of other users answer with 404 so that their existence is not revealed.
// On failure it writes the response and returns false.
func (s *Server) ownRadio(w http.ResponseWriter, r *http.Request, id int) (store.Radio, bool) {
	rd, _, ok := s.ownRadioUser(w, r, id)
	return rd, ok
}

// ownRadioUser is ownRadio that also returns the user of the token.
func (s *Server) ownRadioUser(w http.ResponseWriter, r *http.Request, id int) (store.Radio, store.User, bool) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return store.Radio{}, store.User{}, false
	}
	rd, err := s.store.GetRadio(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !user.IsAdmin && (rd.UserID == nil || *rd.UserID != user.ID)) {
		writeError(w, http.StatusNotFound, "not found")
		return store.Radio{}, store.User{}, false
	}
	if err != nil {
		writeStoreError(w, err)
		return store.Radio{}, store.User{}, false
	}
	return rd, user, true
}

// derefBool returns the value of an optional flag, false if it is omitted.
func derefBool(p *bool) bool {
	return p != nil && *p
}

// derefString returns the value of an optional text, empty if it is omitted.
func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// categoryJSON converts a stored category to the API type.
func categoryJSON(c store.Category) Category {
	return Category{Id: c.ID, Name: c.Name, Favorite: c.Favorite}
}

// itemJSON converts a stored station or podcast to the API type.
func itemJSON(it store.Item) Item {
	return Item{
		Id:          it.ID,
		Kind:        ItemKind(it.Kind),
		Name:        it.Name,
		Description: it.Description,
		Logo:        it.Logo,
		Url:         it.URL,
		Type:        ItemType(it.Type),
		FinalUrl:    it.FinalURL,
		Proxy:       it.Proxy,
		CategoryId:  it.CategoryID,
	}
}

// itemInputFrom converts the body of an item write to the store input. Omitted optional fields keep their zero value.
func itemInputFrom(in ItemInput) store.ItemInput {
	return store.ItemInput{
		Kind:        string(in.Kind),
		Name:        in.Name,
		Description: derefString(in.Description),
		Logo:        derefString(in.Logo),
		URL:         in.Url,
		Type:        string(in.Type),
		FinalURL:    derefBool(in.FinalUrl),
		Proxy:       derefBool(in.Proxy),
		CategoryID:  in.CategoryId,
	}
}

// ListCategories returns the categories of a radio.
func (s *Server) ListCategories(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	list, err := s.store.ListCategories(r.Context(), rd.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := make([]Category, 0, len(list))
	for _, c := range list {
		out = append(out, categoryJSON(c))
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateCategory adds a category to a radio.
func (s *Server) CreateCategory(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	var body CategoryInput
	if !readJSON(w, r, &body) {
		return
	}
	c, err := s.store.CreateCategory(r.Context(), rd.ID, body.Name, derefBool(body.Favorite))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, categoryJSON(c))
}

// UpdateCategory renames a category of a radio or changes its favorite flag.
func (s *Server) UpdateCategory(w http.ResponseWriter, r *http.Request, id Id, categoryId CategoryId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	var body CategoryInput
	if !readJSON(w, r, &body) {
		return
	}
	c, err := s.store.UpdateCategory(r.Context(), rd.ID, categoryId, body.Name, derefBool(body.Favorite))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, categoryJSON(c))
}

// DeleteCategory deletes a category of a radio. Its items stay and lose the category.
func (s *Server) DeleteCategory(w http.ResponseWriter, r *http.Request, id Id, categoryId CategoryId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	if err := s.store.DeleteCategory(r.Context(), rd.ID, categoryId); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ownItems answers 409 and returns false if rd uses the stations and podcasts of another radio, which
// cannot be changed through rd.
func (s *Server) ownItems(w http.ResponseWriter, r *http.Request, rd store.Radio) bool {
	target, err := s.store.GetMergeTarget(r.Context(), rd.ID)
	if err != nil {
		writeStoreError(w, err)
		return false
	}
	if target != nil {
		writeError(w, http.StatusConflict, "radio uses the stations and podcasts of another radio")
		return false
	}
	return true
}

// ListItems returns the stations and podcasts of a radio, optionally only of one kind.
func (s *Server) ListItems(w http.ResponseWriter, r *http.Request, id Id, params ListItemsParams) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	kind := ""
	if params.Kind != nil {
		kind = string(*params.Kind)
	}
	if kind != "" && kind != store.KindStation && kind != store.KindPodcast {
		writeError(w, http.StatusBadRequest, "kind must be station or podcast")
		return
	}
	key, err := s.stateRadioID(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.touch(r.Context(), key, "")
	list, err := s.store.ListItems(r.Context(), key, kind)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := make([]Item, 0, len(list))
	for _, it := range list {
		out = append(out, itemJSON(it))
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateItem adds a station or podcast to a radio.
func (s *Server) CreateItem(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	var body ItemInput
	if !readJSON(w, r, &body) {
		return
	}
	if !s.ownItems(w, r, rd) {
		return
	}
	it, err := s.store.CreateItem(r.Context(), rd.ID, itemInputFrom(body))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, itemJSON(it))
}

// GetItem returns one station or podcast of a radio.
func (s *Server) GetItem(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	content, err := s.stateRadioID(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	it, err := s.store.GetItem(r.Context(), content, itemId)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, itemJSON(it))
}

// UpdateItem replaces a station or podcast of a radio. Its kind cannot change.
func (s *Server) UpdateItem(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	var body ItemInput
	if !readJSON(w, r, &body) {
		return
	}
	if !s.ownItems(w, r, rd) {
		return
	}
	it, err := s.store.UpdateItem(r.Context(), rd.ID, itemId, itemInputFrom(body))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, itemJSON(it))
}

// DeleteItem deletes a station or podcast of a radio.
func (s *Server) DeleteItem(w http.ResponseWriter, r *http.Request, id Id, itemId ItemId) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	if !s.ownItems(w, r, rd) {
		return
	}
	if err := s.store.DeleteItem(r.Context(), rd.ID, itemId); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// mergeStatus returns the merge state of rd: the target radio's ID and GUI code, or nulls if rd uses its own items.
func (s *Server) mergeStatus(ctx context.Context, rd store.Radio) (MergeStatus, error) {
	target, err := s.store.GetMergeTarget(ctx, rd.ID)
	if err != nil {
		return MergeStatus{}, err
	}
	if target == nil {
		return MergeStatus{}, nil
	}
	return MergeStatus{TargetId: &target.ID, TargetCode: &target.Code}, nil
}

// GetMerge returns the radio whose stations and podcasts a radio uses, or nulls.
func (s *Server) GetMerge(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	status, err := s.mergeStatus(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// SetMerge makes a radio use the stations and podcasts of the radio with the given GUI code.
// The target must belong to the same user, as its items may hold private links; admins may use any radio.
func (s *Server) SetMerge(w http.ResponseWriter, r *http.Request, id Id) {
	rd, user, ok := s.ownRadioUser(w, r, id)
	if !ok {
		return
	}
	var body MergeInput
	if !readJSON(w, r, &body) {
		return
	}
	var owner *int
	if !user.IsAdmin {
		owner = &user.ID
	}
	if err := s.store.SetMergeTarget(r.Context(), rd.ID, body.TargetCode, owner); err != nil {
		writeStoreError(w, err)
		return
	}
	status, err := s.mergeStatus(r.Context(), rd)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// DeleteMerge makes a radio use its own stations and podcasts again.
func (s *Server) DeleteMerge(w http.ResponseWriter, r *http.Request, id Id) {
	rd, ok := s.ownRadio(w, r, id)
	if !ok {
		return
	}
	if err := s.store.DeleteMergeTarget(r.Context(), rd.ID); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
