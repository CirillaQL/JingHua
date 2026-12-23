package catalog

import (
	"context"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CirillaQL/JingHua/internal/library"
	"github.com/egoist/mygo/plugins/sqlite"
)

type fixture struct {
	*Catalog
	t    *testing.T
	root string // holds pics, which is granted
	pics string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{t: t, root: root, pics: filepath.Join(root, "pics")}
	f.write("pics/a.jpg", "image a")
	f.write("pics/b.jpg", "image b")
	store, err := library.Open(filepath.Join(root, "data", "folders.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Add(f.pics); err != nil {
		t.Fatal(err)
	}
	f.Catalog = New(filepath.Join(root, "data", "catalog.db"), store)
	t.Cleanup(func() { f.Close() })
	return f
}

func (f *fixture) path(name string) string { return filepath.Join(f.root, filepath.FromSlash(name)) }

func (f *fixture) write(name, data string) {
	f.t.Helper()
	p := f.path(name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) move(from, to string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(f.path(to)), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Rename(f.path(from), f.path(to)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) add(name string, tags ...string) {
	f.t.Helper()
	for _, tag := range tags {
		if _, err := f.AddTag(f.path(name), tag); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) want(name string, tags ...string) {
	f.t.Helper()
	got, err := f.ImageTags(f.path(name))
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	if !slices.Equal(got, tags) {
		f.t.Fatalf("tags of %s = %q, want %q", name, got, tags)
	}
}

func TestTags(t *testing.T) {
	f := newFixture(t)
	f.want("pics/a.jpg")
	f.add("pics/a.jpg", "  Cat ", "猫  咪", "cat")
	f.add("pics/b.jpg", "CAT")
	f.want("pics/a.jpg", "Cat", "猫 咪")
	f.want("pics/b.jpg", "Cat")

	// They come back from the file.
	f.Close()
	tags, err := f.uncolored()
	if err != nil || !slices.Equal(tags, []uncolored{{"Cat", 2, 0}, {"猫 咪", 1, 0}}) {
		t.Fatalf("Tags() = %v, %v", tags, err)
	}

	if _, err := f.RemoveTag(f.path("pics/a.jpg"), "猫 咪"); err != nil {
		t.Fatal(err)
	}
	f.want("pics/a.jpg", "Cat")
	if tags, _ := f.uncolored(); !slices.Equal(tags, []uncolored{{"Cat", 2, 0}}) {
		t.Fatalf("an unused tag stays: %v", tags)
	}
}

func TestBadTagsAndPaths(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"", " \t", "a\x00b", strings.Repeat("长", maxTagLength+1)} {
		if _, err := f.AddTag(f.path("pics/a.jpg"), name); err == nil {
			t.Errorf("AddTag(%q) succeeded", name)
		}
	}
	f.write("private/x.jpg", "x")
	if _, err := f.AddTag(f.path("private/x.jpg"), "t"); !errors.Is(err, library.ErrNotGranted) {
		t.Errorf("tagging outside the granted folders: %v", err)
	}
	if _, err := f.AddTag(f.path("pics/missing.jpg"), "t"); err == nil {
		t.Error("tagging a missing image succeeded")
	}
}

func TestReconcileCreatesNothing(t *testing.T) {
	f := newFixture(t)
	l, _ := f.store.Browse(f.pics)
	if err := f.Reconcile(l.Images); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.file); err == nil {
		t.Fatal("browsing created the database")
	}
}

func TestMovedImageKeepsTags(t *testing.T) {
	f := newFixture(t)
	f.add("pics/a.jpg", "cat")
	f.move("pics/a.jpg", "pics/sub/renamed.jpg")

	// Browsing finds it, as the app does.
	l, err := f.store.Browse(f.path("pics/sub"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Reconcile(l.Images); err != nil {
		t.Fatal(err)
	}
	got, err := f.TagImages("cat")
	if err != nil || got.Missing != 0 || len(got.Images) != 1 || got.Images[0].Path != f.path("pics/sub/renamed.jpg") {
		t.Fatalf("TagImages = %+v, %v", got, err)
	}
	f.Close()
	f.want("pics/sub/renamed.jpg", "cat")
}

func TestCopyTakesNoTags(t *testing.T) {
	f := newFixture(t)
	f.add("pics/a.jpg", "cat")
	f.write("pics/copy.jpg", "image a")
	f.want("pics/copy.jpg")
	f.want("pics/a.jpg", "cat")
}

func TestCaseOnlyRename(t *testing.T) {
	f := newFixture(t)
	f.add("pics/a.jpg", "cat")
	f.move("pics/a.jpg", "pics/A.JPG")
	f.want("pics/A.JPG", "cat")
}

func TestEditedImageKeepsTags(t *testing.T) {
	f := newFixture(t)
	f.add("pics/a.jpg", "cat")
	f.write("pics/a.jpg", "image a, edited")
	f.want("pics/a.jpg", "cat")
	// It is known by its new content from then on.
	f.move("pics/a.jpg", "pics/c.jpg")
	f.want("pics/c.jpg", "cat")
}

// A disk that goes away and comes back must find its tags again, even if a
// copy of its image was seen meanwhile.
func TestDisconnectedDiskKeepsTags(t *testing.T) {
	f := newFixture(t)
	f.write("nas/n.jpg", "image n")
	if err := f.store.Add(f.path("nas")); err != nil {
		t.Fatal(err)
	}
	f.add("nas/n.jpg", "cat")

	f.move("nas", "unplugged")
	f.write("pics/copy.jpg", "image n")
	f.want("pics/copy.jpg", "cat")
	if got, _ := f.TagImages("cat"); got.Missing != 1 || len(got.Images) != 1 {
		t.Fatalf("while disconnected: %+v", got)
	}

	f.move("unplugged", "nas")
	f.want("nas/n.jpg", "cat")
	f.want("pics/copy.jpg", "cat")
}

func TestNewerDatabaseIsLeftAlone(t *testing.T) {
	f := newFixture(t)
	db, err := sqlite.Open(context.Background(), f.file, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(context.Background(), "PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := f.Tags(); err == nil {
		t.Fatal("a newer database opened")
	}
}

func TestExportXMP(t *testing.T) {
	f := newFixture(t)
	a, b := f.path("pics/a.jpg"), f.path("pics/b.jpg")
	f.add("pics/a.jpg", "R&B <1>", "猫")
	before, _ := os.Stat(a)

	got, err := f.ExportXMP([]string{a, b})
	if err != nil || got.Written != 1 || len(got.Kept)+len(got.Failed) != 0 {
		t.Fatalf("ExportXMP = %+v, %v", got, err)
	}
	keywords := func() []string {
		data, err := os.ReadFile(a + ".xmp")
		if err != nil {
			t.Fatal(err)
		}
		var x struct {
			Tags []string `xml:"RDF>Description>subject>Bag>li"`
		}
		if err := xml.Unmarshal(data, &x); err != nil {
			t.Fatalf("%v\n%s", err, data)
		}
		return x.Tags
	}
	if k := keywords(); !slices.Equal(k, []string{"R&B <1>", "猫"}) {
		t.Fatalf("keywords = %q", k)
	}
	if _, err := os.Stat(b + ".xmp"); err == nil {
		t.Fatal("an image without tags got an XMP file")
	}
	data, _ := os.ReadFile(a)
	if after, _ := os.Stat(a); string(data) != "image a" || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("the image changed")
	}

	// Its own file is brought up to date, also when no tags are left.
	for _, tag := range []string{"猫", "R&B <1>"} {
		if _, err := f.RemoveTag(a, tag); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := f.ExportXMP([]string{a}); got.Written != 1 || len(keywords()) != 0 {
		t.Fatalf("after removing the tags: %+v, %q", got, keywords())
	}

	// Another program's file stays as it is.
	f.add("pics/b.jpg", "dog")
	f.write("pics/b.jpg.xmp", `<x:xmpmeta x:xmptk="Other">edits</x:xmpmeta>`)
	got, _ = f.ExportXMP([]string{b, f.path("pics/missing.jpg")})
	if got.Written != 0 || !slices.Equal(got.Kept, []string{"b.jpg"}) || !slices.Equal(got.Failed, []string{"missing.jpg"}) || got.Error == "" {
		t.Fatalf("ExportXMP = %+v", got)
	}
	if data, _ := os.ReadFile(b + ".xmp"); !strings.Contains(string(data), "edits") {
		t.Fatal("another program's XMP file was replaced")
	}
	if left, _ := filepath.Glob(filepath.Join(f.pics, ".jinghua-*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// uncolored is a Tag without its color, which is random.
type uncolored struct {
	Name         string
	Count, Group int64
}

func (f *fixture) uncolored() ([]uncolored, error) {
	tags, err := f.Tags()
	var out []uncolored
	for _, t := range tags {
		if t.Color < 0 || t.Color > 0xffffff {
			f.t.Errorf("%s has color %#x", t.Name, t.Color)
		}
		out = append(out, uncolored{t.Name, t.Count, t.Group})
	}
	return out, err
}

func (f *fixture) wantTags(tags ...uncolored) {
	f.t.Helper()
	got, err := f.uncolored()
	if err != nil {
		f.t.Fatal(err)
	}
	if !slices.Equal(got, tags) {
		f.t.Fatalf("tags = %v, want %v", got, tags)
	}
}

func TestRenameTag(t *testing.T) {
	f := newFixture(t)
	f.add("pics/a.jpg", "cat", "pet")
	f.add("pics/b.jpg", "cat")

	if got, err := f.RenameTag("cat", "  big   cat ", false); err != nil || got != (Renamed{Name: "big cat"}) {
		t.Fatalf("rename: %+v, %v", got, err)
	}
	f.want("pics/a.jpg", "big cat", "pet")
	f.want("pics/b.jpg", "big cat")

	// Only the case: the same tag, no conflict.
	if got, err := f.RenameTag("big cat", "Big Cat", false); err != nil || got != (Renamed{Name: "Big Cat"}) {
		t.Fatalf("change of case: %+v, %v", got, err)
	}
	f.wantTags(uncolored{"Big Cat", 2, 0}, uncolored{"pet", 1, 0})

	for _, to := range []string{"", " ", "a\x00b", strings.Repeat("x", maxTagLength+1)} {
		if _, err := f.RenameTag("pet", to, true); err == nil {
			t.Errorf("RenameTag to %q succeeded", to)
		}
	}
	if _, err := f.RenameTag("gone", "new", false); err == nil {
		t.Error("RenameTag of a missing tag succeeded")
	}
	f.wantTags(uncolored{"Big Cat", 2, 0}, uncolored{"pet", 1, 0})
}

func TestMergeTags(t *testing.T) {
	f := newFixture(t)
	f.add("pics/a.jpg", "Cat", "kitty")
	f.add("pics/b.jpg", "kitty")
	// As if a model gave a.jpg the tag that stays.
	if _, err := f.db.Execute(context.Background(), `UPDATE image_tags SET origin = 'ai'
		WHERE tag_id = (SELECT id FROM tags WHERE name = 'Cat')`); err != nil {
		t.Fatal(err)
	}

	if got, err := f.RenameTag("kitty", "CAT", false); err != nil || got != (Renamed{Name: "Cat", Conflict: true}) {
		t.Fatalf("conflict: %+v, %v", got, err)
	}
	f.wantTags(uncolored{"Cat", 1, 0}, uncolored{"kitty", 2, 0})

	if got, err := f.RenameTag("kitty", "CAT", true); err != nil || got != (Renamed{Name: "Cat"}) {
		t.Fatalf("merge: %+v, %v", got, err)
	}
	f.wantTags(uncolored{"Cat", 2, 0})
	f.want("pics/a.jpg", "Cat")
	f.want("pics/b.jpg", "Cat")
	rows, err := f.db.Query(context.Background(), "SELECT count(*) FROM image_tags WHERE origin = 'manual'")
	if err != nil || rows.Values[0][0] != int64(2) {
		t.Fatalf("the user's own tags: %v, %v", rows.Values, err)
	}
}

func TestDeleteTag(t *testing.T) {
	f := newFixture(t)
	f.add("pics/a.jpg", "cat", "pet")
	f.add("pics/b.jpg", "cat")
	for range 2 { // the second time, it is gone
		if err := f.DeleteTag("cat"); err != nil {
			t.Fatal(err)
		}
	}
	f.wantTags(uncolored{"pet", 1, 0})
	f.want("pics/a.jpg", "pet")
	f.want("pics/b.jpg")
	f.add("pics/b.jpg", "cat")
	f.wantTags(uncolored{"cat", 1, 0}, uncolored{"pet", 1, 0})
}

func TestTagsOfImages(t *testing.T) {
	f := newFixture(t)
	a, b := f.path("pics/a.jpg"), f.path("pics/b.jpg")
	if got, err := f.TagsOfImages([]string{a}); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("without tags: %v, %v", got, err)
	}
	f.add("pics/a.jpg", "pet", "cat")
	f.add("pics/b.jpg", "cat")
	got, err := f.TagsOfImages([]string{a, f.path("pics/none.jpg")})
	if err != nil || len(got) != 1 || !slices.Equal(got[a], []string{"cat", "pet"}) {
		t.Fatalf("tags of a.jpg: %v, %v", got, err)
	}
	if got, err := f.TagsOfImages([]string{a, b}); err != nil || len(got) != 2 || !slices.Equal(got[b], []string{"cat"}) {
		t.Fatalf("tags of both: %v, %v", got, err)
	}
}

func TestAddTags(t *testing.T) {
	f := newFixture(t)
	f.add("pics/a.jpg", "cat")
	f.write("private/c.jpg", "image c")
	a, b := f.path("pics/a.jpg"), f.path("pics/b.jpg")

	if _, err := f.AddTags([]string{a, b}, []string{"new", " "}); err == nil {
		t.Fatal("an empty tag was added")
	}
	f.wantTags(uncolored{"cat", 1, 0})

	got, err := f.AddTags([]string{a, f.path("pics/gone.jpg"), f.path("private/c.jpg"), b}, []string{"CAT", " big  dog "})
	if err != nil || got.Tagged != 2 || !slices.Equal(got.Failed, []string{"gone.jpg", "c.jpg"}) || got.Error == "" {
		t.Fatalf("AddTags = %+v, %v", got, err)
	}
	f.want("pics/a.jpg", "big dog", "cat")
	f.want("pics/b.jpg", "big dog", "cat")
	f.wantTags(uncolored{"big dog", 2, 0}, uncolored{"cat", 2, 0})
}
