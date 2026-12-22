package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAddListPersist(t *testing.T) {
	root := t.TempDir()
	pics := filepath.Join(root, "pics")
	os.Mkdir(pics, 0o755)
	touch(t, filepath.Join(pics, "a.JPG"))
	touch(t, filepath.Join(pics, "b.png"))
	touch(t, filepath.Join(pics, "notes.txt"))
	os.Mkdir(filepath.Join(pics, "sub.jpg"), 0o755) // a directory, not an image

	file := filepath.Join(root, "data", "folders.json")
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add(pics); err != nil {
		t.Fatal(err)
	}

	// Reopen: the folder comes back from the file.
	s, err = Open(file)
	if err != nil {
		t.Fatal(err)
	}
	got := s.List()
	if len(got) != 1 {
		t.Fatalf("List() = %d folders, want 1", len(got))
	}
	f := got[0]
	if !f.Readable || !f.Writable || f.Error != "" || f.ImageCount != 2 || f.Name != "pics" || f.AddedAt.IsZero() {
		t.Fatalf("folder = %+v", f)
	}
}

func TestAddSkipsDuplicatesAndNested(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	child := filepath.Join(parent, "child")
	os.MkdirAll(child, 0o755)

	s, _ := Open(filepath.Join(root, "folders.json"))
	if err := s.Add(child, child); err != nil {
		t.Fatal(err)
	}
	if n := len(s.List()); n != 1 {
		t.Fatalf("after adding child twice: %d folders, want 1", n)
	}
	// Adding the parent replaces the child it holds.
	if err := s.Add(parent); err != nil {
		t.Fatal(err)
	}
	if got := s.List(); len(got) != 1 || got[0].Path != parent {
		t.Fatalf("after adding parent: %+v", got)
	}
	// A folder inside one already granted is not added again.
	if err := s.Add(child); err != nil {
		t.Fatal(err)
	}
	if n := len(s.List()); n != 1 {
		t.Fatalf("after adding child of parent: %d folders, want 1", n)
	}
}

func TestAddRejectsFilesAndMissing(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "x.jpg")
	touch(t, file)
	s, _ := Open(filepath.Join(root, "folders.json"))
	if err := s.Add(file); err == nil {
		t.Fatal("Add(file) succeeded")
	}
	if err := s.Add(filepath.Join(root, "missing")); err == nil {
		t.Fatal("Add(missing) succeeded")
	}
}

func TestRemoveAndUnreadable(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "locked")
	os.Mkdir(dir, 0o755)

	s, _ := Open(filepath.Join(root, "folders.json"))
	if err := s.Add(dir); err != nil {
		t.Fatal(err)
	}

	if os.Getuid() != 0 { // root reads anything
		os.Chmod(dir, 0o000)
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
		if f := s.List()[0]; f.Readable || f.Writable || f.Error == "" {
			t.Fatalf("unreadable folder = %+v", f)
		}
		os.Chmod(dir, 0o755)
	}

	os.Remove(dir)
	if f := s.List()[0]; f.Readable || f.Writable || f.Error == "" {
		t.Fatalf("missing folder = %+v", f)
	}

	if err := s.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if n := len(s.List()); n != 0 {
		t.Fatalf("after Remove: %d folders", n)
	}
}

func TestReadOnlyFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anything")
	}
	dir := t.TempDir()
	touch(t, filepath.Join(dir, "a.jpg"))
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	f := Check(dir)
	if !f.Readable || f.Writable || f.Error == "" || f.ImageCount != 1 {
		t.Fatalf("read-only folder = %+v", f)
	}
}

func TestProbeLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	if f := Check(dir); !f.Writable {
		t.Fatalf("folder = %+v", f)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("probe left %v", entries)
	}
}

func TestAddIsAllOrNothing(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "parent", "child")
	os.MkdirAll(child, 0o755)
	file := filepath.Join(root, "folders.json")
	s, _ := Open(file)
	if err := s.Add(child); err != nil {
		t.Fatal(err)
	}

	// The parent would replace the child, but the second path is bad.
	if err := s.Add(filepath.Dir(child), filepath.Join(root, "missing")); err == nil {
		t.Fatal("Add with a missing folder succeeded")
	}
	reopened, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Store{s, reopened} {
		if got := s.List(); len(got) != 1 || got[0].Path != child {
			t.Fatalf("after failed Add: %+v", got)
		}
	}
}

func TestFailedSaveKeepsStore(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	os.Mkdir(a, 0o755)
	os.Mkdir(b, 0o755)
	data := filepath.Join(root, "data")
	s, _ := Open(filepath.Join(data, "folders.json"))
	if err := s.Add(a); err != nil {
		t.Fatal(err)
	}
	// A file where the data directory was makes saving fail.
	os.RemoveAll(data)
	touch(t, data)

	if err := s.Add(b); err == nil {
		t.Fatal("Add succeeded without saving")
	}
	if err := s.Remove(a); err == nil {
		t.Fatal("Remove succeeded without saving")
	}
	if got := s.List(); len(got) != 1 || got[0].Path != a {
		t.Fatalf("after failed saves: %+v", got)
	}
}

func TestOpenCorruptFile(t *testing.T) {
	for _, content := range []string{`[{"path":`, "", `[{"path":"/x"},{"path":1}]`} {
		root := t.TempDir()
		file := filepath.Join(root, "folders.json")
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := Open(file)
		if err != nil {
			t.Fatalf("Open(%q): %v", content, err)
		}
		if s.Notice() == "" || len(s.List()) != 0 {
			t.Fatalf("Open(%q): notice %q, folders %+v", content, s.Notice(), s.List())
		}
		if got, _ := os.ReadFile(file); string(got) != content {
			t.Fatalf("Open changed the file: %q, want %q", got, content)
		}

		// Saving a new list backs the file up and clears the notice.
		if err := s.Add(root); err != nil {
			t.Fatal(err)
		}
		if s.Notice() != "" {
			t.Fatalf("notice after saving: %q", s.Notice())
		}
		backups, _ := filepath.Glob(file + ".corrupt-*")
		if len(backups) != 1 {
			t.Fatalf("backups = %v, want 1", backups)
		}
		if got, _ := os.ReadFile(backups[0]); string(got) != content {
			t.Fatalf("backup = %q, want %q", got, content)
		}
		s, err = Open(file)
		if err != nil || s.Notice() != "" || len(s.List()) != 1 {
			t.Fatalf("reopened: %v, %+v", err, s)
		}
	}
}

func TestListDoesNotWriteAgain(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "pics")
	os.Mkdir(dir, 0o755)
	s, _ := Open(filepath.Join(root, "folders.json"))
	if err := s.Add(dir); err != nil {
		t.Fatal(err)
	}
	s.List() // the first one probes

	// Creating a file in the folder would change its modification time.
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	modTime := func() time.Time {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		return info.ModTime()
	}
	if f := s.List()[0]; !f.Writable || !modTime().Equal(old) {
		t.Fatalf("List wrote to the folder: %+v, modified %v", f, modTime())
	}
	if f := s.Recheck()[0]; !f.Writable || modTime().Equal(old) {
		t.Fatalf("Recheck did not probe: %+v", f)
	}
}
