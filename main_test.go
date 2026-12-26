package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/CirillaQL/JingHua/internal/ai"
	"github.com/CirillaQL/JingHua/internal/catalog"
	"github.com/CirillaQL/JingHua/internal/library"
	"github.com/CirillaQL/JingHua/internal/prompts"
)

type testSecrets struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (s *testSecrets) Get(k string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[k]
	if !ok {
		return nil, os.ErrNotExist
	}
	return v, nil
}
func (s *testSecrets) Set(k string, v []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string][]byte{}
	}
	s.m[k] = append([]byte(nil), v...)
	return nil
}
func (s *testSecrets) Delete(k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, k)
	return nil
}

func TestAIDescribeAndSaveWorkflow(t *testing.T) {
	root := t.TempDir()
	pics := filepath.Join(root, "pics")
	if err := os.MkdirAll(pics, 0o755); err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(pics, "sample.png")
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	img.Set(0, 0, color.RGBA{10, 20, 30, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	var gotPrompts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Messages) > 0 && len(req.Messages[0].Content) > 0 {
			gotPrompts = append(gotPrompts, req.Messages[0].Content[0].Text)
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"result for `+req.Model+`"}}]}`)
	}))
	defer server.Close()

	lib, err := library.Open(filepath.Join(root, "data", "folders.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Add(pics); err != nil {
		t.Fatal(err)
	}
	cat := catalog.New(filepath.Join(root, "data", "catalog.db"), lib)
	t.Cleanup(func() { cat.Close() })

	aiStore := ai.New(filepath.Join(root, "data", "ai.json"), &testSecrets{})
	promptStore := prompts.New(filepath.Join(root, "data", "prompts.json"))
	svc := &AI{store: aiStore, library: lib, prompts: promptStore, catalog: cat}

	provs, err := svc.Save(ai.Describe, ai.Draft{
		Kind:    ai.OpenAI,
		Name:    "TestAI",
		BaseURL: server.URL,
		Models:  []string{"m1", "m2"},
		Key:     "k",
	})
	if err != nil {
		t.Fatal(err)
	}
	pid := provs.Providers[0].ID
	ctx := context.Background()

	// 1. Describe with built-in default prompt (no custom prompts yet) -> preview only, not saved.
	r1, err := svc.Describe(ctx, imgPath, "", "", "")
	if err != nil {
		t.Fatalf("first Describe: %v", err)
	}
	if r1.Text != "result for m1" || r1.PromptName != "" || r1.PromptText == "" {
		t.Fatalf("unexpected r1: %+v", r1)
	}
	if list, err := svc.Descriptions(imgPath); err != nil || len(list) != 0 {
		t.Fatalf("expected 0 saved before explicit save, got %+v, %v", list, err)
	}

	// Save r1 to the image.
	saved, err := svc.SaveDescription(imgPath, catalog.NewDescription{
		Text:       r1.Text,
		Provider:   r1.ProviderName,
		Model:      r1.Model,
		PromptName: r1.PromptName,
		PromptText: r1.PromptText,
	})
	if err != nil || len(saved) != 1 {
		t.Fatalf("SaveDescription 1: %+v, %v", saved, err)
	}

	// 2. Add custom prompt and run Describe again with model m2.
	ps, err := promptStore.Save(ai.Describe, prompts.Prompt{Name: "Anime", Text: "List anime tags"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := svc.Describe(ctx, imgPath, pid, "m2", ps.Prompts[0].ID)
	if err != nil {
		t.Fatalf("second Describe: %v", err)
	}
	if r2.Text != "result for m2" || r2.PromptName != "Anime" || r2.PromptText != "List anime tags" {
		t.Fatalf("unexpected r2: %+v", r2)
	}
	if len(gotPrompts) != 2 || gotPrompts[1] != "List anime tags" {
		t.Fatalf("gotPrompts = %q", gotPrompts)
	}

	// Save r2 as a second description on the same image.
	saved, err = svc.SaveDescription(imgPath, catalog.NewDescription{
		Text:       r2.Text,
		Provider:   r2.ProviderName,
		Model:      r2.Model,
		PromptName: r2.PromptName,
		PromptText: r2.PromptText,
	})
	if err != nil || len(saved) != 2 || saved[0].Model != "m2" || saved[1].Model != "m1" {
		t.Fatalf("SaveDescription 2: %+v, %v", saved, err)
	}

	// 3. Delete one saved description, the other remains.
	left, err := svc.DeleteDescription(imgPath, saved[0].ID)
	if err != nil || len(left) != 1 || left[0].Model != "m1" {
		t.Fatalf("DeleteDescription: %+v, %v", left, err)
	}

	// 4. Rejects missing prompt ID and ungranted image path.
	if _, err := svc.Describe(ctx, imgPath, pid, "m1", "missing-prompt"); err == nil {
		t.Error("expected error for missing prompt ID")
	}
	outside := filepath.Join(root, "outside.png")
	_ = os.WriteFile(outside, buf.Bytes(), 0o644)
	if _, err := svc.Describe(ctx, outside, pid, "m1", ""); err == nil {
		t.Error("expected error for outside image")
	}
}
