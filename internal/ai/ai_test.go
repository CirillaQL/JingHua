package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type memory map[string]string

func (m memory) Get(k string) ([]byte, error) {
	if v, ok := m[k]; ok {
		return []byte(v), nil
	}
	return nil, errors.New("not found")
}
func (m memory) Set(k string, v []byte) error { m[k] = string(v); return nil }
func (m memory) Delete(k string) error        { delete(m, k); return nil }

func newStore(t *testing.T) (*Store, memory, string) {
	file := filepath.Join(t.TempDir(), "data", "ai.json")
	keys := memory{}
	return New(file, keys), keys, file
}

func save(t *testing.T, s *Store, d Draft) Providers {
	t.Helper()
	all, err := s.Save(Describe, d)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestSaveUseDelete(t *testing.T) {
	s, keys, file := newStore(t)
	if all, err := s.List(Describe); err != nil || all.Providers == nil || len(all.Providers) != 0 {
		t.Fatalf("at first: %+v, %v", all, err)
	}
	all := save(t, s, Draft{Kind: OpenAI, Name: " Mine ", BaseURL: "https://a.example/v1/ ", Models: []string{" m ", "", "l", "m"}, Key: " sk-secret\n"})
	a := all.Providers[0]
	if a.Name != "Mine" || a.BaseURL != "https://a.example/v1" || !a.HasKey || all.Active != a.ID || a.ID == "" {
		t.Fatalf("saved %+v", all)
	}
	if !slices.Equal(a.Models, []string{"m", "l"}) {
		t.Fatalf("models = %q", a.Models)
	}
	if keys[secretName(a.ID)] != "sk-secret" {
		t.Fatalf("keys = %v", keys)
	}
	data, _ := os.ReadFile(file)
	if strings.Contains(string(data), "sk-secret") {
		t.Fatal("the file has the key")
	}

	all = save(t, s, Draft{Kind: OpenAI, Name: "Local", BaseURL: "http://localhost:11434/v1"})
	b := all.Providers[1]
	if b.HasKey || all.Active != a.ID {
		t.Fatalf("second: %+v", all)
	}
	// Without a key, the one there is stays.
	all = save(t, s, Draft{ID: a.ID, Kind: OpenAI, Name: "Other", BaseURL: "https://a.example/v2", Models: []string{"n"}})
	if got := all.Providers[0]; got.Name != "Other" || !got.HasKey || keys[secretName(a.ID)] != "sk-secret" || len(all.Providers) != 2 {
		t.Fatalf("changed: %+v", all)
	}
	if all, err := s.Use(Describe, b.ID); err != nil || all.Active != b.ID {
		t.Fatalf("Use: %+v, %v", all, err)
	}
	if _, err := s.Use(Describe, "none"); err == nil {
		t.Error("Use of none succeeded")
	}
	// As another run reads it.
	if all, err := New(file, keys).List(Describe); err != nil || all.Active != b.ID || len(all.Providers) != 2 {
		t.Fatalf("read again: %+v, %v", all, err)
	}
	if all, err := s.Delete(Describe, b.ID); err != nil || all.Active != a.ID {
		t.Fatalf("Delete: %+v, %v", all, err)
	}
	if all, err := s.Delete(Describe, a.ID); err != nil || all.Active != "" || len(all.Providers) != 0 || len(keys) != 0 {
		t.Fatalf("Delete: %+v, %v, keys %v", all, err, keys)
	}
}

func TestSaveRefuses(t *testing.T) {
	s, _, _ := newStore(t)
	good := Draft{Kind: OpenAI, Name: "a", BaseURL: "https://a.example/v1", Key: "k"}
	for what, change := range map[string]func(*Draft){
		"kind": func(d *Draft) { d.Kind = "x" }, "name": func(d *Draft) { d.Name = " " },
		"no address": func(d *Draft) { d.BaseURL = "" }, "scheme": func(d *Draft) { d.BaseURL = "file:///etc" },
		"host": func(d *Draft) { d.BaseURL = "https://" }, "user": func(d *Draft) { d.BaseURL = "https://u:p@a.example" },
		"query": func(d *Draft) { d.BaseURL += "?key=1" }, "key": func(d *Draft) { d.Key = "a\nb" },
		"long key": func(d *Draft) { d.Key = strings.Repeat("k", maxKeyLength+1) }, "gone": func(d *Draft) { d.ID = "none" },
	} {
		d := good
		change(&d)
		if _, err := s.Save(Describe, d); err == nil {
			t.Errorf("%s: saved", what)
		}
	}
	if all, _ := s.List(Describe); len(all.Providers) != 0 {
		t.Errorf("left %+v", all)
	}
}

func TestKeyStaysWithItsServer(t *testing.T) {
	asked := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer server.Close()
	s, _, _ := newStore(t)
	d := Draft{Kind: OpenAI, Name: "a", BaseURL: "https://a.example/v1", Key: "k"}
	d.ID = save(t, s, d).Providers[0].ID
	d.Key, d.BaseURL = "", server.URL
	if _, err := s.Models(context.Background(), Describe, d); err == nil || asked {
		t.Errorf("Models at another server: %v, asked %v", err, asked)
	}
	if _, err := s.Save(Describe, d); err == nil {
		t.Error("Save with another server kept the key")
	}
	d.Key = "new"
	save(t, s, d)
}

func TestCorruptFile(t *testing.T) {
	s, _, file := newStore(t)
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("{"), 0o600)
	if _, err := s.List(Describe); err == nil {
		t.Fatal("List of a corrupt file succeeded")
	}
	if all := save(t, s, Draft{Kind: OpenAI, Name: "a", BaseURL: "https://a.example"}); len(all.Providers) != 1 {
		t.Fatalf("saved %+v", all)
	}
	if kept, _ := filepath.Glob(file + ".corrupt-*"); len(kept) != 1 {
		t.Errorf("backups: %v", kept)
	}
}

func TestModels(t *testing.T) {
	var elsewhere bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere = true }))
	defer other.Close()
	mux := http.NewServeMux()
	answer := func(path, header, value, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(header) != value || strings.Contains(r.URL.String(), "key-1") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Write([]byte(body))
		})
	}
	answer("/openai/models", "Authorization", "Bearer key-1", `{"data":[{"id":"b"},{"id":"a"}]}`)
	answer("/anthropic/models", "X-Api-Key", "key-1", `{"data":[{"id":"c"}]}`)
	answer("/gemini/models", "X-Goog-Api-Key", "key-1", `{"models":[
		{"name":"models/g","supportedGenerationMethods":["generateContent"]},
		{"name":"models/e","supportedGenerationMethods":["embedContent"]}]}`)
	answer("/html/models", "X-None", "", "<html>")
	mux.Handle("/away/models", http.RedirectHandler(other.URL, http.StatusFound))
	server := httptest.NewServer(mux)
	defer server.Close()

	s, _, _ := newStore(t)
	ctx := context.Background()
	for kind, want := range map[string][]string{OpenAI: {"a", "b"}, Anthropic: {"c"}, Gemini: {"g"}} {
		d := Draft{Kind: kind, BaseURL: server.URL + "/" + kind + "/", Key: "key-1"}
		if got, err := s.Models(ctx, Describe, d); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v, %v", kind, got, err)
		}
		d.Key = "wrong"
		if _, err := s.Models(ctx, Describe, d); err == nil || !strings.Contains(err.Error(), "401") {
			t.Errorf("%s with a wrong key: %v", kind, err)
		}
	}
	for _, path := range []string{"/none", "/html", "/away"} {
		if _, err := s.Models(ctx, Describe, Draft{Kind: OpenAI, BaseURL: server.URL + path, Key: "key-1"}); err == nil {
			t.Errorf("%s succeeded", path)
		}
	}
	if elsewhere {
		t.Error("followed a redirect")
	}
	// With the key kept.
	all := save(t, s, Draft{Kind: OpenAI, Name: "a", BaseURL: server.URL + "/openai", Key: "key-1"})
	if got, err := s.Models(ctx, Describe, Draft{ID: all.Providers[0].ID, Kind: OpenAI, BaseURL: server.URL + "/openai"}); err != nil || len(got) != 2 {
		t.Errorf("with the key kept: %v, %v", got, err)
	}
	server.Close()
	if _, err := s.Models(ctx, Describe, Draft{Kind: OpenAI, BaseURL: server.URL}); err == nil {
		t.Error("without a server succeeded")
	}
}

// A file from when a provider had one model, and all were to describe images,
// keeps them.
func TestOneModelBecomesSeveral(t *testing.T) {
	s, _, file := newStore(t)
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte(`{"active":"a","providers":[
		{"id":"a","kind":"openai","name":"A","baseURL":"http://a.example/v1","model":"m","hasKey":false},
		{"id":"b","kind":"openai","name":"B","baseURL":"http://b.example/v1","model":"","hasKey":false}]}`), 0o600)
	all, err := s.List(Describe)
	if err != nil || len(all.Providers) != 2 || !slices.Equal(all.Providers[0].Models, []string{"m"}) || all.Providers[1].Models == nil || len(all.Providers[1].Models) != 0 {
		t.Fatalf("List: %+v, %v", all, err)
	}
	// Saved again, and with none left, the one it had does not come back.
	save(t, s, Draft{ID: "a", Kind: OpenAI, Name: "A", BaseURL: "http://a.example/v1"})
	if all, err := s.List(Describe); err != nil || len(all.Providers[0].Models) != 0 {
		t.Fatalf("after Save: %+v, %v", all, err)
	}
}

func TestPurposesAreApart(t *testing.T) {
	s, keys, file := newStore(t)
	a := save(t, s, Draft{Kind: OpenAI, Name: "A", BaseURL: "https://a.example/v1", Key: "k"}).Providers[0]
	if all, err := s.List(Edit); err != nil || all.Providers == nil || len(all.Providers) != 0 {
		t.Fatalf("to edit at first: %+v, %v", all, err)
	}
	all, err := s.Save(Edit, Draft{Kind: Gemini, Name: "B", BaseURL: "https://b.example/v1", Key: "l"})
	if err != nil || len(all.Providers) != 1 || all.Active != all.Providers[0].ID {
		t.Fatalf("Save: %+v, %v", all, err)
	}
	b := all.Providers[0]
	// One for the other purpose is not there.
	if _, err := s.Use(Edit, a.ID); err == nil {
		t.Error("used one to describe for editing")
	}
	if _, err := s.Delete(Edit, a.ID); err != nil || len(keys) != 2 {
		t.Errorf("Delete: %v, keys %v", err, keys)
	}
	s = New(file, keys)
	if all, err := s.Delete(Describe, a.ID); err != nil || len(all.Providers) != 0 {
		t.Fatalf("Delete: %+v, %v", all, err)
	}
	if all, err := s.List(Edit); err != nil || len(all.Providers) != 1 || all.Active != b.ID || keys[secretName(b.ID)] != "l" {
		t.Fatalf("to edit after: %+v, %v", all, err)
	}
	if _, err := s.Save("other", Draft{Kind: OpenAI, Name: "C", BaseURL: "https://c.example"}); err == nil {
		t.Error("saved for no purpose")
	}
}
