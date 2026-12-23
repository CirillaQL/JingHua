// Package atomicfile replaces files in one step, so that none is left half
// written.
package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
)

// Write makes data the content of file, whose folder it makes if need be.
// Only the user can read it.
func Write(file string, data []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(file)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
