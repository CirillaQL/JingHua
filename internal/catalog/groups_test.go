package catalog

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
)

func (f *fixture) group(name string) int64 {
	f.t.Helper()
	g, err := f.CreateGroup(name)
	if err != nil {
		f.t.Fatal(err)
	}
	return g.ID
}

func (f *fixture) wantGroups(groups ...Group) {
	f.t.Helper()
	got, err := f.Groups()
	if err != nil {
		f.t.Fatal(err)
	}
	if !slices.Equal(got, groups) {
		f.t.Fatalf("groups = %v, want %v", got, groups)
	}
}

func TestGroups(t *testing.T) {
	f := newFixture(t)
	f.wantGroups()
	animals, places := f.group(" Animals "), f.group("Places")
	f.wantGroups(Group{animals, "Animals"}, Group{places, "Places"})

	for _, name := range []string{"", "ANIMALS"} {
		if _, err := f.CreateGroup(name); err == nil {
			t.Errorf("CreateGroup(%q) succeeded", name)
		}
	}
	if err := f.RenameGroup(places, "animals"); err == nil {
		t.Error("a name in use was given again")
	}
	if err := f.RenameGroup(99, "x"); err == nil {
		t.Error("a missing group was renamed")
	}
	if err := f.RenameGroup(animals, "animals"); err != nil {
		t.Errorf("change of case: %v", err)
	}

	if err := f.CreateTag("cat", animals, AnyColor); err != nil {
		t.Fatal(err)
	}
	f.add("pics/a.jpg", "cat")
	if err := f.DeleteGroup(animals); err != nil {
		t.Fatal(err)
	}
	f.wantGroups(Group{places, "Places"})
	f.wantTags(uncolored{"cat", 1, 0})
	f.want("pics/a.jpg", "cat")
}

func TestCreateTag(t *testing.T) {
	f := newFixture(t)
	animals := f.group("Animals")
	if err := f.CreateTag("  big  cat ", animals, AnyColor); err != nil {
		t.Fatal(err)
	}
	if err := f.CreateTag("dog", 0, AnyColor); err != nil {
		t.Fatal(err)
	}
	f.wantTags(uncolored{"big cat", 0, animals}, uncolored{"dog", 0, 0})
	for _, name := range []string{"", "DOG"} {
		if err := f.CreateTag(name, 0, AnyColor); err == nil {
			t.Errorf("CreateTag(%q, AnyColor) succeeded", name)
		}
	}
	if err := f.CreateTag("new", 99, AnyColor); err == nil {
		t.Error("a tag was made in a missing group")
	}

	// One made here stays without images; one only typed at an image goes.
	f.add("pics/a.jpg", "Dog", "typed")
	for _, name := range []string{"dog", "typed"} {
		if _, err := f.RemoveTag(f.path("pics/a.jpg"), name); err != nil {
			t.Fatal(err)
		}
	}
	f.wantTags(uncolored{"big cat", 0, animals}, uncolored{"dog", 0, 0})
}

func TestSetTagGroup(t *testing.T) {
	f := newFixture(t)
	animals, pets := f.group("Animals"), f.group("Pets")
	f.add("pics/a.jpg", "cat", "kitty")
	for _, g := range []int64{animals, 0, pets} {
		if err := f.SetTagGroup("CAT", g); err != nil {
			t.Fatal(err)
		}
		f.wantTags(uncolored{"cat", 1, g}, uncolored{"kitty", 1, 0})
	}
	if err := f.SetTagGroup("gone", animals); err == nil {
		t.Error("a missing tag was put in a group")
	}
	if err := f.SetTagGroup("cat", 99); err == nil {
		t.Error("a tag was put in a missing group")
	}

	// Merged into a tag without a group, it brings its own.
	if _, err := f.RenameTag("cat", "kitty", true); err != nil {
		t.Fatal(err)
	}
	f.wantTags(uncolored{"kitty", 1, pets})
	// Merged into one with a group, it does not.
	if err := f.CreateTag("lion", animals, AnyColor); err != nil {
		t.Fatal(err)
	}
	if _, err := f.RenameTag("kitty", "lion", true); err != nil {
		t.Fatal(err)
	}
	f.wantTags(uncolored{"lion", 1, animals})
}

// A database of the first version keeps its tags as it is brought up to date.
func TestMigrateFromFirstVersion(t *testing.T) {
	f := newFixture(t)
	db, err := sqlite.Open(context.Background(), filepath.Join(f.root, "data", "catalog.db"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range append(slices.Clone(migrations[0]),
		"INSERT INTO images VALUES (1, '/gone/a.jpg', 1, 1, 'x')",
		"INSERT INTO tags VALUES (1, 'cat')",
		"INSERT INTO image_tags (image_id, tag_id) VALUES (1, 1)",
		"PRAGMA user_version = 1") {
		if _, err := db.Execute(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	f.wantTags(uncolored{"cat", 1, 0})
	f.wantGroups()
	if err := f.SetTagGroup("cat", f.group("Animals")); err != nil {
		t.Fatal(err)
	}
}
