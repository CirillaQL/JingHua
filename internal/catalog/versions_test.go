package catalog

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/CirillaQL/JingHua/internal/edit"
	"github.com/CirillaQL/JingHua/internal/library"
	"github.com/egoist/mygo/plugins/sqlite"
)

var turn = edit.Change{Turns: 1, Crop: edit.Crop{Width: 1, Height: 1}}

// png writes an image of its own, by shade.
func (f *fixture) png(name string, shade uint8) {
	f.t.Helper()
	img := image.NewGray(image.Rect(0, 0, 3, 2))
	img.SetGray(0, 0, color.Gray{Y: shade})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		f.t.Fatal(err)
	}
	f.write(name, b.String())
}

func (f *fixture) edit(name string) string {
	f.t.Helper()
	img, err := f.store.Image(f.path(name))
	if err != nil {
		f.t.Fatal(err)
	}
	made, err := f.Edit(img, turn)
	if err != nil {
		f.t.Fatalf("editing %s: %v", name, err)
	}
	return made.Name
}

// shows checks which images a folder shows, and how many versions each has.
func (f *fixture) shows(dir string, want map[string]int) {
	f.t.Helper()
	l, err := f.store.Browse(f.path(dir))
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.Reconcile(l.Images); err != nil {
		f.t.Fatal(err)
	}
	images, err := f.Collapse(l.Images)
	if err != nil {
		f.t.Fatal(err)
	}
	got := map[string]int{}
	for _, i := range images {
		got[i.Name] = i.Versions
	}
	if len(got) != len(want) {
		f.t.Fatalf("%s shows %v, want %v", dir, got, want)
	}
	for name, n := range want {
		if v, ok := got[name]; !ok || v != n {
			f.t.Fatalf("%s shows %v, want %v", dir, got, want)
		}
	}
}

func (f *fixture) versions(name string) (names []string, current string) {
	f.t.Helper()
	all, err := f.Versions(f.path(name))
	if err != nil {
		f.t.Fatal(err)
	}
	for _, v := range all {
		names = append(names, v.Image.Name)
		if v.Current {
			current += v.Image.Name
		}
	}
	return names, current
}

func (f *fixture) wantVersions(name, current string, want ...string) {
	f.t.Helper()
	if got, now := f.versions(name); !slices.Equal(got, want) || now != current {
		f.t.Fatalf("versions of %s = %v, current %q; want %v, %q", name, got, now, want, current)
	}
}

func (f *fixture) counts() map[string][2]int64 {
	f.t.Helper()
	tags, err := f.Tags()
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string][2]int64{}
	for _, t := range tags {
		out[t.Name] = [2]int64{t.Count, t.Others}
	}
	return out
}

// newVersions returns a folder p with only a.png.
func newVersions(t *testing.T) *fixture {
	f := newFixture(t)
	f.png("pics/p/a.png", 1)
	return f
}

func TestEdit(t *testing.T) {
	f := newVersions(t)
	before, _ := os.ReadFile(f.path("pics/p/a.png"))
	f.wantVersions("pics/p/a.png", "")
	f.add("pics/p/a.png", "cat")

	if name := f.edit("pics/p/a.png"); name != "a_v1.png" {
		t.Fatalf("the version is %s", name)
	}
	f.want("pics/p/a_v1.png", "cat")
	f.shows("pics/p", map[string]int{"a_v1.png": 2})

	// Tags go their own ways, and a version of a version has the original's.
	f.add("pics/p/a_v1.png", "dog")
	if name := f.edit("pics/p/a_v1.png"); name != "a_v2.png" {
		t.Fatalf("the version is %s", name)
	}
	f.want("pics/p/a.png", "cat")
	f.want("pics/p/a_v1.png", "cat", "dog")
	f.want("pics/p/a_v2.png", "cat")

	// Only the current one counts.
	if got := f.counts(); got["cat"] != [2]int64{1, 2} || got["dog"] != [2]int64{0, 1} {
		t.Errorf("counts = %v", got)
	}
	if got, _ := f.TagImages("dog"); len(got.Images) != 0 {
		t.Errorf("dog = %+v", got)
	}
	if err := f.UseVersion(f.path("pics/p/a_v1.png")); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.TagImages("dog"); len(got.Images) != 1 || got.Images[0].Name != "a_v1.png" || got.Images[0].Versions != 3 {
		t.Errorf("dog = %+v", got)
	}

	// All of it comes back from the file.
	f.Close()
	f.shows("pics/p", map[string]int{"a_v1.png": 3})
	f.wantVersions("pics/p/a.png", "a_v1.png", "a.png", "a_v1.png", "a_v2.png")
	all, _ := f.Versions(f.path("pics/p/a.png"))
	if v := all[2]; v.Number != 2 || v.From != 1 || v.Edit != "rotate" || all[0].From != -1 {
		t.Errorf("versions = %+v", all)
	}
	if after, _ := os.ReadFile(f.path("pics/p/a.png")); !bytes.Equal(before, after) {
		t.Error("the original was changed")
	}
}

func TestEditOverwritesNothing(t *testing.T) {
	f := newVersions(t)
	f.write("pics/p/a_v1.png", "another image")
	f.write("pics/p/a_v2.png", "tagged, then moved away")
	f.add("pics/p/a_v2.png", "kept")
	f.move("pics/p/a_v2.png", "elsewhere/x.png")
	if name := f.edit("pics/p/a.png"); name != "a_v3.png" {
		t.Errorf("the version is %s", name)
	}
	if data, _ := os.ReadFile(f.path("pics/p/a_v1.png")); string(data) != "another image" {
		t.Errorf("a file was overwritten: %q", data)
	}
	f.shows("pics/p", map[string]int{"a_v1.png": 0, "a_v3.png": 2})
	f.move("elsewhere/x.png", "pics/p/x.png")
	f.shows("pics/p", map[string]int{"a_v1.png": 0, "a_v3.png": 2, "x.png": 0})
	f.want("pics/p/x.png", "kept")
}

func TestEditRefused(t *testing.T) {
	f := newVersions(t)
	img, _ := f.store.Image(f.path("pics/p/a.png"))
	f.png("pics/p/a.png", 2)
	os.Chtimes(img.Path, img.ModTime.Add(1e9), img.ModTime.Add(1e9))
	if _, err := f.Edit(img, turn); err == nil {
		t.Error("an image changed since was edited")
	}
	if _, err := f.Edit(library.Image{Path: f.path("data/catalog.db")}, turn); err == nil {
		t.Error("a file outside the folders was edited")
	}
	broken, _ := f.store.Image(f.path("pics/a.jpg"))
	if _, err := f.Edit(broken, turn); err == nil {
		t.Error("a broken image was edited")
	}
	if os.Getuid() != 0 {
		dir := f.path("pics/p")
		os.Chmod(dir, 0o555)
		defer os.Chmod(dir, 0o755)
		img, _ = f.store.Image(img.Path)
		if _, err := f.Edit(img, turn); err == nil {
			t.Error("saved in a folder that is read-only")
		}
	}
	f.wantVersions("pics/p/a.png", "")
}

func TestVersionsMoved(t *testing.T) {
	f := newVersions(t)
	f.edit("pics/p/a.png")
	f.move("pics/p/a_v1.png", "pics/p/new name.png")
	f.shows("pics/p", map[string]int{"new name.png": 2})
	f.move("pics/p/a.png", "pics/q/a.png")
	// Each folder shows what it has.
	f.shows("pics/q", map[string]int{"a.png": 2})
	f.shows("pics/p", map[string]int{"new name.png": 2})
	f.wantVersions("pics/q/a.png", "new name.png", "a.png", "new name.png")
}

func TestVersionDeleted(t *testing.T) {
	f := newVersions(t)
	f.edit("pics/p/a.png")
	f.edit("pics/p/a.png")
	os.Remove(f.path("pics/p/a_v2.png"))
	f.shows("pics/p", map[string]int{"a_v1.png": 2})
	f.wantVersions("pics/p/a.png", "a_v1.png", "a.png", "a_v1.png")
	// Its number is not given again.
	if name := f.edit("pics/p/a.png"); name != "a_v3.png" {
		t.Errorf("the version is %s", name)
	}
	os.Remove(f.path("pics/p/a_v1.png"))
	os.Remove(f.path("pics/p/a_v3.png"))
	f.shows("pics/p", map[string]int{"a.png": 0})
}

// Changed by another program, a version is an image of its own.
func TestVersionChangedOutside(t *testing.T) {
	f := newVersions(t)
	f.add("pics/p/a.png", "cat")
	f.edit("pics/p/a.png")
	f.edit("pics/p/a_v1.png")
	f.png("pics/p/a_v2.png", 77)
	f.shows("pics/p", map[string]int{"a_v1.png": 2, "a_v2.png": 0})
	f.want("pics/p/a_v2.png", "cat")

	// The same content saved again is no change.
	data, _ := os.ReadFile(f.path("pics/p/a_v1.png"))
	f.write("pics/p/a_v1.png", string(data))
	f.shows("pics/p", map[string]int{"a_v1.png": 2, "a_v2.png": 0})

	// Without the original, the others go on.
	f.edit("pics/p/a_v1.png")
	f.png("pics/p/a.png", 88)
	f.shows("pics/p", map[string]int{"a.png": 0, "a_v2.png": 0, "a_v3.png": 2})
	if name := f.edit("pics/p/a_v3.png"); name != "a_v4.png" {
		t.Errorf("the version is %s", name)
	}
	// And one left alone is no version.
	f.png("pics/p/a_v3.png", 99)
	f.png("pics/p/a_v4.png", 111)
	f.shows("pics/p", map[string]int{"a.png": 0, "a_v1.png": 0, "a_v2.png": 0, "a_v3.png": 0, "a_v4.png": 0})
	f.Close()
	f.wantVersions("pics/p/a_v1.png", "")
}

// Found elsewhere while its disk is not connected, the current one stays so.
func TestVersionsOffline(t *testing.T) {
	f := newFixture(t)
	f.png("disk/a.png", 1)
	f.png("disk/keep.png", 2)
	if err := f.store.Add(f.path("disk")); err != nil {
		t.Fatal(err)
	}
	f.add("disk/a.png", "cat")
	f.edit("disk/a.png")
	data, _ := os.ReadFile(f.path("disk/a_v1.png"))
	f.move("disk", "unplugged")
	f.write("pics/p/copy.png", string(data))
	f.shows("pics/p", map[string]int{"copy.png": 0})
	if got, _ := f.TagImages("cat"); len(got.Images) != 1 || got.Missing != 0 {
		t.Errorf("cat = %+v", got)
	}
	f.move("unplugged", "disk")
	f.wantVersions("disk/a.png", "copy.png", "a.png", "a_v1.png", "copy.png")
}

// A database from before versions keeps its tags.
func TestMigrateVersions(t *testing.T) {
	f := newFixture(t)
	db, err := sqlite.Open(context.Background(), filepath.Join(f.root, "data", "catalog.db"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	statements := append(slices.Concat(migrations[:4]...),
		"INSERT INTO images VALUES (1, '"+f.path("pics/a.jpg")+"', 7, 0, '"+hashOf([]byte("image a"))+"')",
		"INSERT INTO tags (id, name) VALUES (1, 'cat')",
		"INSERT INTO image_tags (image_id, tag_id) VALUES (1, 1)",
		"PRAGMA user_version = 4")
	for _, sql := range statements {
		if _, err := db.Execute(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	f.want("pics/a.jpg", "cat")
	if got := f.counts(); got["cat"] != [2]int64{1, 0} {
		t.Errorf("counts = %v", got)
	}
}
