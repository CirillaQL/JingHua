// Package library keeps the folders the user has granted the app access to,
// and checks whether the app can still read them.
//
// The app is not sandboxed: on macOS, a folder the user picks in the system's
// open dialog is readable by the app, and the folders macOS protects
// (Desktop, Documents, Downloads, removable and network volumes) ask the user
// once, on first access. The list of folders is kept in a JSON file, so that
// they come back on the next launch.
package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/CirillaQL/JingHua/locales"
)

// Folder is a folder the user granted access to, with its current state.
type Folder struct {
	Path    string    `json:"path"`
	Name    string    `json:"name"`
	AddedAt time.Time `json:"addedAt"`
	// Readable tells whether the app can list the folder now.
	Readable bool `json:"readable"`
	// Writable tells whether the app can create files in the folder now,
	// which managing its pictures (renaming, moving, deleting) needs.
	Writable bool `json:"writable"`
	// Error says, for the user, why the folder is not readable, or not
	// writable when it is readable.
	Error string `json:"error,omitempty"`
	// ImageCount is the number of images directly in the folder (not in
	// its subfolders).
	ImageCount int `json:"imageCount"`
}

type entry struct {
	Path    string    `json:"path"`
	AddedAt time.Time `json:"addedAt"`
}

// Store is the list of granted folders, saved in a file.
type Store struct {
	mu      sync.Mutex
	file    string
	entries []entry
	// writable holds the folders a probe has found writable, which List
	// does not probe again.
	writable map[string]bool
	// corrupt tells that file is not a valid list, and is to be backed up
	// before it is replaced.
	corrupt bool
}

// Open loads the store saved in file; a missing file is an empty store. A
// file that is not a valid list gives an empty store too, with a Notice for
// the user, and is backed up when the store is next saved. Open itself changes
// nothing on disk: `mygo generate` and `mygo dev` also run main, unseen.
func Open(file string) (*Store, error) {
	s := &Store{file: file, writable: map[string]bool{}}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.entries); err != nil {
		s.entries = nil // Unmarshal may have filled part of it
		s.corrupt = true
	}
	return s, nil
}

// Notice says, for the user, that the saved list could not be read, or is
// empty. It goes away once a new list is saved.
func (s *Store) Notice() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.corrupt {
		return ""
	}
	return locales.NoticeCorrupt(s.file)
}

// List returns the granted folders, in the order added, each checked for
// reading now. Folders already found writable are not probed again, so that
// listing often writes nothing to them; Recheck probes them all.
func (s *Store) List() []Folder {
	return s.list(false)
}

// Recheck is List with every folder probed for writing now.
func (s *Store) Recheck() []Folder {
	return s.list(true)
}

func (s *Store) list(probe bool) []Folder {
	s.mu.Lock()
	entries := slices.Clone(s.entries)
	known := maps.Clone(s.writable)
	s.mu.Unlock()

	out := make([]Folder, 0, len(entries))
	for _, e := range entries {
		f := check(e.Path, probe || !known[e.Path])
		f.AddedAt = e.AddedAt
		s.mu.Lock()
		s.writable[e.Path] = f.Writable
		s.mu.Unlock()
		out = append(out, f)
	}
	return out
}

// Add records paths as granted folders. Paths already in the store, or
// inside a folder in it, are skipped. It adds all of paths or, when one is
// not a directory or the list can't be saved, none.
func (s *Store) Add(paths ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	entries := slices.Clone(s.entries)
	added := false
	for _, p := range paths {
		p, err := filepath.Abs(p)
		if err != nil {
			return err
		}
		info, err := os.Stat(p)
		if err != nil {
			return fmt.Errorf("%s: %s", p, describe(err))
		}
		if !info.IsDir() {
			return errors.New(locales.ErrNotFolder(p))
		}
		if covers(entries, p) {
			continue
		}
		// A new folder that holds folders already in the store replaces them.
		entries = slices.DeleteFunc(entries, func(e entry) bool { return within(e.Path, p) })
		entries = append(entries, entry{Path: p, AddedAt: now})
		added = true
	}
	if !added {
		return nil
	}
	return s.save(entries)
}

// Remove forgets the folder at path. It does not touch the folder itself.
func (s *Store) Remove(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries := slices.DeleteFunc(slices.Clone(s.entries), func(e entry) bool { return e.Path == path })
	if len(entries) == len(s.entries) {
		return nil
	}
	return s.save(entries)
}

// covers reports whether p is a folder in entries or inside one.
func covers(entries []entry, p string) bool {
	return slices.ContainsFunc(entries, func(e entry) bool { return within(p, e.Path) })
}

// save writes entries to the store's file, replacing it in one step, and
// then makes them the store's. On an error the store keeps what it had.
func (s *Store) save(entries []entry) error {
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.file), ".folders-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if s.corrupt {
		backup := s.file + ".corrupt-" + time.Now().Format("20060102-150405.000000000")
		if err := os.Rename(s.file, backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := os.Rename(tmp.Name(), s.file); err != nil {
		return err
	}
	s.corrupt = false
	s.entries = entries
	return nil
}

// Check reports whether the folder at path can be listed and written now,
// and how many images it holds directly.
func Check(path string) Folder {
	return check(path, true)
}

// check is Check, but takes a readable folder as writable without probing
// it when probe is false.
func check(path string, probe bool) Folder {
	f := Folder{Path: path, Name: filepath.Base(path)}
	entries, err := os.ReadDir(path)
	if err != nil {
		f.Error = describe(err)
		return f
	}
	f.Readable = true
	for _, e := range entries {
		if e.Type().IsRegular() && IsImage(e.Name()) {
			f.ImageCount++
		}
	}
	if probe {
		if err := probeWrite(path); err != nil {
			f.Error = describeWrite(err)
			return f
		}
	}
	f.Writable = true
	return f
}

// probeWrite creates an empty hidden file in dir and removes it: what the
// system allows the app (privacy protections, file permissions, read-only
// volumes) all show in whether it can.
func probeWrite(dir string) error {
	f, err := os.CreateTemp(dir, ".jinghua-access-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

var imageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true,
	".heic": true, ".heif": true, ".avif": true, ".bmp": true,
	".tif": true, ".tiff": true,
}

// IsImage reports whether name has the extension of an image format.
func IsImage(name string) bool {
	return imageExts[strings.ToLower(filepath.Ext(name))]
}

// within reports whether p is dir or inside it.
func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// describe turns a file system error into a message for the user.
func describe(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return locales.ErrMissing()
	case errors.Is(err, fs.ErrPermission):
		return locales.ErrNoAccess()
	default:
		return err.Error()
	}
}

// describeWrite turns the error of probeWrite into a message for the user.
func describeWrite(err error) string {
	switch {
	case errors.Is(err, syscall.EROFS):
		return locales.ErrReadOnlyDisk()
	case errors.Is(err, fs.ErrPermission):
		return locales.ErrNoWrite()
	default:
		return locales.ErrWrite(err.Error())
	}
}
