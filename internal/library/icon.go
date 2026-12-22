package library

import (
	"errors"
	"net/http"
	"os"
)

// iconSize is the width of a folder's icon in pixels: twice that of the page,
// for sharp displays.
const iconSize = 40

// Icons serves, as PNG, the icon the system shows for the folder named by
// the query's path, only for the granted folders and those inside them. icon
// makes it, of size by size pixels.
func (s *Store) Icons(icon func(path string, size int) ([]byte, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		path, err := s.resolve(r.URL.Query().Get("path"))
		if errors.Is(err, ErrNotGranted) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			http.NotFound(w, r)
			return
		}
		png, err := icon(path, iconSize)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(png)
	})
}
