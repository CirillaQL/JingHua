package thumbnail

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// convert returns a small JPEG of the image at path, made by sips, a tool of
// macOS that reads every format the system does.
func convert(ctx context.Context, path string) ([]byte, error) {
	return convertSize(ctx, path, Size)
}

func convertSize(ctx context.Context, path string, maxSide int) ([]byte, error) {
	dir, err := os.MkdirTemp("", "jinghua-thumbnail-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out := filepath.Join(dir, "out.jpg")
	// path is absolute, so sips can't take it for an option.
	cmd := exec.CommandContext(ctx, "/usr/bin/sips", "-Z", strconv.Itoa(maxSide),
		"-s", "format", "jpeg", "-s", "formatOptions", "90", path, "--out", out)
	if output, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("sips: %w: %s", err, bytes.TrimSpace(output))
	}
	return os.ReadFile(out)
}
