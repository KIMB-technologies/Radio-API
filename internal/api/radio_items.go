package api

import (
	"context"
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
	rd, err := s.svc.UserRadio(r.Context(), user, id)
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
	list, err := s.svc.Categories(r.Context(), rd)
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
	c, err := s.svc.CreateCategory(r.Context(), rd, body.Name, derefBool(body.Favorite))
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
	c, err := s.svc.UpdateCategory(r.Context(), rd, categoryId, body.Name, derefBool(body.Favorite))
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
	if err := s.svc.DeleteCategory(r.Context(), rd, categoryId); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
	list, err := s.svc.Items(r.Context(), rd, kind)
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
	it, err := s.svc.CreateItem(r.Context(), rd, itemInputFrom(body))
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
	it, err := s.svc.Item(r.Context(), rd, itemId)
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
	it, err := s.svc.UpdateItem(r.Context(), rd, itemId, itemInputFrom(body))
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
	if err := s.svc.DeleteItem(r.Context(), rd, itemId); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// mergeStatus returns the merge state of rd: the target radio's ID and GUI code, or nulls if rd uses its own items.
func (s *Server) mergeStatus(ctx context.Context, rd store.Radio) (MergeStatus, error) {
	target, err := s.svc.Merge(ctx, rd)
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
	if err := s.svc.SetMerge(r.Context(), rd, body.TargetCode, user); err != nil {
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
	if err := s.svc.DeleteMerge(r.Context(), rd); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
