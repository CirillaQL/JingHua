// Package catalog keeps what the user says about images, such as their
// tags, in an SQLite database apart from the images, which it never changes.
//
// An image is known by its path, and by the hash of its content when it is
// no longer there: Reconcile gives an image moved or renamed outside the
// app what was recorded of it. What is recorded of an image that can't be
// found is kept, as its disk may only be disconnected.
package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/CirillaQL/JingHua/internal/library"
	"github.com/CirillaQL/JingHua/locales"
	"github.com/egoist/mygo/plugins/sqlite"
)

// migrations bring the database from each version, its index, to the next.
// Never change one that was released: add another.
var migrations = [][]string{
	{
		`CREATE TABLE images (
			id INTEGER PRIMARY KEY,
			path TEXT NOT NULL UNIQUE,
			size INTEGER NOT NULL,
			mod_time INTEGER NOT NULL,
			hash TEXT NOT NULL
		) STRICT`,
		`CREATE TABLE tags (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE
		) STRICT`,
		// origin tells the user's own tags from those a model gives, which
		// asking the model again replaces.
		`CREATE TABLE image_tags (
			image_id INTEGER NOT NULL REFERENCES images(id) ON DELETE CASCADE,
			tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
			origin TEXT NOT NULL DEFAULT 'manual' CHECK (origin IN ('manual', 'ai')),
			PRIMARY KEY (image_id, tag_id)
		) STRICT, WITHOUT ROWID`,
		`CREATE INDEX image_tags_tag ON image_tags(tag_id)`,
	},
	{
		`CREATE TABLE tag_groups (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE
		) STRICT`,
		`ALTER TABLE tags ADD COLUMN group_id INTEGER REFERENCES tag_groups(id) ON DELETE SET NULL`,
		// kept tells the tags to keep when no image has them: those made or
		// put in a group by the user, not only typed at an image.
		`ALTER TABLE tags ADD COLUMN kept INTEGER NOT NULL DEFAULT 0`,
	},
	{
		// color is one of 12, by its number.
		`ALTER TABLE tags ADD COLUMN color INTEGER NOT NULL DEFAULT 0`,
		// The tags there are take the colors in turn, both shuffled.
		`WITH RECURSIVE palette(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM palette WHERE n < 11),
			colors AS MATERIALIZED (SELECT n, row_number() OVER (ORDER BY random()) - 1 AS turn FROM palette),
			shuffled AS MATERIALIZED (SELECT id, (row_number() OVER (ORDER BY random()) - 1) % 12 AS turn FROM tags)
			UPDATE tags SET color = colors.n FROM shuffled JOIN colors USING (turn) WHERE shuffled.id = tags.id`,
	},
	{
		// color is any, as 0xRRGGBB.
		`UPDATE tags SET color = CASE color
			WHEN 0 THEN 0xffc3d5 WHEN 1 THEN 0xffc6ba WHEN 2 THEN 0xfdcda6 WHEN 3 THEN 0xebd69f
			WHEN 4 THEN 0xd1dfa8 WHEN 5 THEN 0xb5e6be WHEN 6 THEN 0xa0e8d9 WHEN 7 THEN 0x9ce6f3
			WHEN 8 THEN 0xabdfff WHEN 9 THEN 0xc4d6ff WHEN 10 THEN 0xdfcdff WHEN 11 THEN 0xf5c6ef
			ELSE 0xc4d6ff END`,
	},
	{
		// The versions of an image are images of one group.
		`CREATE TABLE version_groups (
			id INTEGER PRIMARY KEY,
			current_id INTEGER REFERENCES images(id) ON DELETE SET NULL
		) STRICT`,
		`ALTER TABLE images ADD COLUMN group_id INTEGER REFERENCES version_groups(id) ON DELETE SET NULL`,
		// version_no is 0 for the original.
		`ALTER TABLE images ADD COLUMN version_no INTEGER NOT NULL DEFAULT 0`,
		// parent_id is the version it was made from.
		`ALTER TABLE images ADD COLUMN parent_id INTEGER REFERENCES images(id) ON DELETE SET NULL`,
		// edit_note is what was done to that one, as edit.Change.Kinds.
		`ALTER TABLE images ADD COLUMN edit_note TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX images_group ON images(group_id)`,
	},
	{
		// Saved AI reverse-prompting descriptions for an image; an image may
		// have many over time.
		`CREATE TABLE image_descriptions (
			id INTEGER PRIMARY KEY,
			image_id INTEGER NOT NULL REFERENCES images(id) ON DELETE CASCADE,
			text TEXT NOT NULL,
			provider TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			prompt_name TEXT NOT NULL DEFAULT '',
			prompt_text TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		) STRICT`,
		`CREATE INDEX image_descriptions_image ON image_descriptions(image_id, created_at DESC, id DESC)`,
	},
}

// shownImages are the images that stand for themselves: of the versions of
// one, only the current.
const shownImages = `(SELECT images.id, path FROM images LEFT JOIN version_groups ON version_groups.id = group_id
	WHERE group_id IS NULL OR current_id = images.id)`

const maxTagLength = 100

// Tag is a tag and the number of images that have it, which may be none. An
// image with several versions counts as its current one.
type Tag struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
	// Others is the number of versions not current that have it.
	Others int64 `json:"others"`
	// Group is the ID of the group it is in, 0 for none.
	Group int64 `json:"group"`
	// Color is its color, as 0xRRGGBB.
	Color int64 `json:"color"`
}

// TagImages is the images that have a tag.
type TagImages struct {
	Images []library.Image `json:"images"`
	// Missing is the number of images that can't be reached now: moved
	// or deleted, on a disk not connected, or in a folder not granted.
	Missing int `json:"missing"`
}

// record is a row of images.
type record struct {
	id      int64
	path    string
	size    int64
	modTime int64
	hash    string
	versioned
}

// Catalog is the database, which opens when first used: `mygo generate`
// runs main too, and must leave nothing on disk.
type Catalog struct {
	store *library.Store
	file  string

	mu sync.Mutex
	db *sqlite.DB
	// records has every row of images by path, so that Reconcile, which
	// runs on every folder shown, seldom needs the database.
	records map[string]*record
	// current has the ID of the current version of each group.
	current map[int64]int64
}

// New returns the catalog kept in file, of the images that store grants.
func New(file string, store *library.Store) *Catalog {
	return &Catalog{file: file, store: store}
}

// Close closes the database.
func (c *Catalog) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	err := c.db.Close()
	c.db = nil
	return err
}

// open opens the database, unless it is open. c.mu is held, as for every
// method below that says nothing else.
func (c *Catalog) open() error {
	if c.db != nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.file), 0o755); err != nil {
		return err
	}
	db, err := sqlite.Open(context.Background(), c.file, sqlite.OpenOptions{})
	if err != nil {
		return errors.New(locales.ErrCatalog(err.Error()))
	}
	records, current, err := prepare(db)
	if err != nil {
		db.Close()
		return errors.New(locales.ErrCatalog(err.Error()))
	}
	c.db, c.records, c.current = db, records, current
	return nil
}

// prepare brings the database up to date and reads its images.
func prepare(db *sqlite.DB) (map[string]*record, map[int64]int64, error) {
	ctx := context.Background()
	err := db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		rows, err := tx.Query("PRAGMA user_version")
		if err != nil {
			return err
		}
		version := rows.Values[0][0].(int64)
		if version > int64(len(migrations)) {
			return errors.New(locales.ErrCatalogNewer())
		}
		if version == int64(len(migrations)) {
			return nil
		}
		for _, m := range migrations[version:] {
			for _, sql := range m {
				if _, err := tx.Execute(sql); err != nil {
					return err
				}
			}
		}
		_, err = tx.Execute(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)))
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	rows, err := db.Query(ctx, `SELECT id, path, size, mod_time, hash,
		coalesce(group_id, 0), version_no, coalesce(parent_id, 0), edit_note FROM images`)
	if err != nil {
		return nil, nil, err
	}
	records := make(map[string]*record, len(rows.Values))
	for _, v := range rows.Values {
		r := &record{id: v[0].(int64), path: v[1].(string), size: v[2].(int64), modTime: v[3].(int64), hash: v[4].(string),
			versioned: versioned{group: v[5].(int64), number: v[6].(int64), parent: v[7].(int64), edit: v[8].(string)}}
		records[r.path] = r
	}
	if rows, err = db.Query(ctx, "SELECT id, coalesce(current_id, 0) FROM version_groups"); err != nil {
		return nil, nil, err
	}
	current := make(map[int64]int64, len(rows.Values))
	for _, v := range rows.Values {
		current[v[0].(int64)] = v[1].(int64)
	}
	return records, current, nil
}

// ---- Images ----

// Reconcile matches images, as found on disk now, with what is recorded:
// one edited in place keeps its record, but is no longer a version of the
// image it was one of, and one moved or renamed takes the record of the
// missing file with the same content.
func (c *Catalog) Reconcile(images []library.Image) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		// Nothing was ever recorded without the file: don't create it.
		if _, err := os.Stat(c.file); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	if err := c.open(); err != nil {
		return err
	}
	return c.reconcile(images)
}

func (c *Catalog) reconcile(images []library.Image) error {
	if len(c.records) == 0 {
		return nil
	}
	bySize := map[int64][]*record{}
	for _, r := range c.records {
		bySize[r.size] = append(bySize[r.size], r)
	}
	for _, image := range images {
		if r := c.records[image.Path]; r != nil {
			if r.size == image.Size && r.modTime == image.ModTime.UnixNano() {
				continue
			}
			hash, err := hashFile(image.Path)
			if err != nil {
				continue // unreadable now: the next time will tell
			}
			if hash != r.hash {
				if err := c.leave(r); err != nil {
					return err
				}
			}
			if err := c.update(r, image, hash); err != nil {
				return err
			}
			continue
		}
		hash := ""
		for _, r := range bySize[image.Size] {
			if !missing(r.path, image.Path) {
				continue
			}
			if hash == "" {
				var err error
				if hash, err = hashFile(image.Path); err != nil {
					break
				}
			}
			if r.hash != hash {
				continue
			}
			if err := c.adopt(r, image); err != nil {
				return err
			}
			break
		}
	}
	return nil
}

// missing reports whether the file recorded at old is gone, or is the one
// at now with only the case of its name changed.
func missing(old, now string) bool {
	info, err := os.Lstat(old)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil || !strings.EqualFold(old, now) {
		return false
	}
	other, err := os.Lstat(now)
	return err == nil && os.SameFile(info, other)
}

// adopt gives image what is recorded of r, whose file is missing. Where r's
// folder can't be reached, the file may be back later: r keeps its own.
func (c *Catalog) adopt(r *record, image library.Image) error {
	if c.store.Online(r.path) {
		return c.update(r, image, r.hash)
	}
	n := &record{path: image.Path, size: image.Size, modTime: image.ModTime.UnixNano(), hash: r.hash, versioned: r.versioned}
	current := n.group != 0 && c.current[n.group] == r.id
	err := c.db.TransactionFunc(context.Background(), func(tx *sqlite.Tx) error {
		if err := insert(tx, n); err != nil {
			return err
		}
		_, err := tx.Execute(`INSERT INTO image_tags (image_id, tag_id, origin)
			SELECT ?, tag_id, origin FROM image_tags WHERE image_id = ?`, n.id, r.id)
		if err == nil {
			_, err = tx.Execute(`INSERT INTO image_descriptions (image_id, text, provider, model, prompt_name, prompt_text, created_at)
				SELECT ?, text, provider, model, prompt_name, prompt_text, created_at FROM image_descriptions WHERE image_id = ?`, n.id, r.id)
		}
		if err == nil && current {
			err = setCurrent(tx, n)
		}
		return err
	})
	if err != nil {
		return err
	}
	if current {
		c.current[n.group] = n.id
	}
	c.records[n.path] = n
	return nil
}

// update records that r's file is now image.
func (c *Catalog) update(r *record, image library.Image, hash string) error {
	_, err := c.db.Execute(context.Background(), "UPDATE images SET path = ?, size = ?, mod_time = ?, hash = ? WHERE id = ?",
		image.Path, image.Size, image.ModTime.UnixNano(), hash, r.id)
	if err != nil {
		return err
	}
	delete(c.records, r.path)
	r.path, r.size, r.modTime, r.hash = image.Path, image.Size, image.ModTime.UnixNano(), hash
	c.records[r.path] = r
	return nil
}

func insert(tx *sqlite.Tx, r *record) error {
	res, err := tx.Execute(`INSERT INTO images (path, size, mod_time, hash, group_id, version_no, parent_id, edit_note)
		VALUES (?, ?, ?, ?, nullif(?, 0), ?, nullif(?, 0), ?)`,
		r.path, r.size, r.modTime, r.hash, r.group, r.number, r.parent, r.edit)
	r.id = res.LastInsertID
	return err
}

// find returns the record of the image at path, nil when it has none.
func (c *Catalog) find(path string) (*record, library.Image, error) {
	image, err := c.store.Image(path)
	if err != nil {
		return nil, image, err
	}
	if err := c.open(); err != nil {
		return nil, image, err
	}
	if err := c.reconcile([]library.Image{image}); err != nil {
		return nil, image, err
	}
	return c.records[image.Path], image, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---- Tags ----

// Tags returns every tag.
func (c *Catalog) Tags() ([]Tag, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.open(); err != nil {
		return nil, err
	}
	rows, err := c.db.Query(context.Background(),
		`SELECT name, count(shown.id), count(image_id) - count(shown.id), coalesce(group_id, 0), color FROM tags
			LEFT JOIN image_tags ON tag_id = tags.id
			LEFT JOIN `+shownImages+` AS shown ON shown.id = image_id
			GROUP BY tags.id ORDER BY name`)
	if err != nil {
		return nil, err
	}
	tags := make([]Tag, 0, len(rows.Values))
	for _, v := range rows.Values {
		tags = append(tags, Tag{Name: v[0].(string), Count: v[1].(int64), Others: v[2].(int64), Group: v[3].(int64), Color: v[4].(int64)})
	}
	return tags, nil
}

// ImageTags returns the tags of the image at path.
func (c *Catalog) ImageTags(path string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, _, err := c.find(path)
	if err != nil {
		return nil, err
	}
	return c.tagsOf(r)
}

func (c *Catalog) tagsOf(r *record) ([]string, error) {
	tags := []string{}
	if r == nil {
		return tags, nil
	}
	rows, err := c.db.Query(context.Background(),
		"SELECT name FROM tags JOIN image_tags ON tag_id = id WHERE image_id = ? ORDER BY name", r.id)
	for _, v := range rows.Values {
		tags = append(tags, v[0].(string))
	}
	return tags, err
}

// TagsOfImages returns the tags of the images at paths, by path, without
// looking at the files. Images without tags are left out.
func (c *Catalog) TagsOfImages(paths []string) (map[string][]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.open(); err != nil {
		return nil, err
	}
	out := map[string][]string{}
	known := map[int64]string{}
	for _, p := range paths {
		if r := c.records[p]; r != nil {
			known[r.id] = p
		}
	}
	if len(known) == 0 {
		return out, nil
	}
	rows, err := c.db.Query(context.Background(),
		"SELECT image_id, name FROM image_tags JOIN tags ON tags.id = tag_id ORDER BY name")
	if err != nil {
		return nil, err
	}
	for _, v := range rows.Values {
		if p, ok := known[v[0].(int64)]; ok {
			out[p] = append(out[p], v[1].(string))
		}
	}
	return out, nil
}

// AddTag gives the image at path the tag name, and returns its tags. A tag
// that differs only in case is the same one.
func (c *Catalog) AddTag(path, name string) ([]string, error) {
	name, err := cleanTag(name)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r, err := c.addTags(path, []string{name})
	if err != nil {
		return nil, err
	}
	return c.tagsOf(r)
}

// Tagged is what came of tagging several images.
type Tagged struct {
	// Tagged is the number of images that have the tags now.
	Tagged int `json:"tagged"`
	// Failed names the images that could not be tagged, and Error tells why
	// the first could not.
	Failed []string `json:"failed"`
	Error  string   `json:"error,omitempty"`
}

// AddTags gives each of the images at paths the tags names. A bad name is an
// error, and changes nothing; an image that fails leaves the others be.
func (c *Catalog) AddTags(paths, names []string) (Tagged, error) {
	out := Tagged{Failed: []string{}}
	clean := make([]string, len(names))
	for i, name := range names {
		var err error
		if clean[i], err = cleanTag(name); err != nil {
			return out, err
		}
	}
	for _, p := range paths {
		// Locked for one at a time: reading them may take a while.
		c.mu.Lock()
		_, err := c.addTags(p, clean)
		c.mu.Unlock()
		if err == nil {
			out.Tagged++
			continue
		}
		if out.Error == "" {
			out.Error = err.Error()
		}
		out.Failed = append(out.Failed, filepath.Base(p))
	}
	return out, nil
}

// addTags gives the image at path the tags names, which are clean, all or
// none, and returns its record.
func (c *Catalog) addTags(path string, names []string) (*record, error) {
	r, image, err := c.find(path)
	if err != nil {
		return nil, err
	}
	known := r != nil
	if !known {
		hash, err := hashFile(image.Path)
		if err != nil {
			return nil, err
		}
		r = &record{path: image.Path, size: image.Size, modTime: image.ModTime.UnixNano(), hash: hash}
	}
	err = c.db.TransactionFunc(context.Background(), func(tx *sqlite.Tx) error {
		if !known {
			if err := insert(tx, r); err != nil {
				return err
			}
		}
		for _, name := range names {
			color, err := newColor(tx, AnyColor)
			if err != nil {
				return err
			}
			if _, err := tx.Execute("INSERT INTO tags (name, color) VALUES (?, ?) ON CONFLICT DO NOTHING", name, color); err != nil {
				return err
			}
			if _, err := tx.Execute(`INSERT INTO image_tags (image_id, tag_id, origin)
				SELECT ?, id, 'manual' FROM tags WHERE name = ?
				ON CONFLICT DO UPDATE SET origin = 'manual'`, r.id, name); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	c.records[r.path] = r
	return r, nil
}

// RemoveTag takes the tag name off the image at path, and returns the tags
// left. A tag no image has goes away, unless it is one to keep.
func (c *Catalog) RemoveTag(path, name string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, _, err := c.find(path)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return []string{}, nil
	}
	_, err = c.db.Transaction(context.Background(), []sqlite.Statement{
		{SQL: "DELETE FROM image_tags WHERE image_id = ? AND tag_id = (SELECT id FROM tags WHERE name = ?)", Args: []any{r.id, name}},
		{SQL: "DELETE FROM tags WHERE name = ? AND kept = 0 AND id NOT IN (SELECT tag_id FROM image_tags)", Args: []any{name}},
	})
	if err != nil {
		return nil, err
	}
	return c.tagsOf(r)
}

// Renamed is what came of renaming a tag.
type Renamed struct {
	// Name is the tag's name now or, with Conflict, that of the other tag.
	Name string `json:"name"`
	// Conflict tells that another tag has the name: nothing was changed.
	Conflict bool `json:"conflict"`
}

// RenameTag gives the tag name the name to, on every image that has it.
// Where another tag has that name, it merges the two into that one if merge
// is set, and changes nothing otherwise.
func (c *Catalog) RenameTag(name, to string, merge bool) (Renamed, error) {
	to, err := cleanTag(to)
	if err != nil {
		return Renamed{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.open(); err != nil {
		return Renamed{}, err
	}
	out := Renamed{Name: to}
	err = c.db.TransactionFunc(context.Background(), func(tx *sqlite.Tx) error {
		rows, err := tx.Query("SELECT id FROM tags WHERE name = ?", name)
		if err != nil {
			return err
		}
		if len(rows.Values) == 0 {
			return errors.New(locales.ErrTagGone())
		}
		id := rows.Values[0][0]
		// The tag itself, when only the case changes, is no other.
		if rows, err = tx.Query("SELECT id, name FROM tags WHERE name = ? AND id <> ?", to, id); err != nil {
			return err
		}
		if len(rows.Values) == 0 {
			_, err := tx.Execute("UPDATE tags SET name = ? WHERE id = ?", to, id)
			return err
		}
		other := rows.Values[0][0]
		out.Name = rows.Values[0][1].(string)
		if !merge {
			out.Conflict = true
			return nil
		}
		// An image with both keeps one, the user's own if either is.
		if _, err := tx.Execute(`INSERT INTO image_tags (image_id, tag_id, origin)
			SELECT image_id, ?, origin FROM image_tags WHERE tag_id = ?
			ON CONFLICT DO UPDATE SET origin = 'manual' WHERE excluded.origin = 'manual'`, other, id); err != nil {
			return err
		}
		// It stays in its group, or takes that of the one merged into it.
		if _, err := tx.Execute(`UPDATE tags SET kept = max(tags.kept, old.kept), group_id = coalesce(tags.group_id, old.group_id)
			FROM tags AS old WHERE tags.id = ? AND old.id = ?`, other, id); err != nil {
			return err
		}
		return deleteTag(tx, id)
	})
	if err != nil {
		return Renamed{}, err
	}
	return out, nil
}

// DeleteTag takes the tag name off every image. One already gone is no
// error.
func (c *Catalog) DeleteTag(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.open(); err != nil {
		return err
	}
	return c.db.TransactionFunc(context.Background(), func(tx *sqlite.Tx) error {
		rows, err := tx.Query("SELECT id FROM tags WHERE name = ?", name)
		if err != nil || len(rows.Values) == 0 {
			return err
		}
		return deleteTag(tx, rows.Values[0][0])
	})
}

func deleteTag(tx *sqlite.Tx, id any) error {
	if _, err := tx.Execute("DELETE FROM image_tags WHERE tag_id = ?", id); err != nil {
		return err
	}
	_, err := tx.Execute("DELETE FROM tags WHERE id = ?", id)
	return err
}

// TagImages returns the images that have the tag name, from every granted
// folder. Of the versions of an image, only the current one counts.
func (c *Catalog) TagImages(name string) (TagImages, error) {
	paths, err := c.tagPaths(name)
	if err != nil {
		return TagImages{}, err
	}
	out := TagImages{Images: []library.Image{}}
	for _, p := range paths {
		image, err := c.store.Image(p)
		if err != nil {
			out.Missing++
			continue
		}
		out.Images = append(out.Images, image)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.countVersions(out.Images)
	return out, nil
}

// tagPaths takes c.mu itself.
func (c *Catalog) tagPaths(name string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.open(); err != nil {
		return nil, err
	}
	rows, err := c.db.Query(context.Background(), `SELECT path FROM `+shownImages+` AS shown
		JOIN image_tags ON image_id = shown.id JOIN tags ON tags.id = tag_id
		WHERE name = ? ORDER BY path`, name)
	var paths []string
	for _, v := range rows.Values {
		paths = append(paths, v[0].(string))
	}
	return paths, err
}

// cleanTag trims name and makes its runs of spaces one.
func cleanTag(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "":
		return "", errors.New(locales.ErrTagEmpty())
	case utf8.RuneCountInString(name) > maxTagLength:
		return "", errors.New(locales.ErrTagLong(maxTagLength))
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		return "", errors.New(locales.ErrTagInvalid())
	}
	return name, nil
}
