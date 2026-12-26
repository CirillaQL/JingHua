package thumbnail

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/bmp"
)

func TestPrepare(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	// 1. Small PNG returned directly without re-encoding.
	smallPath := filepath.Join(dir, "small.png")
	smallImg := image.NewRGBA(image.Rect(0, 0, 120, 80))
	smallImg.Set(10, 10, color.RGBA{255, 0, 0, 255})
	var smallBuf bytes.Buffer
	if err := png.Encode(&smallBuf, smallImg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(smallPath, smallBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, mime, err := Prepare(ctx, smallPath, 2048)
	if err != nil {
		t.Fatalf("Prepare small png: %v", err)
	}
	if mime != "image/png" || !bytes.Equal(got, smallBuf.Bytes()) {
		t.Fatalf("small png: mime=%q, len=%d want %d", mime, len(got), smallBuf.Len())
	}

	// 2. Oversized opaque PNG is resized to maxSide and encoded as JPEG.
	bigPath := filepath.Join(dir, "big.png")
	bigImg := image.NewRGBA(image.Rect(0, 0, 600, 300))
	for y := range 300 {
		for x := range 600 {
			bigImg.SetRGBA(x, y, color.RGBA{100, 150, 200, 255})
		}
	}
	var bigBuf bytes.Buffer
	if err := png.Encode(&bigBuf, bigImg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bigPath, bigBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, mime, err = Prepare(ctx, bigPath, 200)
	if err != nil {
		t.Fatalf("Prepare big png: %v", err)
	}
	if mime != "image/jpeg" {
		t.Fatalf("big opaque mime = %q, want image/jpeg", mime)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(got))
	if err != nil || cfg.Width != 200 || cfg.Height != 100 {
		t.Fatalf("resized dims = %dx%d, err=%v", cfg.Width, cfg.Height, err)
	}

	// 3. BMP is converted into a web-friendly JPEG.
	bmpPath := filepath.Join(dir, "pic.bmp")
	var bmpBuf bytes.Buffer
	if err := bmp.Encode(&bmpBuf, smallImg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bmpPath, bmpBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, mime, err = Prepare(ctx, bmpPath, 2048)
	if err != nil || mime != "image/jpeg" || len(got) == 0 {
		t.Fatalf("Prepare bmp: mime=%q len=%d err=%v", mime, len(got), err)
	}

	// 4. Non-image returns ErrUnsupportedFormat.
	badPath := filepath.Join(dir, "notimage.jpg")
	if err := os.WriteFile(badPath, []byte("plain text"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Prepare(ctx, badPath, 2048); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("Prepare invalid: err=%v, want ErrUnsupportedFormat", err)
	}
}
