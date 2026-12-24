package library

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/CirillaQL/JingHua/locales"
)

// ErrNotGranted is the error for a path outside the granted folders.
var ErrNotGranted error = notGranted{}

// notGranted says its message when asked, in the language of the moment.
type notGranted struct{}

func (notGranted) Error() string { return locales.ErrNotGranted() }

// pathError has a message for the user, and the error it came from.
type pathError struct{ err error }

func (e *pathError) Error() string { return describe(e.err) }
func (e *pathError) Unwrap() error { return e.err }

// Listing is what a folder holds directly.
type Listing struct {
	Path    string      `json:"path"`
	Folders []Subfolder `json:"folders"`
	Images  []Image     `json:"images"`
}

// Subfolder is a folder inside a granted one.
type Subfolder struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// Image is an image file.
type Image struct {
	Path    string    `json:"path"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	// Versions is how many versions of it there are, when it stands for
	// several. The catalog knows.
	Versions int `json:"versions,omitempty"`
}

// Browse lists the subfolders and images directly in dir, which must be a
// granted folder or inside one. Hidden entries and symbolic links are left
// out.
func (s *Store) Browse(dir string) (Listing, error) {
	if _, err := s.resolve(dir); err != nil {
		return Listing{}, err
	}
	l, err := list(dir)
	if err != nil {
		return Listing{}, errors.New(describe(err))
	}
	return l, nil
}

// NestedImages are the images in the subfolders of a folder.
type NestedImages struct {
	Images []Image `json:"images"`
	// Unread is how many subfolders could not be read.
	Unread int `json:"unread"`
}

// BrowseNested returns the images in the subfolders of dir, at any depth,
// leaving out what Browse does. It stops when ctx is done.
func (s *Store) BrowseNested(ctx context.Context, dir string) (NestedImages, error) {
	out := NestedImages{Images: []Image{}}
	err := s.walkNested(ctx, dir, func(l Listing, err error) bool {
		if err != nil {
			out.Unread++
		}
		out.Images = append(out.Images, l.Images...)
		return true
	})
	return out, err
}

// HasNested reports whether any subfolder of dir has an image, at any depth.
// It stops when ctx is done.
func (s *Store) HasNested(ctx context.Context, dir string) (bool, error) {
	found := false
	err := s.walkNested(ctx, dir, func(l Listing, _ error) bool {
		found = len(l.Images) > 0
		return !found
	})
	return found, err
}

// walkNested calls visit with what each subfolder of dir holds, or why it
// can't be read, until visit returns false. The nearest come first, where an
// image is found soonest.
func (s *Store) walkNested(ctx context.Context, dir string, visit func(Listing, error) bool) error {
	l, err := s.Browse(dir)
	if err != nil {
		return err
	}
	for queue := l.Folders; len(queue) > 0; queue = queue[1:] {
		if err := ctx.Err(); err != nil {
			return err
		}
		l, err := list(queue[0].Path)
		if !visit(l, err) {
			return nil
		}
		queue = append(queue, l.Folders...)
	}
	return nil
}

// list reads dir, which must have been checked to be granted.
func list(dir string) (Listing, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Path: dir, Folders: []Subfolder{}, Images: []Image{}}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		switch {
		case e.IsDir():
			l.Folders = append(l.Folders, Subfolder{Path: path, Name: name})
		case e.Type().IsRegular() && IsImage(name):
			info, err := e.Info()
			if err != nil {
				continue // gone since the folder was read
			}
			l.Images = append(l.Images, Image{Path: path, Name: name, Size: info.Size(), ModTime: info.ModTime()})
		}
	}
	return l, nil
}

// Image returns the image file at path, which must be in a granted folder.
// The error is ErrNotGranted when it is not, and fs.ErrNotExist when there
// is no image there.
func (s *Store) Image(path string) (Image, error) {
	real, err := s.resolve(path)
	if err != nil {
		return Image{}, err
	}
	info, err := os.Stat(real)
	if err != nil {
		return Image{}, err
	}
	if !info.Mode().IsRegular() || !IsImage(path) {
		return Image{}, fs.ErrNotExist
	}
	path = filepath.Clean(path)
	return Image{Path: path, Name: filepath.Base(path), Size: info.Size(), ModTime: info.ModTime()}, nil
}

// Online reports whether path is in a granted folder that can be read and
// holds anything. Where it is not, a file missing at path may only be on a
// disk not connected now: an empty folder may be where one is mounted.
func (s *Store) Online(path string) bool {
	s.mu.Lock()
	entries := slices.Clone(s.entries)
	s.mu.Unlock()
	i := slices.IndexFunc(entries, func(e entry) bool { return within(path, e.Path) })
	if i < 0 {
		return false
	}
	d, err := os.Open(entries[i].Path)
	if err != nil {
		return false
	}
	defer d.Close()
	names, _ := d.Readdirnames(1)
	return len(names) > 0
}

// resolve returns the real path of path, which must be a granted folder or
// inside one, both as written and with symbolic links followed.
func (s *Store) resolve(path string) (string, error) {
	s.mu.Lock()
	entries := slices.Clone(s.entries)
	s.mu.Unlock()

	if !filepath.IsAbs(path) {
		return "", ErrNotGranted
	}
	path = filepath.Clean(path)
	i := slices.IndexFunc(entries, func(e entry) bool { return within(path, e.Path) })
	if i < 0 {
		return "", ErrNotGranted
	}
	root, err := filepath.EvalSymlinks(entries[i].Path)
	if err != nil {
		return "", errors.New(describe(err))
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", &pathError{err}
	}
	if !within(real, root) {
		return "", ErrNotGranted
	}
	return real, nil
}

// imageTypes are the content types of the image formats: the system's own
// table may lack the newer ones.
var imageTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png",
	".gif": "image/gif", ".webp": "image/webp", ".heic": "image/heic",
	".heif": "image/heif", ".avif": "image/avif", ".bmp": "image/bmp",
	".tif": "image/tiff", ".tiff": "image/tiff",
}

// ServeHTTP serves the image file named by the query's path, only from the
// granted folders.
func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path, err := s.resolve(r.URL.Query().Get("path"))
	if errors.Is(err, ErrNotGranted) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || !IsImage(path) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrPermission) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", imageTypes[strings.ToLower(filepath.Ext(path))])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", info.ModTime(), f)
}
