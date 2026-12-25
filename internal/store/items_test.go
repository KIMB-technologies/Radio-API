package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// newRadio creates a radio with a generated code.
func newRadio(t *testing.T, s *Store) Radio {
	t.Helper()
	rd, err := s.CreateRadio(context.Background(), Radio{})
	if err != nil {
		t.Fatalf("CreateRadio: %v", err)
	}
	return rd
}

func station(name string) ItemInput {
	return ItemInput{Kind: KindStation, Name: name, Type: "radio", URL: "https://example.com/stream.mp3"}
}

func podcast(name string) ItemInput {
	return ItemInput{Kind: KindPodcast, Name: name, Type: "rss", URL: "https://example.com/feed.xml"}
}

func isInvalid(err error) bool { return errors.Is(err, ErrInvalid) }

func TestCategoriesCRUD(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rd := newRadio(t, s)
	other := newRadio(t, s)

	c, err := s.CreateCategory(ctx, rd.ID, "  News  ", true)
	if err != nil {
		t.Fatalf("CreateCategory: %v", err)
	}
	if c.Name != "News" || !c.Favorite || c.RadioID != rd.ID {
		t.Fatalf("category = %+v", c)
	}
	if _, err := s.CreateCategory(ctx, rd.ID, "News", false); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate name err = %v", err)
	}
	if _, err := s.CreateCategory(ctx, rd.ID, "   ", false); !isInvalid(err) {
		t.Fatalf("empty name err = %v", err)
	}
	if _, err := s.CreateCategory(ctx, 9999, "X", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing radio err = %v", err)
	}

	list, err := s.ListCategories(ctx, rd.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListCategories = %v, %v", list, err)
	}
	if foreign, err := s.ListCategories(ctx, other.ID); err != nil || len(foreign) != 0 {
		t.Fatalf("other radio categories = %v, %v", foreign, err)
	}

	if _, err := s.UpdateCategory(ctx, other.ID, c.ID, "Hijack", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update of foreign category err = %v", err)
	}
	upd, err := s.UpdateCategory(ctx, rd.ID, c.ID, "Music", false)
	if err != nil || upd.Name != "Music" || upd.Favorite {
		t.Fatalf("UpdateCategory = %+v, %v", upd, err)
	}
	if err := s.DeleteCategory(ctx, other.ID, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete of foreign category err = %v", err)
	}
	if err := s.DeleteCategory(ctx, rd.ID, c.ID); err != nil {
		t.Fatalf("DeleteCategory: %v", err)
	}
}

func TestItemsValidationAndOwnership(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rd := newRadio(t, s)
	other := newRadio(t, s)

	st, err := s.CreateItem(ctx, rd.ID, station("Radio One"))
	if err != nil {
		t.Fatalf("CreateItem station: %v", err)
	}
	if st.ID < 1000 || st.Kind != KindStation || st.RadioID != rd.ID {
		t.Fatalf("station = %+v", st)
	}
	pod, err := s.CreateItem(ctx, rd.ID, podcast("Show"))
	if err != nil {
		t.Fatalf("CreateItem podcast: %v", err)
	}
	if pod.ID <= st.ID {
		t.Fatalf("podcast id %d not after station id %d", pod.ID, st.ID)
	}

	bad := map[string]ItemInput{
		"unknown kind":       {Kind: "video", Name: "x", Type: "radio", URL: "https://a.b"},
		"station type rss":   {Kind: KindStation, Name: "x", Type: "rss", URL: "https://a.b"},
		"podcast type radio": {Kind: KindPodcast, Name: "x", Type: "radio", URL: "https://a.b"},
		"station final_url":  {Kind: KindStation, Name: "x", Type: "radio", URL: "https://a.b", FinalURL: true},
		"empty name":         {Kind: KindStation, Name: " ", Type: "radio", URL: "https://a.b"},
		"file url":           {Kind: KindStation, Name: "x", Type: "radio", URL: "file:///etc/passwd"},
		"no host":            {Kind: KindStation, Name: "x", Type: "radio", URL: "https://"},
		"bad logo":           {Kind: KindStation, Name: "x", Type: "radio", URL: "https://a.b", Logo: "javascript:alert(1)"},
		"long name":          {Kind: KindStation, Name: strings.Repeat("n", 201), Type: "radio", URL: "https://a.b"},
	}
	for name, in := range bad {
		if _, err := s.CreateItem(ctx, rd.ID, in); !isInvalid(err) {
			t.Errorf("%s: err = %v, want invalid input", name, err)
		}
	}

	foreignCat, err := s.CreateCategory(ctx, other.ID, "Foreign", false)
	if err != nil {
		t.Fatal(err)
	}
	in := station("With category")
	in.CategoryID = &foreignCat.ID
	if _, err := s.CreateItem(ctx, rd.ID, in); !isInvalid(err) {
		t.Fatalf("foreign category err = %v", err)
	}

	if _, err := s.GetItem(ctx, other.ID, st.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetItem of foreign item err = %v", err)
	}
	if list, err := s.ListItems(ctx, rd.ID, KindPodcast); err != nil || len(list) != 1 || list[0].ID != pod.ID {
		t.Fatalf("ListItems podcasts = %v, %v", list, err)
	}
	if list, err := s.ListItems(ctx, rd.ID, ""); err != nil || len(list) != 2 {
		t.Fatalf("ListItems all = %v, %v", list, err)
	}

	upd := station("Radio One HD")
	upd.Proxy = true
	got, err := s.UpdateItem(ctx, rd.ID, st.ID, upd)
	if err != nil || got.Name != "Radio One HD" || !got.Proxy {
		t.Fatalf("UpdateItem = %+v, %v", got, err)
	}
	if _, err := s.UpdateItem(ctx, rd.ID, st.ID, podcast("Kind change")); !isInvalid(err) {
		t.Fatalf("kind change err = %v", err)
	}
	if _, err := s.UpdateItem(ctx, other.ID, st.ID, station("Hijack")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update of foreign item err = %v", err)
	}
	if err := s.DeleteItem(ctx, other.ID, st.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete of foreign item err = %v", err)
	}
	if err := s.DeleteItem(ctx, rd.ID, st.ID); err != nil {
		t.Fatalf("DeleteItem: %v", err)
	}
}

// A radio has at most MaxItems stations and podcasts together; another radio has its own limit.
func TestItemLimit(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rd := newRadio(t, s)

	var last Item
	for i := 0; i < MaxItems/2; i++ {
		if _, err := s.CreateItem(ctx, rd.ID, station("s")); err != nil {
			t.Fatalf("station %d: %v", i, err)
		}
		var err error
		if last, err = s.CreateItem(ctx, rd.ID, podcast("p")); err != nil {
			t.Fatalf("podcast %d: %v", i, err)
		}
	}
	if _, err := s.CreateItem(ctx, rd.ID, station("over")); !isInvalid(err) {
		t.Fatalf("item above the limit: err = %v, want ErrInvalid", err)
	}
	// an item of a full radio can be changed, and a deleted one makes room
	if _, err := s.UpdateItem(ctx, rd.ID, last.ID, podcast("new name")); err != nil {
		t.Errorf("update in a full radio: %v", err)
	}
	if err := s.DeleteItem(ctx, rd.ID, last.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateItem(ctx, rd.ID, station("again")); err != nil {
		t.Errorf("item after a delete: %v", err)
	}
}

// An import fills a radio up to MaxItems and lists the items it left out. An item the radio has already is no
// new one, so it is not left out.
func TestImportItemLimit(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rd := newRadio(t, s)
	if _, err := s.CreateItem(ctx, rd.ID, station("known")); err != nil {
		t.Fatal(err)
	}

	d := RadioDump{Format: radioFormatName, FormatVersion: radioFormatVersion}
	for i := range MaxItems + 1 {
		in := station(fmt.Sprint("s", i))
		if i == MaxItems {
			in.Name = "known"
		}
		d.Stations = append(d.Stations, DumpStation{ID: i + 1, Name: in.Name, URL: in.URL, Type: in.Type})
	}
	doc, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.ImportRadio(ctx, rd.ID, bytes.NewReader(doc), false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Stations != MaxItems-1 || len(res.Warnings) != 1 {
		t.Errorf("imported %d stations with %d warnings, want %d and 1", res.Stations, len(res.Warnings), MaxItems-1)
	}
}

func TestCategoryDeleteUncategorizesItems(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rd := newRadio(t, s)
	cat, err := s.CreateCategory(ctx, rd.ID, "Jazz", false)
	if err != nil {
		t.Fatal(err)
	}
	in := station("Jazz FM")
	in.CategoryID = &cat.ID
	it, err := s.CreateItem(ctx, rd.ID, in)
	if err != nil || it.CategoryID == nil {
		t.Fatalf("CreateItem = %+v, %v", it, err)
	}
	if err := s.DeleteCategory(ctx, rd.ID, cat.ID); err != nil {
		t.Fatal(err)
	}
	it, err = s.GetItem(ctx, rd.ID, it.ID)
	if err != nil || it.CategoryID != nil {
		t.Fatalf("after category delete: %+v, %v", it, err)
	}
}

func TestMergeTarget(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	a := newRadio(t, s)
	b := newRadio(t, s)
	c := newRadio(t, s)

	if target, err := s.GetMergeTarget(ctx, a.ID); err != nil || target != nil {
		t.Fatalf("initial merge = %v, %v", target, err)
	}
	if err := s.SetMergeTarget(ctx, a.ID, a.Code, nil); !isInvalid(err) {
		t.Fatalf("self merge err = %v", err)
	}
	if err := s.SetMergeTarget(ctx, a.ID, "ZNOPE", nil); !isInvalid(err) {
		t.Fatalf("unknown code err = %v", err)
	}

	if err := s.SetMergeTarget(ctx, a.ID, b.Code, nil); err != nil {
		t.Fatalf("SetMergeTarget: %v", err)
	}
	if target, err := s.GetMergeTarget(ctx, a.ID); err != nil || target == nil || target.Code != b.Code || target.ID != b.ID {
		t.Fatalf("GetMergeTarget = %+v, %v", target, err)
	}
	if id, err := s.ContentRadioID(ctx, a.ID); err != nil || id != b.ID {
		t.Fatalf("ContentRadioID(a) = %d, %v; want %d", id, err, b.ID)
	}
	if id, err := s.ContentRadioID(ctx, b.ID); err != nil || id != b.ID {
		t.Fatalf("ContentRadioID(b) = %d, %v", id, err)
	}

	// one hop only: b is a merge target, so it cannot merge itself into c
	if err := s.SetMergeTarget(ctx, b.ID, c.Code, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("merge of a target radio err = %v", err)
	}
	// a radio that already merges cannot be the target of another radio
	if err := s.SetMergeTarget(ctx, c.ID, a.Code, nil); !isInvalid(err) {
		t.Fatalf("target that merges err = %v", err)
	}

	if err := s.DeleteMergeTarget(ctx, a.ID); err != nil {
		t.Fatalf("DeleteMergeTarget: %v", err)
	}
	if err := s.DeleteMergeTarget(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v", err)
	}
	if id, err := s.ContentRadioID(ctx, a.ID); err != nil || id != a.ID {
		t.Fatalf("ContentRadioID after unmerge = %d, %v", id, err)
	}
	if _, err := s.ContentRadioID(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ContentRadioID missing radio err = %v", err)
	}
}

func TestFinishedEpisodes(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rd := newRadio(t, s)
	const u = "https://example.com/episode1.mp3"

	if err := s.SetFinished(ctx, rd.ID, u, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFinished(ctx, rd.ID, u, true); err != nil {
		t.Fatalf("second mark finished: %v", err)
	}
	set, err := s.FinishedURLs(ctx, rd.ID)
	if err != nil || !set[u] || len(set) != 1 {
		t.Fatalf("FinishedURLs = %v, %v", set, err)
	}
	if err := s.SetFinished(ctx, rd.ID, u, false); err != nil {
		t.Fatal(err)
	}
	if set, _ := s.FinishedURLs(ctx, rd.ID); set[u] {
		t.Fatal("episode still finished after unread")
	}
	if err := s.SetFinished(ctx, rd.ID, "javascript:x", true); !isInvalid(err) {
		t.Fatalf("invalid url err = %v", err)
	}
}

func TestMergeTargetMustBelongToOwner(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	alice, err := s.CreateUser(ctx, "alice", "hash", false)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := s.CreateUser(ctx, "bob", "hash", false)
	if err != nil {
		t.Fatal(err)
	}
	a, own, unclaimed, foreign := newRadio(t, s), newRadio(t, s), newRadio(t, s), newRadio(t, s)
	for _, c := range []struct {
		user int
		code string
	}{{alice.ID, a.Code}, {alice.ID, own.Code}, {bob.ID, foreign.Code}} {
		if _, err := s.ClaimRadio(ctx, c.user, c.code); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.SetMergeTarget(ctx, a.ID, unclaimed.Code, &alice.ID); !isInvalid(err) {
		t.Errorf("unclaimed target: err = %v, want invalid", err)
	}
	if err := s.SetMergeTarget(ctx, a.ID, foreign.Code, &alice.ID); !isInvalid(err) {
		t.Errorf("foreign target: err = %v, want invalid", err)
	}
	if err := s.SetMergeTarget(ctx, a.ID, own.Code, &alice.ID); err != nil {
		t.Errorf("own target: %v", err)
	}
}

func TestCategoryLimit(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rd := newRadio(t, s)
	for i := range MaxCategories {
		if _, err := s.CreateCategory(ctx, rd.ID, fmt.Sprint("c", i), false); err != nil {
			t.Fatalf("category %d: %v", i, err)
		}
	}
	if _, err := s.CreateCategory(ctx, rd.ID, "over", false); !isInvalid(err) {
		t.Errorf("category above the limit: err = %v, want ErrInvalid", err)
	}
	if _, err := s.CreateCategory(ctx, newRadio(t, s).ID, "other radio", false); err != nil {
		t.Errorf("category of another radio: %v", err)
	}
}

// A radio keeps the episodes finished last, also after an export and an import.
func TestFinishedLimit(t *testing.T) {
	old := maxFinished
	maxFinished = 3
	defer func() { maxFinished = old }()
	ctx := context.Background()
	s, _ := openTemp(t)
	rd, other := newRadio(t, s), newRadio(t, s)
	if err := s.SetFinished(ctx, other.ID, "http://e.org/other", true); err != nil {
		t.Fatal(err)
	}
	finish := func(radioID int, names ...string) {
		t.Helper()
		for _, n := range names {
			if err := s.SetFinished(ctx, radioID, "http://e.org/"+n, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	expect := func(radioID int, names ...string) {
		t.Helper()
		set, err := s.FinishedURLs(ctx, radioID)
		if err != nil || len(set) != len(names) {
			t.Fatalf("finished = %v, %v, want %v", set, err, names)
		}
		for _, n := range names {
			if !set["http://e.org/"+n] {
				t.Errorf("%s is not finished: %v", n, set)
			}
		}
	}
	finish(rd.ID, "z", "y", "x", "a")
	expect(rd.ID, "y", "x", "a")
	expect(other.ID, "other")

	doc := exportJSON(t, s, rd.ID)
	copied := newRadio(t, s)
	if _, err := s.ImportRadio(ctx, copied.ID, bytes.NewReader(doc), true); err != nil {
		t.Fatal(err)
	}
	finish(copied.ID, "b")
	expect(copied.ID, "x", "a", "b")
}
