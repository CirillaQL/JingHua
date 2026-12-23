// Package prompts keeps the prompts the user writes for the AI models, in
// lists by what they are for: to describe images, or to edit them.
package prompts

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/CirillaQL/JingHua/internal/ai"
	"github.com/CirillaQL/JingHua/internal/atomicfile"
	"github.com/CirillaQL/JingHua/locales"
)

const (
	maxName = 100
	maxText = 20000
)

// Prompt is a prompt; one without an ID is new.
type Prompt struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

// Prompts are those for a purpose.
type Prompts struct {
	// Active is the ID of the one in use; empty only when there is none.
	Active  string   `json:"active"`
	Prompts []Prompt `json:"prompts"`
}

// Store is the lists of prompts, by purpose, saved in a file.
type Store struct {
	mu   sync.Mutex
	file string
}

// New returns the store saved in file, which it reads when first used.
func New(file string) *Store { return &Store{file: file} }

// errCorrupt is the error for a file that is not valid.
type errCorrupt struct{ file string }

func (e errCorrupt) Error() string { return locales.ErrPromptsCorrupt(e.file) }

// List returns the prompts for purpose, in the order added.
func (s *Store) List(purpose string) (Prompts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, _, err := s.load(purpose)
	return all, err
}

// Save adds the prompt p for purpose, or changes the one with its ID. The
// first one added is the one in use.
func (s *Store) Save(purpose string, p Prompt) (Prompts, error) {
	p.Name = strings.Join(strings.Fields(p.Name), " ")
	p.Text = strings.TrimSpace(p.Text)
	switch {
	case p.Name == "":
		return Prompts{}, errors.New(locales.ErrTagEmpty())
	case utf8.RuneCountInString(p.Name) > maxName:
		return Prompts{}, errors.New(locales.ErrTagLong(maxName))
	case p.Text == "":
		return Prompts{}, errors.New(locales.ErrPromptEmpty())
	case utf8.RuneCountInString(p.Text) > maxText:
		return Prompts{}, errors.New(locales.ErrPromptLong(maxText))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all, lists, err := s.load(purpose)
	if errors.As(err, &errCorrupt{}) {
		// Put aside, for a new one to take its place.
		err = os.Rename(s.file, s.file+".corrupt-"+time.Now().Format("20060102-150405.000000000"))
	}
	if err != nil {
		return Prompts{}, err
	}
	if p.ID == "" {
		p.ID = rand.Text()
		all.Prompts = append(all.Prompts, p)
	} else {
		i := all.index(p.ID)
		if i < 0 {
			return Prompts{}, errors.New(locales.ErrPromptGone())
		}
		all.Prompts[i] = p
	}
	if all.Active == "" {
		all.Active = p.ID
	}
	return all, s.save(purpose, all, lists)
}

// Use makes the prompt id the one in use for purpose.
func (s *Store) Use(purpose, id string) (Prompts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, lists, err := s.load(purpose)
	if err != nil {
		return Prompts{}, err
	}
	if all.index(id) < 0 {
		return Prompts{}, errors.New(locales.ErrPromptGone())
	}
	all.Active = id
	return all, s.save(purpose, all, lists)
}

// Delete deletes the prompt id. Where it was in use, the first of the others
// is then.
func (s *Store) Delete(purpose, id string) (Prompts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, lists, err := s.load(purpose)
	if err != nil {
		return Prompts{}, err
	}
	i := all.index(id)
	if i < 0 {
		return all, nil
	}
	all.Prompts = slices.Delete(all.Prompts, i, i+1)
	if all.Active == id {
		all.Active = ""
		if len(all.Prompts) > 0 {
			all.Active = all.Prompts[0].ID
		}
	}
	return all, s.save(purpose, all, lists)
}

func (p Prompts) index(id string) int {
	return slices.IndexFunc(p.Prompts, func(q Prompt) bool { return q.ID == id })
}

// load reads the file, and returns the list for purpose, and all of them.
func (s *Store) load(purpose string) (Prompts, map[string]Prompts, error) {
	none := Prompts{Prompts: []Prompt{}}
	lists := map[string]Prompts{}
	if purpose != ai.Describe && purpose != ai.Edit {
		return none, lists, fmt.Errorf("no prompts are for %q", purpose)
	}
	data, err := os.ReadFile(s.file)
	if errors.Is(err, fs.ErrNotExist) {
		return none, lists, nil
	}
	if err != nil {
		return none, lists, err
	}
	if err := json.Unmarshal(data, &lists); err != nil || lists == nil {
		return none, map[string]Prompts{}, errCorrupt{s.file}
	}
	if all := lists[purpose]; all.Prompts != nil {
		return all, lists, nil
	}
	return none, lists, nil
}

// save makes all the list for purpose in lists, and writes them.
func (s *Store) save(purpose string, all Prompts, lists map[string]Prompts) error {
	lists[purpose] = all
	data, err := json.MarshalIndent(lists, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(s.file, data)
}
