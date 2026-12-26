package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDescriptionsCRUDAndMultipleRuns(t *testing.T) {
	f := newFixture(t)
	a := f.path("pics/a.jpg")
	b := f.path("pics/b.jpg")

	// Empty at first.
	got, err := f.Descriptions(a)
	if err != nil || len(got) != 0 {
		t.Fatalf("initial Descriptions = %+v, %v", got, err)
	}

	// Rejects empty and overly long text.
	if _, err := f.SaveDescription(a, NewDescription{Text: "   "}); err == nil {
		t.Error("saved empty description")
	}
	if _, err := f.SaveDescription(a, NewDescription{Text: strings.Repeat("x", maxDescriptionLength+1)}); err == nil {
		t.Error("saved overly long description")
	}

	// Save multiple reverse-prompting results for the same image.
	got, err = f.SaveDescription(a, NewDescription{
		Text:       "  first prompt output  ",
		Provider:   "OpenAI",
		Model:      "gpt-4o",
		PromptName: "Detailed",
		PromptText: "Describe in detail",
	})
	if err != nil || len(got) != 1 {
		t.Fatalf("first SaveDescription = %+v, %v", got, err)
	}
	firstID := got[0].ID
	if got[0].Text != "first prompt output" || got[0].Provider != "OpenAI" || got[0].Model != "gpt-4o" || got[0].PromptName != "Detailed" || got[0].CreatedAt.IsZero() {
		t.Fatalf("unexpected first record: %+v", got[0])
	}

	got, err = f.SaveDescription(a, NewDescription{
		Text:     "second run with another model",
		Provider: "Gemini",
		Model:    "gemini-2.5-flash",
	})
	if err != nil || len(got) != 2 {
		t.Fatalf("second SaveDescription = %+v, %v", got, err)
	}
	// Newest first.
	if got[0].Text != "second run with another model" || got[1].ID != firstID {
		t.Fatalf("unexpected order: %+v", got)
	}
	secondID := got[0].ID

	// Another image stays isolated.
	if _, err := f.SaveDescription(b, NewDescription{Text: "description for b"}); err != nil {
		t.Fatal(err)
	}

	// Persists across close and reopen.
	f.Close()
	got, err = f.Descriptions(a)
	if err != nil || len(got) != 2 || got[0].ID != secondID || got[1].ID != firstID {
		t.Fatalf("after reopen = %+v, %v", got, err)
	}

	// Deleting a description belonging to b via a's path does nothing.
	bList, err := f.Descriptions(b)
	if err != nil || len(bList) != 1 {
		t.Fatalf("b descriptions = %+v, %v", bList, err)
	}
	if _, err := f.DeleteDescription(a, bList[0].ID); err != nil {
		t.Fatal(err)
	}
	if bAfter, err := f.Descriptions(b); err != nil || len(bAfter) != 1 {
		t.Fatalf("b description should remain intact: %+v, %v", bAfter, err)
	}

	// Deleting one description of a leaves the other intact.
	got, err = f.DeleteDescription(a, firstID)
	if err != nil || len(got) != 1 || got[0].ID != secondID {
		t.Fatalf("after delete = %+v, %v", got, err)
	}

	// Deleting already-gone ID is no error.
	if got, err := f.DeleteDescription(a, firstID); err != nil || len(got) != 1 {
		t.Fatalf("delete missing = %+v, %v", got, err)
	}

	// Outside granted folder fails.
	outside := filepath.Join(f.root, "other.jpg")
	os.WriteFile(outside, []byte("x"), 0o644)
	if _, err := f.Descriptions(outside); err == nil {
		t.Error("Descriptions succeeded outside granted folder")
	}
}

func TestDescriptionsFollowMovedImage(t *testing.T) {
	f := newFixture(t)
	if _, err := f.SaveDescription(f.path("pics/a.jpg"), NewDescription{
		Text:     "kept across rename",
		Provider: "OpenAI",
		Model:    "gpt-4o",
	}); err != nil {
		t.Fatal(err)
	}

	f.move("pics/a.jpg", "pics/sub/renamed.jpg")
	got, err := f.Descriptions(f.path("pics/sub/renamed.jpg"))
	if err != nil || len(got) != 1 || got[0].Text != "kept across rename" {
		t.Fatalf("after move = %+v, %v", got, err)
	}
}
