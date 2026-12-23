package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/CirillaQL/JingHua/locales"
)

// client follows no redirects, which could take the API key elsewhere.
var client = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Models asks the provider d, one for purpose, for its models, which also tells whether its
// address and API key work. It saves nothing.
func (s *Store) Models(ctx context.Context, purpose string, d Draft) ([]string, error) {
	s.mu.Lock()
	all, _, err := s.load(purpose)
	s.mu.Unlock()
	if err != nil && !errors.As(err, &errCorrupt{}) {
		return nil, err
	}
	p, _, err := check(d, all)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(d.Key)
	if key == "" && p.HasKey {
		kept, err := s.secrets.Get(secretName(p.ID))
		if err != nil {
			return nil, errors.New(locales.ErrAIKeyStore(err.Error()))
		}
		key = string(kept)
	}
	return models(ctx, p, key)
}

func models(ctx context.Context, p Provider, key string) ([]string, error) {
	address := p.BaseURL + "/models"
	switch p.Kind {
	case Anthropic:
		address += "?limit=1000"
	case Gemini:
		address += "?pageSize=1000"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New(locales.ErrAIURL())
	}
	authorize(req, p.Kind, key)
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var u *url.Error
		if errors.As(err, &u) {
			if u.Timeout() {
				return nil, errors.New(locales.ErrAITimeout())
			}
			err = u.Err // without the address, which the user knows
		}
		return nil, errors.New(locales.ErrAIConnect(err.Error()))
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, errors.New(locales.ErrAIDenied(res.Status))
	case res.StatusCode != http.StatusOK:
		return nil, errors.New(locales.ErrAIStatus(res.Status))
	}

	// OpenAI and Anthropic list data, Gemini models.
	var body struct {
		Data   []struct{ ID string }
		Models []struct {
			Name                       string
			SupportedGenerationMethods []string
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&body); err != nil || body.Data == nil && body.Models == nil {
		return nil, errors.New(locales.ErrAIAnswer())
	}
	out := []string{}
	for _, m := range body.Data {
		out = append(out, m.ID)
	}
	for _, m := range body.Models {
		// The others only embed, or the like.
		if slices.Contains(m.SupportedGenerationMethods, "generateContent") {
			out = append(out, strings.TrimPrefix(m.Name, "models/"))
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// authorize puts key in the header where an API of kind looks for it.
func authorize(req *http.Request, kind, key string) {
	if kind == Anthropic {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	if key == "" {
		return
	}
	switch kind {
	case Anthropic:
		req.Header.Set("x-api-key", key)
	case Gemini:
		req.Header.Set("x-goog-api-key", key)
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
}
