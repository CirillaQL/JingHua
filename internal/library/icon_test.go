package library

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
)

func TestIcons(t *testing.T) {
	s, root := newBrowseStore(t)
	pics := filepath.Join(root, "pics")
	asked := 0
	var fail error
	h := s.Icons(func(path string, size int) ([]byte, error) {
		asked++
		if size != iconSize || !filepath.IsAbs(path) {
			t.Errorf("icon(%q, %d)", path, size)
		}
		return []byte("png"), fail
	})
	get := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/icon?path="+url.QueryEscape(path), nil))
		return w
	}

	for _, dir := range []string{pics, filepath.Join(pics, "sub")} {
		w := get(http.MethodGet, dir)
		if w.Code != http.StatusOK || w.Body.String() != "png" || w.Header().Get("Content-Type") != "image/png" {
			t.Errorf("%s: %d %q", dir, w.Code, w.Body)
		}
	}
	asked = 0
	for path, code := range map[string]int{
		filepath.Join(root, "private"): http.StatusForbidden,
		"":                             http.StatusForbidden,
		filepath.Join(pics, "a.JPG"):   http.StatusNotFound,
		filepath.Join(pics, "missing"): http.StatusNotFound,
	} {
		if w := get(http.MethodGet, path); w.Code != code {
			t.Errorf("%q: %d, want %d", path, w.Code, code)
		}
	}
	if w := get(http.MethodPost, pics); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
	if asked != 0 {
		t.Errorf("icon was asked for %d times", asked)
	}
	fail = errors.New("no icon")
	if w := get(http.MethodGet, pics); w.Code != http.StatusNotFound {
		t.Errorf("failing icon: %d", w.Code)
	}
}
