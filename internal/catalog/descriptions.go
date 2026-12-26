package catalog

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CirillaQL/JingHua/locales"
	"github.com/egoist/mygo/plugins/sqlite"
)

const maxDescriptionLength = 100000

// Description is a saved AI reverse-prompting result bound to an image.
type Description struct {
	ID         int64     `json:"id"`
	Text       string    `json:"text"`
	Provider   string    `json:"provider"`
	Model      string    `json:"model"`
	PromptName string    `json:"promptName"`
	PromptText string    `json:"promptText"`
	CreatedAt  time.Time `json:"createdAt"`
}

// NewDescription is a description to save for an image.
type NewDescription struct {
	Text       string `json:"text"`
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	PromptName string `json:"promptName"`
	PromptText string `json:"promptText"`
}

// Descriptions returns all saved descriptions for the image at path, newest
// first.
func (c *Catalog) Descriptions(path string) ([]Description, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, _, err := c.find(path)
	if err != nil {
		return nil, err
	}
	return c.descriptionsOf(r)
}

func (c *Catalog) descriptionsOf(r *record) ([]Description, error) {
	out := []Description{}
	if r == nil {
		return out, nil
	}
	rows, err := c.db.Query(context.Background(),
		`SELECT id, text, provider, model, prompt_name, prompt_text, created_at
		FROM image_descriptions
		WHERE image_id = ?
		ORDER BY created_at DESC, id DESC`, r.id)
	if err != nil {
		return nil, err
	}
	for _, v := range rows.Values {
		out = append(out, Description{
			ID:         v[0].(int64),
			Text:       v[1].(string),
			Provider:   v[2].(string),
			Model:      v[3].(string),
			PromptName: v[4].(string),
			PromptText: v[5].(string),
			CreatedAt:  time.Unix(0, v[6].(int64)),
		})
	}
	return out, nil
}

// SaveDescription saves a new description bound to the image at path, and
// returns all saved descriptions of the image.
func (c *Catalog) SaveDescription(path string, d NewDescription) ([]Description, error) {
	text := strings.TrimSpace(d.Text)
	switch {
	case text == "":
		return nil, errors.New(locales.ErrDescriptionEmpty())
	case utf8.RuneCountInString(text) > maxDescriptionLength:
		return nil, errors.New(locales.ErrDescriptionLong(maxDescriptionLength))
	}

	c.mu.Lock()
	defer c.mu.Unlock()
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
	now := time.Now().UnixNano()
	provider := strings.TrimSpace(d.Provider)
	model := strings.TrimSpace(d.Model)
	promptName := strings.TrimSpace(d.PromptName)
	promptText := strings.TrimSpace(d.PromptText)

	err = c.db.TransactionFunc(context.Background(), func(tx *sqlite.Tx) error {
		if !known {
			if err := insert(tx, r); err != nil {
				return err
			}
		}
		_, err := tx.Execute(
			`INSERT INTO image_descriptions (image_id, text, provider, model, prompt_name, prompt_text, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			r.id, text, provider, model, promptName, promptText, now,
		)
		return err
	})
	if err != nil {
		return nil, err
	}
	c.records[r.path] = r
	return c.descriptionsOf(r)
}

// DeleteDescription removes the saved description id from the image at path,
// and returns the remaining descriptions. Deleting one already gone is no error.
func (c *Catalog) DeleteDescription(path string, id int64) ([]Description, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, _, err := c.find(path)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return []Description{}, nil
	}
	if _, err := c.db.Execute(context.Background(),
		`DELETE FROM image_descriptions WHERE id = ? AND image_id = ?`, id, r.id); err != nil {
		return nil, err
	}
	return c.descriptionsOf(r)
}
