package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CirillaQL/JingHua/locales"
)

// describeClient allows more time than listing models, as vision inference
// (especially on local servers) can take tens of seconds. Like client, it
// never follows redirects so API keys cannot leak to another host.
var describeClient = &http.Client{
	Timeout:       3 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// DescribeResult is what an AI model returned for an image.
type DescribeResult struct {
	Text         string `json:"text"`
	ProviderID   string `json:"providerID"`
	ProviderName string `json:"providerName"`
	Model        string `json:"model"`
	PromptName   string `json:"promptName"`
	PromptText   string `json:"promptText"`
}

// DescribeImage asks a configured "describe" provider to describe image (encoded
// with MIME type mime) using prompt. Empty providerID or model falls back to the
// active provider and its first model.
func (s *Store) DescribeImage(ctx context.Context, providerID, model, prompt string, image []byte, mime string) (DescribeResult, error) {
	p, key, chosenModel, err := s.resolveDescribe(providerID, model)
	if err != nil {
		return DescribeResult{}, err
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		prompt = locales.DescribeDefaultPrompt()
	}
	text, err := describe(ctx, p, key, chosenModel, prompt, image, mime)
	if err != nil {
		return DescribeResult{}, err
	}
	return DescribeResult{
		Text:         text,
		ProviderID:   p.ID,
		ProviderName: p.Name,
		Model:        chosenModel,
		PromptText:   prompt,
	}, nil
}

func (s *Store) resolveDescribe(providerID, model string) (Provider, string, string, error) {
	s.mu.Lock()
	all, _, err := s.load(Describe)
	s.mu.Unlock()
	if err != nil {
		return Provider{}, "", "", err
	}
	if len(all.Providers) == 0 {
		return Provider{}, "", "", errors.New(locales.ErrAINoProvider())
	}
	var p Provider
	if id := strings.TrimSpace(providerID); id != "" {
		i := all.index(id)
		if i < 0 {
			return Provider{}, "", "", errors.New(locales.ErrAIGone())
		}
		p = all.Providers[i]
	} else if i := all.index(all.Active); i >= 0 {
		p = all.Providers[i]
	} else {
		p = all.Providers[0]
	}

	chosenModel := strings.TrimSpace(model)
	if chosenModel == "" {
		if len(p.Models) == 0 {
			return Provider{}, "", "", errors.New(locales.ErrAINoModel())
		}
		chosenModel = p.Models[0]
	}

	var key string
	if p.HasKey {
		kept, err := s.secrets.Get(secretName(p.ID))
		if err != nil {
			return Provider{}, "", "", errors.New(locales.ErrAIKeyStore(err.Error()))
		}
		key = string(kept)
	}
	return p, key, chosenModel, nil
}

func describe(ctx context.Context, p Provider, key, model, prompt string, image []byte, mime string) (string, error) {
	b64 := base64.StdEncoding.EncodeToString(image)
	var (
		address string
		payload any
	)
	switch p.Kind {
	case OpenAI:
		address = p.BaseURL + "/chat/completions"
		payload = map[string]any{
			"model": model,
			"messages": []map[string]any{
				{
					"role": "user",
					"content": []map[string]any{
						{"type": "text", "text": prompt},
						{"type": "image_url", "image_url": map[string]string{
							"url": "data:" + mime + ";base64," + b64,
						}},
					},
				},
			},
		}
	case Anthropic:
		address = p.BaseURL + "/messages"
		payload = map[string]any{
			"model":      model,
			"max_tokens": 4096,
			"messages": []map[string]any{
				{
					"role": "user",
					"content": []map[string]any{
						{
							"type": "image",
							"source": map[string]string{
								"type":       "base64",
								"media_type": mime,
								"data":       b64,
							},
						},
						{"type": "text", "text": prompt},
					},
				},
			},
		}
	case Gemini:
		address = p.BaseURL + "/models/" + url.PathEscape(model) + ":generateContent"
		payload = map[string]any{
			"contents": []map[string]any{
				{
					"role": "user",
					"parts": []map[string]any{
						{"text": prompt},
						{
							"inline_data": map[string]string{
								"mime_type": mime,
								"data":      b64,
							},
						},
					},
				},
			},
		}
	default:
		return "", errors.New(locales.ErrAIKind())
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return "", errors.New(locales.ErrAIURL())
	}
	req.Header.Set("Content-Type", "application/json")
	authorize(req, p.Kind, key)

	res, err := describeClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var u *url.Error
		if errors.As(err, &u) {
			if u.Timeout() {
				return "", errors.New(locales.ErrAITimeout())
			}
			err = u.Err
		}
		return "", errors.New(locales.ErrAIConnect(err.Error()))
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New(locales.ErrAIConnect(err.Error()))
	}

	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return "", errors.New(locales.ErrAIDenied(res.Status))
	case res.StatusCode < 200 || res.StatusCode >= 300:
		if msg := extractErrorMessage(raw); msg != "" {
			return "", errors.New(locales.ErrAIRequest(res.Status, msg))
		}
		return "", errors.New(locales.ErrAIStatus(res.Status))
	}

	text, err := parseDescribeResponse(p.Kind, raw)
	if err != nil {
		return "", err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New(locales.ErrAIEmptyAnswer())
	}
	return text, nil
}

func parseDescribeResponse(kind string, raw []byte) (string, error) {
	switch kind {
	case OpenAI:
		var resp struct {
			Choices []struct {
				Message struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "", errors.New(locales.ErrAIEmptyAnswer())
		}
		if len(resp.Choices) == 0 {
			return "", errors.New(locales.ErrAIEmptyAnswer())
		}
		content := resp.Choices[0].Message.Content
		var text string
		if err := json.Unmarshal(content, &text); err == nil {
			return text, nil
		}
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(content, &parts); err == nil {
			var lines []string
			for _, part := range parts {
				if (part.Type == "" || part.Type == "text") && strings.TrimSpace(part.Text) != "" {
					lines = append(lines, part.Text)
				}
			}
			return strings.Join(lines, "\n"), nil
		}
		return "", errors.New(locales.ErrAIEmptyAnswer())

	case Anthropic:
		var resp struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "", errors.New(locales.ErrAIEmptyAnswer())
		}
		var lines []string
		for _, block := range resp.Content {
			if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
				lines = append(lines, block.Text)
			}
		}
		return strings.Join(lines, "\n"), nil

	case Gemini:
		var resp struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text    string `json:"text"`
						Thought bool   `json:"thought"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "", errors.New(locales.ErrAIEmptyAnswer())
		}
		if len(resp.Candidates) == 0 {
			return "", errors.New(locales.ErrAIEmptyAnswer())
		}
		var lines []string
		for _, part := range resp.Candidates[0].Content.Parts {
			if !part.Thought && strings.TrimSpace(part.Text) != "" {
				lines = append(lines, part.Text)
			}
		}
		return strings.Join(lines, "\n"), nil

	default:
		return "", errors.New(locales.ErrAIKind())
	}
}

func extractErrorMessage(raw []byte) string {
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return ""
	}
	msg := strings.TrimSpace(body.Error.Message)
	if msg == "" {
		msg = strings.TrimSpace(body.Message)
	}
	return msg
}
