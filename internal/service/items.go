package service

import (
	"context"

	"kimb-technologies.eu/radio-api/internal/store"
)

// Categories returns the categories of the content radio of rd (a merged radio shows the categories
// of its target, since its items refer to them).
func (s *Service) Categories(ctx context.Context, rd store.Radio) ([]store.Category, error) {
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return nil, err
	}
	return s.store.ListCategories(ctx, key)
}

// CreateCategory adds a category to rd. A radio that uses another radio's items cannot change its categories.
func (s *Service) CreateCategory(ctx context.Context, rd store.Radio, name string, favorite bool) (store.Category, error) {
	if err := s.ownItems(ctx, rd); err != nil {
		return store.Category{}, err
	}
	return s.store.CreateCategory(ctx, rd.ID, name, favorite)
}

// UpdateCategory renames a category of rd or changes its favorite flag.
func (s *Service) UpdateCategory(ctx context.Context, rd store.Radio, id int, name string, favorite bool) (store.Category, error) {
	if err := s.ownItems(ctx, rd); err != nil {
		return store.Category{}, err
	}
	return s.store.UpdateCategory(ctx, rd.ID, id, name, favorite)
}

// DeleteCategory deletes a category of rd. Its items stay and lose the category.
func (s *Service) DeleteCategory(ctx context.Context, rd store.Radio, id int) error {
	if err := s.ownItems(ctx, rd); err != nil {
		return err
	}
	return s.store.DeleteCategory(ctx, rd.ID, id)
}

// Items returns the stations and podcasts of the content radio of rd, optionally only of one kind
// (empty for both), in ID order.
func (s *Service) Items(ctx context.Context, rd store.Radio, kind string) ([]store.Item, error) {
	if kind != "" && kind != store.KindStation && kind != store.KindPodcast {
		return nil, fail(ErrInvalid, "kind must be station or podcast", nil)
	}
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return nil, err
	}
	return s.store.ListItems(ctx, key, kind)
}

// Item returns the station or podcast with id of the content radio of rd.
func (s *Service) Item(ctx context.Context, rd store.Radio, id int) (store.Item, error) {
	key, err := s.contentKey(ctx, rd)
	if err != nil {
		return store.Item{}, err
	}
	return s.store.GetItem(ctx, key, id)
}

// CreateItem adds a station or podcast to rd.
func (s *Service) CreateItem(ctx context.Context, rd store.Radio, in store.ItemInput) (store.Item, error) {
	if err := s.ownItems(ctx, rd); err != nil {
		return store.Item{}, err
	}
	return s.store.CreateItem(ctx, rd.ID, in)
}

// UpdateItem replaces a station or podcast of rd. Its kind cannot change.
func (s *Service) UpdateItem(ctx context.Context, rd store.Radio, id int, in store.ItemInput) (store.Item, error) {
	if err := s.ownItems(ctx, rd); err != nil {
		return store.Item{}, err
	}
	return s.store.UpdateItem(ctx, rd.ID, id, in)
}

// DeleteItem deletes a station or podcast of rd.
func (s *Service) DeleteItem(ctx context.Context, rd store.Radio, id int) error {
	if err := s.ownItems(ctx, rd); err != nil {
		return err
	}
	return s.store.DeleteItem(ctx, rd.ID, id)
}
