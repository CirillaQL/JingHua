package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDescribeImageProviders(t *testing.T) {
	imgBytes := []byte("fake-image-bytes")
	imgB64 := base64.StdEncoding.EncodeToString(imgBytes)

	var elsewhere bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		elsewhere = true
	}))
	defer other.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/openai/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content []struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode openai request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(req.Messages) != 1 || len(req.Messages[0].Content) != 2 {
			t.Errorf("unexpected openai messages: %+v", req.Messages)
		}
		if req.Messages[0].Content[0].Text != "describe this" {
			t.Errorf("openai prompt = %q", req.Messages[0].Content[0].Text)
		}
		if want := "data:image/jpeg;base64," + imgB64; req.Messages[0].Content[1].ImageURL.URL != want {
			t.Errorf("openai image url = %q", req.Messages[0].Content[1].ImageURL.URL)
		}
		if req.Model == "gpt-parts" {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":[{"type":"text","text":"part 1"},{"type":"text","text":"part 2"}]}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"  A sunlit mountain lake  "}}]}`)
	})

	mux.HandleFunc("/anthropic/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "ant-key" || r.Header.Get("anthropic-version") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Content []struct {
					Type   string `json:"type"`
					Text   string `json:"text"`
					Source struct {
						MediaType string `json:"media_type"`
						Data      string `json:"data"`
					} `json:"source"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode anthropic request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req.Messages[0].Content[0].Source.Data != imgB64 || req.Messages[0].Content[0].Source.MediaType != "image/png" {
			t.Errorf("unexpected anthropic image payload: %+v", req.Messages[0].Content[0])
		}
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"Line one"},{"type":"text","text":"Line two"}]}`)
	})

	mux.HandleFunc("/gemini/models/gemini-2.5-flash:generateContent", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "gem-key" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var req struct {
			Contents []struct {
				Parts []struct {
					Text       string `json:"text"`
					InlineData struct {
						MimeType string `json:"mime_type"`
						Data     string `json:"data"`
					} `json:"inline_data"`
				} `json:"parts"`
			} `json:"contents"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode gemini request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req.Contents[0].Parts[1].InlineData.Data != imgB64 {
			t.Errorf("unexpected gemini inline_data: %+v", req.Contents[0].Parts[1])
		}
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"internal thought","thought":true},{"text":"A cozy cafe interior"}]}}]}`)
	})

	mux.HandleFunc("/bad/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"model does not support vision"}}`)
	})

	mux.HandleFunc("/empty/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"   "}}]}`)
	})

	mux.Handle("/redirect/chat/completions", http.RedirectHandler(other.URL, http.StatusFound))

	server := httptest.NewServer(mux)
	defer server.Close()

	s, _, _ := newStore(t)
	ctx := context.Background()

	// No providers yet.
	if _, err := s.DescribeImage(ctx, "", "", "hi", imgBytes, "image/jpeg"); err == nil {
		t.Fatal("expected error with no providers")
	}

	// OpenAI active provider with two models.
	all := save(t, s, Draft{
		Kind:    OpenAI,
		Name:    "OpenAI",
		BaseURL: server.URL + "/openai",
		Models:  []string{"gpt-4o", "gpt-parts"},
		Key:     "sk-1",
	})
	oaID := all.Providers[0].ID

	// Default active provider + first model.
	got, err := s.DescribeImage(ctx, "", "", "describe this", imgBytes, "image/jpeg")
	if err != nil {
		t.Fatalf("openai default describe: %v", err)
	}
	if got.Text != "A sunlit mountain lake" || got.ProviderID != oaID || got.ProviderName != "OpenAI" || got.Model != "gpt-4o" {
		t.Fatalf("unexpected openai result: %+v", got)
	}

	// Explicit second model returning structured content parts.
	got, err = s.DescribeImage(ctx, oaID, "gpt-parts", "describe this", imgBytes, "image/jpeg")
	if err != nil {
		t.Fatalf("openai parts describe: %v", err)
	}
	if got.Text != "part 1\npart 2" || got.Model != "gpt-parts" {
		t.Fatalf("unexpected openai parts result: %+v", got)
	}

	// Anthropic provider selected explicitly.
	all = save(t, s, Draft{
		Kind:    Anthropic,
		Name:    "Claude",
		BaseURL: server.URL + "/anthropic",
		Models:  []string{"claude-3-5-sonnet"},
		Key:     "ant-key",
	})
	antID := all.Providers[1].ID
	got, err = s.DescribeImage(ctx, antID, "", "describe", imgBytes, "image/png")
	if err != nil {
		t.Fatalf("anthropic describe: %v", err)
	}
	if got.Text != "Line one\nLine two" || got.ProviderName != "Claude" {
		t.Fatalf("unexpected anthropic result: %+v", got)
	}

	// Gemini provider selected explicitly, skips thought parts.
	all = save(t, s, Draft{
		Kind:    Gemini,
		Name:    "Gemini",
		BaseURL: server.URL + "/gemini",
		Models:  []string{"gemini-2.5-flash"},
		Key:     "gem-key",
	})
	gemID := all.Providers[2].ID
	got, err = s.DescribeImage(ctx, gemID, "gemini-2.5-flash", "describe", imgBytes, "image/jpeg")
	if err != nil {
		t.Fatalf("gemini describe: %v", err)
	}
	if got.Text != "A cozy cafe interior" || got.Model != "gemini-2.5-flash" {
		t.Fatalf("unexpected gemini result: %+v", got)
	}

	// Provider without models fails cleanly.
	all = save(t, s, Draft{Kind: OpenAI, Name: "NoModel", BaseURL: server.URL + "/openai", Key: "sk-1"})
	noModelID := all.Providers[3].ID
	if _, err := s.DescribeImage(ctx, noModelID, "", "describe", imgBytes, "image/jpeg"); err == nil {
		t.Error("expected error for provider without models")
	}

	// Server error message is surfaced.
	all = save(t, s, Draft{Kind: OpenAI, Name: "Bad", BaseURL: server.URL + "/bad", Models: []string{"m"}, Key: "k"})
	badID := all.Providers[4].ID
	if _, err := s.DescribeImage(ctx, badID, "", "describe", imgBytes, "image/jpeg"); err == nil || !strings.Contains(err.Error(), "model does not support vision") {
		t.Errorf("expected server error message, got %v", err)
	}

	// Empty answer fails.
	all = save(t, s, Draft{Kind: OpenAI, Name: "Empty", BaseURL: server.URL + "/empty", Models: []string{"m"}, Key: "k"})
	emptyID := all.Providers[5].ID
	if _, err := s.DescribeImage(ctx, emptyID, "", "describe", imgBytes, "image/jpeg"); err == nil {
		t.Error("expected error for empty answer")
	}

	// Redirect is not followed.
	all = save(t, s, Draft{Kind: OpenAI, Name: "Redir", BaseURL: server.URL + "/redirect", Models: []string{"m"}, Key: "k"})
	redirID := all.Providers[6].ID
	if _, err := s.DescribeImage(ctx, redirID, "", "describe", imgBytes, "image/jpeg"); err == nil {
		t.Error("expected error for redirect")
	}
	if elsewhere {
		t.Error("followed redirect and leaked API key")
	}
}
