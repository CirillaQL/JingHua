package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/CirillaQL/JingHua/internal/edit"
	"github.com/CirillaQL/JingHua/internal/library"
	"github.com/CirillaQL/JingHua/locales"
	"github.com/egoist/mygo/plugins/sqlite"
)

// versioned is what makes an image a version of another.
type versioned struct {
	// group is what the versions of an image share, 0 for an image that has
	// no others.
	group int64
	// number is 0 for the original.
	number int64
	// parent is the ID of the version it was made from, 0 for none, and
	// edit what was done to that.
	parent int64
	edit   string
}

// Version is one of the versions of an image, each a file of its own.
type Version struct {
	Image library.Image `json:"image"`
	// Number is 0 for the original.
	Number int64 `json:"number"`
	// Current tells the one that stands for all of them in lists.
	Current bool `json:"current"`
	// From is the number of the version it was made from, -1 for none.
	From int64 `json:"from"`
	// Edit is what was done to that: "crop", "rotate" and "flip", with
	// commas between.
	Edit string `json:"edit"`
}

// Versions returns the versions of the image at path that can be reached now,
// in order: none for an image that has no others.
func (c *Catalog) Versions(path string) ([]Version, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []Version{}
	r, _, err := c.find(path)
	if err != nil || r == nil || r.group == 0 {
		return out, err
	}
	numbers := map[int64]int64{}
	members := c.members(r.group)
	for _, m := range members {
		numbers[m.id] = m.number
	}
	for _, m := range members {
		image, err := c.store.Image(m.path)
		if err != nil {
			continue
		}
		v := Version{Image: image, Number: m.number, Current: c.current[m.group] == m.id, From: -1, Edit: m.edit}
		if from, ok := numbers[m.parent]; ok {
			v.From = from
		}
		out = append(out, v)
	}
	return out, nil
}

// members returns the images of a group, in order.
func (c *Catalog) members(group int64) []*record {
	return c.groups(map[int64]bool{group: true})[group]
}

// groups returns the images of each of the groups wanted, in order.
func (c *Catalog) groups(wanted map[int64]bool) map[int64][]*record {
	out := map[int64][]*record{}
	for _, r := range c.records {
		if wanted[r.group] {
			out[r.group] = append(out[r.group], r)
		}
	}
	for _, members := range out {
		slices.SortFunc(members, func(a, b *record) int {
			if a.number != b.number {
				return int(a.number - b.number)
			}
			return int(a.id - b.id)
		})
	}
	return out
}

// UseVersion makes the image at path the current one of its versions.
func (c *Catalog) UseVersion(path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, _, err := c.find(path)
	if err != nil {
		return err
	}
	if r == nil || r.group == 0 {
		return errors.New(locales.ErrVersionGone())
	}
	return c.use(r)
}

func (c *Catalog) use(r *record) error {
	err := c.db.TransactionFunc(context.Background(), func(tx *sqlite.Tx) error { return setCurrent(tx, r) })
	if err == nil {
		c.current[r.group] = r.id
	}
	return err
}

// setCurrent makes r the current one of its group.
func setCurrent(tx *sqlite.Tx, r *record) error {
	_, err := tx.Execute("UPDATE version_groups SET current_id = ? WHERE id = ?", r.id, r.group)
	return err
}

// Collapse returns images, which Reconcile has seen, with one for all the
// versions of an image: the current one or, where that is elsewhere, the
// latest that is there. Where the current one was deleted, that takes its
// place for good.
func (c *Catalog) Collapse(images []library.Image) ([]library.Image, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.current) == 0 {
		return images, nil
	}
	shown := map[int64]*record{} // by group
	for _, image := range images {
		r := c.records[image.Path]
		if r == nil || r.group == 0 {
			continue
		}
		if s := shown[r.group]; s == nil || s.id != c.current[r.group] && (r.id == c.current[r.group] || r.number > s.number) {
			shown[r.group] = r
		}
	}
	if len(shown) == 0 {
		return images, nil
	}
	byID := map[int64]*record{}
	for _, r := range c.records {
		byID[r.id] = r
	}
	for group, s := range shown {
		now := byID[c.current[group]]
		if now == s || now != nil && !(missing(now.path, s.path) && c.store.Online(now.path)) {
			continue
		}
		if err := c.use(s); err != nil {
			return images, err
		}
	}
	out := make([]library.Image, 0, len(images))
	for _, image := range images {
		if r := c.records[image.Path]; r == nil || r.group == 0 || shown[r.group] == r {
			out = append(out, image)
		}
	}
	c.countVersions(out)
	return out, nil
}

// countVersions sets how many versions each of images stands for, of those
// there now.
func (c *Catalog) countVersions(images []library.Image) {
	wanted := map[int64]bool{}
	for _, image := range images {
		if r := c.records[image.Path]; r != nil && r.group != 0 {
			wanted[r.group] = true
		}
	}
	if len(wanted) == 0 {
		return
	}
	counts := map[int64]int{}
	for group, members := range c.groups(wanted) {
		for _, m := range members {
			if _, err := os.Lstat(m.path); err == nil {
				counts[group]++
			}
		}
	}
	for i, image := range images {
		if r := c.records[image.Path]; r != nil && counts[r.group] > 1 {
			images[i].Versions = counts[r.group]
		}
	}
}

// leave makes r an image on its own, as another program has changed it. It
// keeps its tags.
func (c *Catalog) leave(r *record) error {
	if r.group == 0 {
		return nil
	}
	group := r.group
	rest := slices.DeleteFunc(c.members(group), func(m *record) bool { return m == r })
	alone := []*record{r}
	if len(rest) == 1 {
		alone, rest = append(alone, rest[0]), nil // no others left
	}
	current := c.current[group]
	if len(rest) > 0 && current == r.id {
		current = rest[len(rest)-1].id
	}
	err := c.db.TransactionFunc(context.Background(), func(tx *sqlite.Tx) error {
		for _, a := range alone {
			if _, err := tx.Execute("UPDATE images SET group_id = NULL, version_no = 0, parent_id = NULL, edit_note = '' WHERE id = ?", a.id); err != nil {
				return err
			}
			if _, err := tx.Execute("UPDATE images SET parent_id = NULL WHERE parent_id = ?", a.id); err != nil {
				return err
			}
		}
		if len(rest) == 0 {
			_, err := tx.Execute("DELETE FROM version_groups WHERE id = ?", group)
			return err
		}
		_, err := tx.Execute("UPDATE version_groups SET current_id = ? WHERE id = ?", current, group)
		return err
	})
	if err != nil {
		return err
	}
	for _, a := range alone {
		a.versioned = versioned{}
		for _, m := range rest {
			if m.parent == a.id {
				m.parent = 0
			}
		}
	}
	if len(rest) == 0 {
		delete(c.current, group)
	} else {
		c.current[group] = current
	}
	return nil
}

// Edit saves image, changed, as a new version in a file of its own next to
// it, and returns that, which is the current one then. It has the tags of the
// original. No file there is touched.
func (c *Catalog) Edit(image library.Image, change edit.Change) (library.Image, error) {
	// What was seen is what is edited.
	now, err := c.store.Image(image.Path)
	if err != nil {
		return library.Image{}, err
	}
	if now.Size != image.Size || !now.ModTime.Equal(image.ModTime) {
		return library.Image{}, errors.New(locales.ErrImageChanged())
	}
	data, err := os.ReadFile(now.Path)
	if err != nil {
		return library.Image{}, err
	}
	// Not locked: this may take a while.
	made, err := edit.Apply(data, change)
	switch {
	case errors.Is(err, edit.ErrFormat):
		return library.Image{}, errors.New(locales.ErrEditFormat())
	case errors.Is(err, edit.ErrTooLarge):
		return library.Image{}, errors.New(locales.ErrEditLarge())
	case err != nil:
		return library.Image{}, err
	}
	return c.addVersion(now.Path, hashOf(data), made, change.Kinds())
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// addVersion saves data as a version made from the image at path, whose
// content had the hash.
func (c *Catalog) addVersion(path, hash string, data []byte, note string) (library.Image, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	from, image, err := c.find(path)
	if err != nil {
		return library.Image{}, err
	}
	known := from != nil
	if !known {
		from = &record{path: image.Path, size: image.Size, modTime: image.ModTime.UnixNano()}
		if from.hash, err = hashFile(image.Path); err != nil {
			return library.Image{}, err
		}
	}
	if from.hash != hash {
		return library.Image{}, errors.New(locales.ErrImageChanged())
	}

	original, number := from, int64(1)
	if from.group != 0 {
		members := c.members(from.group)
		number = members[len(members)-1].number + 1
		for _, m := range members {
			if m.number == 0 {
				original = m
			}
		}
	}
	file, number, err := c.create(from, original, number, data)
	if err != nil {
		return library.Image{}, err
	}
	saved, err := c.store.Image(file)
	if err != nil {
		os.Remove(file)
		return library.Image{}, err
	}

	n := &record{path: saved.Path, size: saved.Size, modTime: saved.ModTime.UnixNano(), hash: hashOf(data)}
	group := from.group
	err = c.db.TransactionFunc(context.Background(), func(tx *sqlite.Tx) error {
		if !known {
			if err := insert(tx, from); err != nil {
				return err
			}
		}
		if group == 0 {
			res, err := tx.Execute("INSERT INTO version_groups DEFAULT VALUES")
			if err != nil {
				return err
			}
			group = res.LastInsertID
			if _, err := tx.Execute("UPDATE images SET group_id = ? WHERE id = ?", group, from.id); err != nil {
				return err
			}
		}
		n.versioned = versioned{group: group, number: number, parent: from.id, edit: note}
		if err := insert(tx, n); err != nil {
			return err
		}
		if _, err := tx.Execute(`INSERT INTO image_tags (image_id, tag_id, origin)
			SELECT ?, tag_id, origin FROM image_tags WHERE image_id = ?`, n.id, original.id); err != nil {
			return err
		}
		return setCurrent(tx, n)
	})
	if err != nil {
		os.Remove(file)
		return library.Image{}, err
	}
	from.group = group
	c.records[from.path], c.records[n.path] = from, n
	c.current[group] = n.id
	images := []library.Image{saved}
	c.countVersions(images)
	return images[0], nil
}

// create writes data to a new file in the folder of the image from, named
// after the original: photo_v1.jpg for photo.jpg. It takes the first number
// from number on that is free, and returns that too.
func (c *Catalog) create(from, original *record, number int64, data []byte) (string, int64, error) {
	fail := func(err error) (string, int64, error) {
		reason := err.Error()
		switch {
		case errors.Is(err, syscall.EROFS):
			reason = locales.ErrReadOnlyDisk()
		case errors.Is(err, fs.ErrPermission):
			reason = locales.ErrNoWritePermission()
		}
		return "", 0, errors.New(locales.ErrVersionWrite(reason))
	}
	info, err := os.Stat(from.path)
	if err != nil {
		return fail(err)
	}
	ext := filepath.Ext(from.path)
	name := filepath.Base(original.path)
	name = name[:len(name)-len(filepath.Ext(name))]
	if original.number > 0 { // the original is no longer one of them
		name = strings.TrimSuffix(name, fmt.Sprintf("_v%d", original.number))
	}
	for ; ; number++ {
		file := filepath.Join(filepath.Dir(from.path), fmt.Sprintf("%s_v%d%s", name, number, ext))
		if c.records[file] != nil {
			continue // of a file moved away, which may turn up
		}
		// Never one there already.
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()|0o200)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return fail(err)
		}
		_, err = f.Write(data)
		if err := errors.Join(err, f.Close()); err != nil {
			os.Remove(file)
			return fail(err)
		}
		return file, number, nil
	}
}
