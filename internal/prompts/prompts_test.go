package prompts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CirillaQL/JingHua/internal/ai"
)

func save(t *testing.T, s *Store, purpose string, p Prompt) Prompts {
	t.Helper()
	all, err := s.Save(purpose, p)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestSaveUseDelete(t *testing.T) {
	file := filepath.Join(t.TempDir(), "data", "prompts.json")
	s := New(file)
	if all, err := s.List(ai.Describe); err != nil || all.Prompts == nil || len(all.Prompts) != 0 {
		t.Fatalf("at first: %+v, %v", all, err)
	}
	all := save(t, s, ai.Describe, Prompt{Name: "  In \n detail ", Text: "\nDescribe it.\n\nIn full. "})
	a := all.Prompts[0]
	if a.Name != "In detail" || a.Text != "Describe it.\n\nIn full." || a.ID == "" || all.Active != a.ID {
		t.Fatalf("saved %+v", all)
	}
	b := save(t, s, ai.Describe, Prompt{Name: "Short", Text: "One line."}).Prompts[1]
	c := save(t, s, ai.Edit, Prompt{Name: "Clean", Text: "Remove the background."}).Prompts[0]

	a.Text = "Other"
	if all := save(t, s, ai.Describe, a); len(all.Prompts) != 2 || all.Prompts[0] != a || all.Active != a.ID {
		t.Fatalf("changed: %+v", all)
	}
	if all, err := s.Use(ai.Describe, b.ID); err != nil || all.Active != b.ID {
		t.Fatalf("Use: %+v, %v", all, err)
	}
	// One for the other purpose is not there.
	if _, err := s.Use(ai.Describe, c.ID); err == nil {
		t.Error("used one to edit for describing")
	}
	if _, err := s.Save(ai.Describe, c); err == nil {
		t.Error("changed one of the other purpose")
	}

	s = New(file) // as another run reads it
	if all, err := s.Delete(ai.Describe, b.ID); err != nil || all.Active != a.ID || len(all.Prompts) != 1 {
		t.Fatalf("Delete: %+v, %v", all, err)
	}
	if all, err := s.Delete(ai.Describe, a.ID); err != nil || all.Active != "" || len(all.Prompts) != 0 {
		t.Fatalf("Delete: %+v, %v", all, err)
	}
	if all, err := s.List(ai.Edit); err != nil || len(all.Prompts) != 1 || all.Prompts[0] != c || all.Active != c.ID {
		t.Fatalf("to edit: %+v, %v", all, err)
	}
}

func TestSaveRefuses(t *testing.T) {
	file := filepath.Join(t.TempDir(), "prompts.json")
	s := New(file)
	for what, p := range map[string]Prompt{
		"no name":   {Name: " ", Text: "x"},
		"long name": {Name: strings.Repeat("n", maxName+1), Text: "x"},
		"no text":   {Name: "a", Text: " \n"},
		"long text": {Name: "a", Text: strings.Repeat("长", maxText+1)},
		"gone":      {ID: "none", Name: "a", Text: "x"},
	} {
		if _, err := s.Save(ai.Describe, p); err == nil {
			t.Errorf("%s: saved", what)
		}
	}
	if _, err := s.Save("other", Prompt{Name: "a", Text: "x"}); err == nil {
		t.Error("saved for no purpose")
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("a file was written")
	}
	save(t, s, ai.Describe, Prompt{Name: "a", Text: strings.Repeat("长", maxText)})
}

func TestCorruptFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "prompts.json")
	os.WriteFile(file, []byte("{"), 0o600)
	s := New(file)
	if _, err := s.List(ai.Edit); err == nil {
		t.Fatal("List of a corrupt file succeeded")
	}
	if all := save(t, s, ai.Edit, Prompt{Name: "a", Text: "x"}); len(all.Prompts) != 1 {
		t.Fatalf("saved %+v", all)
	}
	if kept, _ := filepath.Glob(file + ".corrupt-*"); len(kept) != 1 {
		t.Errorf("backups: %v", kept)
	}
}
