package catalog

import (
	"context"
	"errors"

	"github.com/CirillaQL/JingHua/locales"
	"github.com/egoist/mygo/plugins/sqlite"
)

// Group is a group of tags, such as places or people. A tag is in one at
// most.
type Group struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Groups returns every group, also those without tags.
func (c *Catalog) Groups() ([]Group, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.open(); err != nil {
		return nil, err
	}
	rows, err := c.db.Query(context.Background(), "SELECT id, name FROM tag_groups ORDER BY name")
	if err != nil {
		return nil, err
	}
	groups := make([]Group, 0, len(rows.Values))
	for _, v := range rows.Values {
		groups = append(groups, Group{ID: v[0].(int64), Name: v[1].(string)})
	}
	return groups, nil
}

// CreateGroup makes a group without tags.
func (c *Catalog) CreateGroup(name string) (Group, error) {
	g := Group{}
	err := c.change(name, func(tx *sqlite.Tx, name string) error {
		if err := groupFree(tx, name, 0); err != nil {
			return err
		}
		res, err := tx.Execute("INSERT INTO tag_groups (name) VALUES (?)", name)
		g = Group{ID: res.LastInsertID, Name: name}
		return err
	})
	if err != nil {
		return Group{}, err
	}
	return g, nil
}

// RenameGroup gives the group id the name.
func (c *Catalog) RenameGroup(id int64, name string) error {
	return c.change(name, func(tx *sqlite.Tx, name string) error {
		if err := groupExists(tx, id); err != nil {
			return err
		}
		if err := groupFree(tx, name, id); err != nil {
			return err
		}
		_, err := tx.Execute("UPDATE tag_groups SET name = ? WHERE id = ?", name, id)
		return err
	})
}

// DeleteGroup deletes the group id. Its tags stay, in no group.
func (c *Catalog) DeleteGroup(id int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.open(); err != nil {
		return err
	}
	_, err := c.db.Transaction(context.Background(), []sqlite.Statement{
		{SQL: "UPDATE tags SET group_id = NULL WHERE group_id = ?", Args: []any{id}},
		{SQL: "DELETE FROM tag_groups WHERE id = ?", Args: []any{id}},
	})
	return err
}

// CreateTag makes a tag that no image has yet, in group, or in none for 0,
// with a color, or a random one for AnyColor.
func (c *Catalog) CreateTag(name string, group, color int64) error {
	return c.change(name, func(tx *sqlite.Tx, name string) error {
		if err := groupExists(tx, group); err != nil {
			return err
		}
		rows, err := tx.Query("SELECT name FROM tags WHERE name = ?", name)
		if err != nil {
			return err
		}
		if len(rows.Values) > 0 {
			return errors.New(locales.ErrTagExists(rows.Values[0][0].(string)))
		}
		color, err := newColor(tx, color)
		if err != nil {
			return err
		}
		_, err = tx.Execute("INSERT INTO tags (name, group_id, color, kept) VALUES (?, nullif(?, 0), ?, 1)", name, group, color)
		return err
	})
}

// SetTagGroup puts the tag name in group, or in none for 0.
func (c *Catalog) SetTagGroup(name string, group int64) error {
	return c.change(name, func(tx *sqlite.Tx, name string) error {
		if err := groupExists(tx, group); err != nil {
			return err
		}
		res, err := tx.Execute("UPDATE tags SET group_id = nullif(?, 0), kept = 1 WHERE name = ?", group, name)
		if err == nil && res.Changes == 0 {
			err = errors.New(locales.ErrTagGone())
		}
		return err
	})
}

// change runs f in a transaction, with name as it is to be kept.
func (c *Catalog) change(name string, f func(tx *sqlite.Tx, name string) error) error {
	name, err := cleanTag(name)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.open(); err != nil {
		return err
	}
	return c.db.TransactionFunc(context.Background(), func(tx *sqlite.Tx) error { return f(tx, name) })
}

// groupExists returns an error unless id is a group, or 0.
func groupExists(tx *sqlite.Tx, id int64) error {
	if id == 0 {
		return nil
	}
	rows, err := tx.Query("SELECT 1 FROM tag_groups WHERE id = ?", id)
	if err == nil && len(rows.Values) == 0 {
		err = errors.New(locales.ErrGroupGone())
	}
	return err
}

// groupFree returns an error if a group other than id has the name.
func groupFree(tx *sqlite.Tx, name string, id int64) error {
	rows, err := tx.Query("SELECT name FROM tag_groups WHERE name = ? AND id <> ?", name, id)
	if err == nil && len(rows.Values) > 0 {
		err = errors.New(locales.ErrGroupExists(rows.Values[0][0].(string)))
	}
	return err
}
