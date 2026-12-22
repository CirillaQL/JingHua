package library

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// newBrowseStore returns a store that grants root/pics, which holds images,
// a subfolder and things to leave out, next to root/private, which it does
// not grant.
func newBrowseStore(t *testing.T) (s *Store, root string) {
	t.Helper()
	root = t.TempDir()
	pics := filepath.Join(root, "pics")
	for _, d := range []string{filepath.Join(pics, "sub"), filepath.Join(pics, ".hidden"), filepath.Join(root, "private")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{
		"pics/a.JPG": "jpeg", "pics/b.heic": "heic!", "pics/notes.txt": "text", "pics/.c.png": "x",
		"pics/sub/d.png": "png", "private/secret.png": "secret",
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, _ = Open(filepath.Join(root, "folders.json"))
	if err := s.Add(pics); err != nil {
		t.Fatal(err)
	}
	return s, root
}

func TestBrowse(t *testing.T) {
	s, root := newBrowseStore(t)
	pics := filepath.Join(root, "pics")
	l, err := s.Browse(pics)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Folders) != 1 || l.Folders[0] != (Subfolder{Path: filepath.Join(pics, "sub"), Name: "sub"}) {
		t.Fatalf("folders = %+v", l.Folders)
	}
	if len(l.Images) != 2 || l.Images[0].Name != "a.JPG" || l.Images[1].Name != "b.heic" ||
		l.Images[1].Size != 5 || l.Images[1].ModTime.IsZero() {
		t.Fatalf("images = %+v", l.Images)
	}
	if l, err := s.Browse(filepath.Join(pics, "sub")); err != nil || len(l.Images) != 1 || l.Folders == nil {
		t.Fatalf("subfolder: %+v, %v", l, err)
	}
	if _, err := s.Browse(filepath.Join(pics, "missing")); err == nil {
		t.Fatal("Browse(missing) succeeded")
	}
}

func TestNested(t *testing.T) {
	s, root := newBrowseStore(t)
	ctx := context.Background()
	pics := filepath.Join(root, "pics")
	deep := filepath.Join(pics, "sub", "none", "deep")
	for _, d := range []string{deep, filepath.Join(pics, "sub", ".hidden"), filepath.Join(pics, "text")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	touch(t, filepath.Join(deep, "e.png"))
	touch(t, filepath.Join(pics, "sub", ".hidden", "f.png"))
	touch(t, filepath.Join(pics, "text", "notes.txt"))

	// Those of the subfolders only, whatever the depth, without the hidden.
	got, err := s.BrowseNested(ctx, pics)
	if err != nil || got.Unread != 0 || len(got.Images) != 2 ||
		got.Images[0].Path != filepath.Join(pics, "sub", "d.png") || got.Images[1].Path != filepath.Join(deep, "e.png") {
		t.Fatalf("BrowseNested = %+v, %v", got, err)
	}
	for dir, want := range map[string]bool{
		pics: true, filepath.Join(pics, "sub"): true, filepath.Join(pics, "sub", "none"): true,
		deep: false, filepath.Join(pics, "text"): false,
	} {
		if has, err := s.HasNested(ctx, dir); err != nil || has != want {
			t.Errorf("HasNested(%s) = %v, %v", dir, has, err)
		}
	}
	if got, err := s.BrowseNested(ctx, deep); err != nil || got.Images == nil {
		t.Errorf("without subfolders: %+v, %v", got, err)
	}

	if _, err := s.BrowseNested(ctx, root); !errors.Is(err, ErrNotGranted) {
		t.Errorf("BrowseNested of a folder not granted: %v", err)
	}
	if _, err := s.HasNested(ctx, root); !errors.Is(err, ErrNotGranted) {
		t.Errorf("HasNested of a folder not granted: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.BrowseNested(canceled, pics); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}

	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		return
	}
	// One that can't be read is counted, and the others still show.
	os.Chmod(deep, 0)
	defer os.Chmod(deep, 0o755)
	if got, err := s.BrowseNested(ctx, pics); err != nil || got.Unread != 1 || len(got.Images) != 1 {
		t.Errorf("with an unreadable folder: %+v, %v", got, err)
	}
}

func TestBrowseOnlyGranted(t *testing.T) {
	s, root := newBrowseStore(t)
	for _, p := range []string{
		root, filepath.Join(root, "private"), "", "pics",
		filepath.Join(root, "pics") + "/../private", filepath.Join(root, "pics-2"),
	} {
		if _, err := s.Browse(p); !errors.Is(err, ErrNotGranted) {
			t.Errorf("Browse(%q) = %v, want ErrNotGranted", p, err)
		}
	}
	// A folder no longer granted can't be browsed.
	pics := filepath.Join(root, "pics")
	if err := s.Remove(pics); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Browse(pics); !errors.Is(err, ErrNotGranted) {
		t.Errorf("after Remove: %v", err)
	}
}

func get(s *Store, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(method, "http://localhost/?path="+url.QueryEscape(path), nil))
	return w
}

func TestServeImage(t *testing.T) {
	s, root := newBrowseStore(t)
	pics := filepath.Join(root, "pics")
	w := get(s, http.MethodGet, filepath.Join(pics, "b.heic"))
	if w.Code != http.StatusOK || w.Body.String() != "heic!" || w.Header().Get("Content-Type") != "image/heic" {
		t.Fatalf("image: %d %q %v", w.Code, w.Body, w.Header())
	}
	for path, want := range map[string]int{
		filepath.Join(root, "private", "secret.png"): http.StatusForbidden,
		pics + "/../private/secret.png":              http.StatusForbidden,
		"":                                           http.StatusForbidden,
		filepath.Join(pics, "notes.txt"):             http.StatusNotFound,
		filepath.Join(pics, "missing.png"):           http.StatusNotFound,
		pics:                                         http.StatusNotFound,
	} {
		if w := get(s, http.MethodGet, path); w.Code != want {
			t.Errorf("GET %q = %d, want %d", path, w.Code, want)
		}
	}
	if w := get(s, http.MethodPost, filepath.Join(pics, "a.JPG")); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d", w.Code)
	}
}

func TestSymlinksStayInside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege on Windows")
	}
	s, root := newBrowseStore(t)
	pics := filepath.Join(root, "pics")
	os.Symlink(filepath.Join(root, "private"), filepath.Join(pics, "out"))
	os.Symlink(filepath.Join(root, "private", "secret.png"), filepath.Join(pics, "out.png"))

	if _, err := s.Browse(filepath.Join(pics, "out")); !errors.Is(err, ErrNotGranted) {
		t.Errorf("Browse through a link = %v", err)
	}
	if w := get(s, http.MethodGet, filepath.Join(pics, "out.png")); w.Code != http.StatusForbidden {
		t.Errorf("GET through a link = %d", w.Code)
	}
	if l, _ := s.Browse(pics); len(l.Folders) != 1 || len(l.Images) != 2 {
		t.Errorf("links are listed: %+v", l)
	}

	// A granted folder that is a link itself works.
	link := filepath.Join(root, "link")
	os.Symlink(filepath.Join(root, "private"), link)
	if err := s.Add(link); err != nil {
		t.Fatal(err)
	}
	if l, err := s.Browse(link); err != nil || len(l.Images) != 1 {
		t.Errorf("granted link: %+v, %v", l, err)
	}
}
