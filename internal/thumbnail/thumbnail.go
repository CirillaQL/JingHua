// Package thumbnail serves small versions of images, which it makes when
// first asked for and keeps in a cache directory. The images themselves are
// only read. The cache may be deleted at any time.
package thumbnail

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/CirillaQL/JingHua/internal/library"
)

const (
	// Size is the longest side of a thumbnail in pixels: a tile of the page
	// on a screen of two pixels a point.
	Size = 480
	// version is part of every key: raise it when thumbnails are made
	// another way, so that the old ones are left to be evicted.
	version = 1
	// maxPixels bounds the memory decoding one image takes.
	maxPixels = 150_000_000
	// maxCache is the size the cache is kept under, in bytes.
	maxCache = 1 << 30
)

var (
	// errOriginal tells that the image itself does as its thumbnail: it is
	// small already, or in a format only the page may know.
	errOriginal = errors.New("serve the image itself")
	errTooLarge = errors.New("the image has too many pixels")
)

// Server is an http.Handler of the thumbnails of the images in the granted
// folders, named by the query's path as library.Store's are.
type Server struct {
	store *library.Store
	dir   string
	max   int64
	// slots limits how many are made at a time, as each takes a processor
	// and the memory of a whole image.
	slots chan struct{}

	mu sync.Mutex
	// size is the size of the cache, -1 until it was counted.
	size     int64
	trimming bool
}

// New returns a server that keeps thumbnails in dir, which it makes when it
// first has one to keep.
func New(dir string, store *library.Store) *Server {
	n := min(max(runtime.NumCPU()/2, 1), 4)
	return &Server{store: store, dir: dir, max: maxCache, slots: make(chan struct{}, n), size: -1}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Checked on every request, whether or not the thumbnail is there.
	image, err := s.store.Image(r.URL.Query().Get("path"))
	switch {
	case errors.Is(err, library.ErrNotGranted):
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	case err != nil:
		http.NotFound(w, r)
		return
	}
	data, err := s.get(r.Context(), image)
	switch {
	case r.Context().Err() != nil: // the page no longer wants it
	case errors.Is(err, errTooLarge):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	case err != nil:
		if !errors.Is(err, errOriginal) {
			log.Printf("thumbnail of %s: %v", image.Path, err)
		}
		// The page may show what this package can't read.
		s.store.ServeHTTP(w, r)
	default:
		w.Header().Set("Content-Type", http.DetectContentType(data))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, "", image.ModTime, bytes.NewReader(data))
	}
}

// get returns the thumbnail of image from the cache, or makes it.
func (s *Server) get(ctx context.Context, image library.Image) ([]byte, error) {
	file := s.file(image)
	if data, err := s.read(file); err == nil {
		return data, nil
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// Another request may have made it meanwhile.
	if data, err := s.read(file); err == nil {
		return data, nil
	}
	data, err := render(ctx, image.Path)
	if err != nil {
		return nil, err
	}
	// Without room for it, the thumbnail still shows.
	if err := s.keep(file, data); err != nil {
		log.Printf("thumbnail cache: %v", err)
	}
	return data, nil
}

// file is where the thumbnail of image is kept: another one when the image
// changes.
func (s *Server) file(image library.Image) string {
	key := sha256.Sum256(fmt.Appendf(nil, "%d\x00%d\x00%s\x00%d\x00%d", version, Size, image.Path, image.Size, image.ModTime.UnixNano()))
	name := hex.EncodeToString(key[:])
	return filepath.Join(s.dir, name[:2], name)
}

// read reads a thumbnail and marks it as used, once a day, for trim.
func (s *Server) read(file string) ([]byte, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if now := time.Now(); now.Sub(info.ModTime()) > 24*time.Hour {
		_ = os.Chtimes(file, now, now)
	}
	return os.ReadFile(file)
}

func (s *Server) keep(file string, data []byte) error {
	dir := filepath.Dir(file)
	// The user's alone: thumbnails show what the images do.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.size >= 0 {
		s.size += int64(len(data))
	}
	if !s.trimming && (s.size < 0 || s.size > s.max) {
		s.trimming = true
		go s.trim()
	}
	return nil
}

// trim counts the cache and, when it is over its size, deletes the
// thumbnails not used for longest until a fifth of it is free.
func (s *Server) trim() {
	type entry struct {
		path string
		size int64
		used time.Time
	}
	var entries []entry
	var size int64
	_ = filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil // go on with the rest
		}
		if info, err := d.Info(); err == nil {
			entries = append(entries, entry{path, info.Size(), info.ModTime()})
			size += info.Size()
		}
		return nil
	})
	if size > s.max {
		slices.SortFunc(entries, func(a, b entry) int { return a.used.Compare(b.used) })
		for _, e := range entries {
			if size <= s.max/5*4 {
				break
			}
			if os.Remove(e.path) == nil {
				size -= e.size
			}
		}
	}
	s.mu.Lock()
	s.size, s.trimming = size, false
	s.mu.Unlock()
}
