// Package ai keeps the AI providers the user has set up, whose models are to
// describe images, or to edit them: each purpose has a list of its own. Their API keys are kept apart, in the system's credential
// store: the file has everything else.
package ai

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/CirillaQL/JingHua/locales"
)

// The kinds of API a provider may have.
const (
	OpenAI    = "openai" // and the many that are compatible with it
	Anthropic = "anthropic"
	Gemini    = "gemini"
)

// What providers are for.
const (
	Describe = "describe"
	Edit     = "edit"
)

// maxKeyLength is the most the credential stores of all systems keep.
const maxKeyLength = 2560

// Provider is an AI provider, without its API key.
type Provider struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// BaseURL is what the paths of the API follow, as
	// https://api.openai.com/v1.
	BaseURL string `json:"baseURL"`
	// Models are those to use, in the order chosen. There may be none yet.
	Models []string `json:"models"`
	// HasKey tells that an API key is kept. Local servers may need none.
	HasKey bool `json:"hasKey"`
}

// Draft is a provider as the user fills it in.
type Draft struct {
	// ID is empty for a new one.
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	BaseURL string   `json:"baseURL"`
	Models  []string `json:"models"`
	// Key is empty to keep the one there is, if any.
	Key string `json:"key"`
}

// Providers are those set up for a purpose.
type Providers struct {
	// Active is the ID of the one in use; empty only when there is none.
	Active    string     `json:"active"`
	Providers []Provider `json:"providers"`
}

// Secrets keeps the API keys, by provider ID; mygo.Secrets does.
type Secrets interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// Store is the lists of providers, by purpose, saved in a file.
type Store struct {
	mu      sync.Mutex
	file    string
	secrets Secrets
}

// New returns the store saved in file, which it reads when first used.
func New(file string, secrets Secrets) *Store {
	return &Store{file: file, secrets: secrets}
}

func secretName(id string) string { return "ai-provider-" + id }

// errCorrupt is the error for a file that is not a valid list.
type errCorrupt struct{ file string }

func (e errCorrupt) Error() string { return locales.ErrAICorrupt(e.file) }

// List returns the providers for purpose, in the order added.
func (s *Store) List(purpose string) (Providers, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, _, err := s.load(purpose)
	return all, err
}

// Save adds the provider d for purpose, or changes the one with its ID. The first one
// added is the one in use.
func (s *Store) Save(purpose string, d Draft) (Providers, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, lists, err := s.loadToChange(purpose)
	if err != nil {
		return Providers{}, err
	}
	p, i, err := check(d, all)
	if err != nil {
		return Providers{}, err
	}
	if p.Name == "" {
		return Providers{}, errors.New(locales.ErrTagEmpty())
	}
	added := i < 0
	if added {
		p.ID = rand.Text()
		all.Providers = append(all.Providers, p)
		i = len(all.Providers) - 1
	}
	if key := strings.TrimSpace(d.Key); key != "" {
		if err := s.secrets.Set(secretName(p.ID), []byte(key)); err != nil {
			return Providers{}, errors.New(locales.ErrAIKeyStore(err.Error()))
		}
		p.HasKey = true
	}
	all.Providers[i] = p
	if all.Active == "" {
		all.Active = p.ID
	}
	if err := s.save(purpose, all, lists); err != nil {
		if added && p.HasKey {
			s.secrets.Delete(secretName(p.ID)) // nothing would refer to it
		}
		return Providers{}, err
	}
	return all, nil
}

// Use makes the provider id the one in use for purpose.
func (s *Store) Use(purpose, id string) (Providers, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, lists, err := s.load(purpose)
	if err != nil {
		return Providers{}, err
	}
	if all.index(id) < 0 {
		return Providers{}, errors.New(locales.ErrAIGone())
	}
	all.Active = id
	return all, s.save(purpose, all, lists)
}

// Delete forgets the provider id and its API key. Where it was in use, the
// first of the others is then.
func (s *Store) Delete(purpose, id string) (Providers, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, lists, err := s.load(purpose)
	if err != nil {
		return Providers{}, err
	}
	i := all.index(id)
	if i < 0 {
		return all, nil
	}
	// The key first: it must not stay behind unseen.
	if all.Providers[i].HasKey {
		if err := s.secrets.Delete(secretName(id)); err != nil {
			return Providers{}, errors.New(locales.ErrAIKeyStore(err.Error()))
		}
	}
	all.Providers = slices.Delete(all.Providers, i, i+1)
	if all.Active == id {
		all.Active = ""
		if len(all.Providers) > 0 {
			all.Active = all.Providers[0].ID
		}
	}
	return all, s.save(purpose, all, lists)
}

func (p Providers) index(id string) int {
	return slices.IndexFunc(p.Providers, func(q Provider) bool { return q.ID == id })
}

// check returns the provider d describes, cleaned, and where in all it is,
// or -1 for a new one.
func check(d Draft, all Providers) (Provider, int, error) {
	fail := func(message string) (Provider, int, error) { return Provider{}, -1, errors.New(message) }
	i := -1
	if d.ID != "" {
		if i = all.index(d.ID); i < 0 {
			return fail(locales.ErrAIGone())
		}
	}
	if d.Kind != OpenAI && d.Kind != Anthropic && d.Kind != Gemini {
		return fail(locales.ErrAIKind())
	}
	base := strings.TrimRight(strings.TrimSpace(d.BaseURL), "/")
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fail(locales.ErrAIURL())
	}
	key := strings.TrimSpace(d.Key)
	// It goes in a header.
	if len(key) > maxKeyLength || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > unicode.MaxASCII-1 }) {
		return fail(locales.ErrAIKeyInvalid())
	}
	p := Provider{ID: d.ID, Kind: d.Kind, Name: strings.TrimSpace(d.Name), BaseURL: base, Models: cleanModels(d.Models)}
	if i >= 0 {
		old := all.Providers[i]
		p.HasKey = old.HasKey
		// A key is for the server it was given for, and goes to no other.
		if o, err := url.Parse(old.BaseURL); old.HasKey && key == "" && (err != nil || o.Scheme != u.Scheme || !strings.EqualFold(o.Host, u.Host)) {
			return fail(locales.ErrAIKeyAgain())
		}
	}
	return p, i, nil
}

// cleanModels returns models trimmed, each once, in their order.
func cleanModels(models []string) []string {
	out := []string{}
	for _, m := range models {
		if m = strings.TrimSpace(m); m != "" && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// load reads the file, and returns the list for purpose, and all of them.
func (s *Store) load(purpose string) (Providers, map[string]Providers, error) {
	none := Providers{Providers: []Provider{}}
	if purpose != Describe && purpose != Edit {
		return none, nil, fmt.Errorf("no AI providers are for %q", purpose)
	}
	lists := map[string]Providers{}
	data, err := os.ReadFile(s.file)
	if errors.Is(err, fs.ErrNotExist) {
		return none, lists, nil
	}
	if err != nil {
		return none, lists, err
	}
	if lists, err = parse(data); err != nil {
		return none, map[string]Providers{}, errCorrupt{s.file}
	}
	if all, ok := lists[purpose]; ok {
		return all, lists, nil
	}
	return none, lists, nil
}

// parse reads the lists by purpose, also from a file of before there were
// purposes: its one list was to describe images.
func parse(data []byte) (map[string]Providers, error) {
	type list struct {
		Active    string
		Providers []struct {
			Provider
			Model string // the only one, once
		}
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, err
	}
	if _, old := top["providers"]; old {
		top = map[string]json.RawMessage{Describe: data}
	}
	if len(top) == 0 {
		return nil, errors.New("no lists")
	}
	lists := map[string]Providers{}
	for purpose, raw := range top {
		var l list
		if err := json.Unmarshal(raw, &l); err != nil {
			return nil, err
		}
		if l.Providers == nil {
			return nil, errors.New("no providers")
		}
		all := Providers{Active: l.Active, Providers: []Provider{}}
		for _, p := range l.Providers {
			if p.Models == nil {
				p.Models = []string{p.Model}
			}
			p.Models = cleanModels(p.Models)
			all.Providers = append(all.Providers, p.Provider)
		}
		lists[purpose] = all
	}
	return lists, nil
}

// loadToChange is load, but puts a file that is not valid aside, for a new
// one to take its place.
func (s *Store) loadToChange(purpose string) (Providers, map[string]Providers, error) {
	all, lists, err := s.load(purpose)
	if errors.As(err, &errCorrupt{}) {
		err = os.Rename(s.file, s.file+".corrupt-"+time.Now().Format("20060102-150405.000000000"))
	}
	return all, lists, err
}

// save makes all the list for purpose in lists, and replaces the file in one
// step.
func (s *Store) save(purpose string, all Providers, lists map[string]Providers) error {
	lists[purpose] = all
	data, err := json.MarshalIndent(lists, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ai-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.file)
}
