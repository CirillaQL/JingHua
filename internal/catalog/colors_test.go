package catalog

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
)

// colors returns the color of every tag.
func (f *fixture) colors() map[string]int64 {
	f.t.Helper()
	tags, err := f.Tags()
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string]int64{}
	for _, t := range tags {
		out[t.Name] = t.Color
	}
	return out
}

// distinct returns how many colors there are in colors.
func distinct(colors map[string]int64) int {
	seen := map[int64]bool{}
	for _, c := range colors {
		seen[c] = true
	}
	return len(seen)
}

func TestNewTagsHaveRandomColors(t *testing.T) {
	first := map[int64]bool{}
	for range 20 {
		f := newFixture(t)
		f.add("pics/a.jpg", "cat")
		first[f.colors()["cat"]] = true
	}
	if len(first) < 2 {
		t.Error("the first tag always has the same color")
	}

	// None comes twice while there are others, however the tags are made.
	f := newFixture(t)
	for i := range len(Palette) {
		name := fmt.Sprint("tag", i)
		if i%2 == 0 {
			f.add("pics/a.jpg", name)
		} else if err := f.CreateTag(name, 0, AnyColor); err != nil {
			t.Fatal(err)
		}
	}
	before := f.colors()
	if n := distinct(before); n != len(Palette) {
		t.Errorf("%d tags have %d colors", len(Palette), n)
	}
	// Given to another image, a tag keeps its own.
	f.add("pics/b.jpg", "tag0", "TAG1")
	if after := f.colors(); after["tag0"] != before["tag0"] || after["tag1"] != before["tag1"] {
		t.Errorf("colors changed from %v to %v", before, after)
	}
}

func TestSetTagColor(t *testing.T) {
	f := newFixture(t)
	if err := f.CreateTag("cat", 0, 0x123456); err != nil {
		t.Fatal(err)
	}
	if c := f.colors()["cat"]; c != 0x123456 {
		t.Errorf("created with color %#x, want 0x123456", c)
	}
	f.add("pics/a.jpg", "dog")
	if err := f.SetTagColor("DOG", 0xffffff); err != nil {
		t.Fatal(err)
	}
	for _, c := range []int64{-2, 0x1000000} {
		if f.SetTagColor("dog", c) == nil || f.CreateTag("new", 0, c) == nil {
			t.Errorf("color %d was taken", c)
		}
	}
	if err := f.SetTagColor("gone", 1); err == nil {
		t.Error("a missing tag was given a color")
	}

	// It stays as the tag is renamed, or another merged into it.
	if _, err := f.RenameTag("dog", "hound", false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.RenameTag("cat", "hound", true); err != nil {
		t.Fatal(err)
	}
	if got := f.colors(); len(got) != 1 || got["hound"] != 0xffffff {
		t.Errorf("colors = %v, want hound: 0xffffff", got)
	}
}

// The tags of a database from before colors are given some.
func TestMigrateGivesColors(t *testing.T) {
	f := newFixture(t)
	db, err := sqlite.Open(context.Background(), filepath.Join(f.root, "data", "catalog.db"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	statements := slices.Concat(migrations[0], migrations[1])
	for i := range 2 * len(Palette) {
		statements = append(statements, fmt.Sprintf("INSERT INTO tags (name) VALUES ('tag%d')", i))
	}
	for _, sql := range append(statements, "PRAGMA user_version = 2") {
		if _, err := db.Execute(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	got := f.colors()
	if len(got) != 2*len(Palette) || distinct(got) != len(Palette) {
		t.Errorf("colors = %v", got)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for name, c := range f.colors() {
		if got[name] != c {
			t.Errorf("%s changed from %d to %d when opened again", name, got[name], c)
		}
	}
}

// A color that was one of 12 stays that one, now any may be picked.
func TestMigrateKeepsColors(t *testing.T) {
	f := newFixture(t)
	db, err := sqlite.Open(context.Background(), filepath.Join(f.root, "data", "catalog.db"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	statements := slices.Concat(migrations[0], migrations[1], migrations[2])
	for i := range Palette {
		statements = append(statements, fmt.Sprintf("INSERT INTO tags (name, color) VALUES ('tag%d', %d)", i, i))
	}
	for _, sql := range append(statements, "PRAGMA user_version = 3") {
		if _, err := db.Execute(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	got := f.colors()
	for i, want := range Palette {
		if c := got[fmt.Sprint("tag", i)]; c != want {
			t.Errorf("color %d became %#x, want %#x", i, c, want)
		}
	}
}
