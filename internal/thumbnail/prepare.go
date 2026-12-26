package thumbnail

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
)

// maxUploadBytes keeps encoded images comfortably under provider base64 limits
// (Anthropic caps image payloads at 5 MiB after base64 encoding).
const maxUploadBytes = 3_500_000

// ErrUnsupportedFormat tells that the image format cannot be converted for AI.
var ErrUnsupportedFormat = errors.New("unsupported image format")

// Prepare returns the image at path encoded in a web-friendly format (JPEG,
// PNG, WebP or GIF) with its longest side at most maxSide pixels and EXIF
// orientation applied, suitable for sending to multimodal AI APIs.
func Prepare(ctx context.Context, path string, maxSide int) ([]byte, string, error) {
	if maxSide <= 0 {
		maxSide = 2048
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".heic", ".heif", ".avif":
		data, err := convertSize(ctx, path, maxSide)
		if errors.Is(err, errOriginal) {
			return nil, "", ErrUnsupportedFormat
		}
		if err != nil {
			return nil, "", err
		}
		return prepareReader(bytes.NewReader(data), int64(len(data)), maxSide, true)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	return prepareReader(f, info.Size(), maxSide, false)
}

func prepareReader(src source, size int64, maxSide int, forceEncode bool) ([]byte, string, error) {
	config, format, err := image.DecodeConfig(bufio.NewReader(src))
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil, "", ErrUnsupportedFormat
		}
		return nil, "", err
	}
	if config.Width <= 0 || config.Height <= 0 {
		return nil, "", errors.New("the image is empty")
	}
	if int64(config.Width)*int64(config.Height) > maxPixels {
		return nil, "", errTooLarge
	}
	meta := readMeta(src, format)
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	// Small JPEG, PNG, WebP and GIF images without EXIF rotation can go as-is.
	if !forceEncode && size > 0 && size <= maxUploadBytes &&
		max(config.Width, config.Height) <= maxSide &&
		meta.orientation <= 1 {
		if mime := directMIME(format); mime != "" {
			data, err := io.ReadAll(src)
			return data, mime, err
		}
	}

	full, _, err := image.Decode(bufio.NewReader(src))
	if err != nil {
		return nil, "", err
	}
	w, h := fitTo(config.Width, config.Height, maxSide)
	if photo, ok := full.(*image.YCbCr); ok && max(config.Width, config.Height) > 2*maxSide {
		full = reduce(photo, max(config.Width, config.Height)/(2*maxSide))
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.BiLinear.Scale(dst, dst.Bounds(), full, full.Bounds(), draw.Src, nil)
	dst = orient(dst, meta.orientation)

	if !dst.Opaque() {
		var buf bytes.Buffer
		if err := png.Encode(&buf, dst); err != nil {
			return nil, "", err
		}
		if buf.Len() <= maxUploadBytes {
			return buf.Bytes(), "image/png", nil
		}
	}
	for _, q := range []int{88, 75, 60} {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: q}); err != nil {
			return nil, "", err
		}
		if buf.Len() <= maxUploadBytes || q == 60 {
			return buf.Bytes(), "image/jpeg", nil
		}
	}
	return nil, "", errors.New("failed to encode image")
}

func directMIME(format string) string {
	switch format {
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "gif":
		return "image/gif"
	default:
		return ""
	}
}

func fitTo(w, h, maxSide int) (int, int) {
	long := max(w, h)
	if long <= maxSide {
		return w, h
	}
	scale := func(n int) int { return max((n*maxSide+long/2)/long, 1) }
	return scale(w), scale(h)
}
