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

	_ "image/gif"

	"golang.org/x/image/draw"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// render makes the thumbnail of the image at path: a JPEG, or a PNG when it
// is transparent anywhere.
func render(ctx context.Context, path string) ([]byte, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".heic", ".heif", ".avif":
		// Go reads none of these; the system may.
		data, err := convert(ctx, path)
		if err != nil {
			return nil, err
		}
		return shrink(bytes.NewReader(data), true)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return shrink(f, false)
}

type source interface {
	io.Reader
	io.ReaderAt
	io.Seeker
}

// shrink makes the thumbnail of the image in src. One that is small already
// gives errOriginal, unless always is set.
func shrink(src source, always bool) ([]byte, error) {
	config, format, err := image.DecodeConfig(bufio.NewReader(src))
	if err != nil {
		return nil, err
	}
	if config.Width <= 0 || config.Height <= 0 {
		return nil, errors.New("the image is empty")
	}
	if int64(config.Width)*int64(config.Height) > maxPixels {
		return nil, errTooLarge
	}
	if !always && max(config.Width, config.Height) <= Size {
		return nil, errOriginal
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	meta := readMeta(src, format)
	full, _, err := image.Decode(bufio.NewReader(src))
	if err != nil {
		return nil, err
	}

	w, h := fit(config.Width, config.Height)
	photo, isPhoto := full.(*image.YCbCr)
	if isPhoto {
		// Most of the way at once, which is several times faster; the
		// rest, with a filter.
		full = reduce(photo, max(config.Width, config.Height)/(2*Size))
	}
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.BiLinear.Scale(small, small.Bounds(), full, full.Bounds(), draw.Src, nil)
	small = orient(small, meta.orientation)

	var out bytes.Buffer
	if !small.Opaque() {
		err = png.Encode(&out, small)
		return out.Bytes(), err
	}
	if err := jpeg.Encode(&out, small, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	data := out.Bytes()
	if isPhoto && len(meta.profile) > 0 {
		// The colors are still those of the image's profile. (One of CMYK
		// or gray would not suit the thumbnail, which is neither.)
		data = append(append(append([]byte{}, data[:2]...), meta.profile...), data[2:]...)
	}
	return data, nil
}

// reduce returns img with every n by n pixels averaged into one.
func reduce(img *image.YCbCr, n int) *image.YCbCr {
	if n < 2 || img.Rect.Min != (image.Point{}) {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewYCbCr(image.Rect(0, 0, (w+n-1)/n, (h+n-1)/n), img.SubsampleRatio)
	average(out.Y, out.YStride, img.Y, img.YStride, w, h, n)
	// The size of the planes of color, which the ratio divides, rounded up.
	cw, ch := w, h
	switch img.SubsampleRatio {
	case image.YCbCrSubsampleRatio422:
		cw = (w + 1) / 2
	case image.YCbCrSubsampleRatio420:
		cw, ch = (w+1)/2, (h+1)/2
	case image.YCbCrSubsampleRatio440:
		ch = (h + 1) / 2
	case image.YCbCrSubsampleRatio411:
		cw = (w + 3) / 4
	case image.YCbCrSubsampleRatio410:
		cw, ch = (w+3)/4, (h+1)/2
	}
	average(out.Cb, out.CStride, img.Cb, img.CStride, cw, ch, n)
	average(out.Cr, out.CStride, img.Cr, img.CStride, cw, ch, n)
	return out
}

// average writes the averages of the n by n squares of src, a plane of w by
// h, to dst. Those at the right and the bottom may be cut.
func average(dst []uint8, dstStride int, src []uint8, srcStride, w, h, n int) {
	sums := make([]uint32, (w+n-1)/n)
	for y := 0; y < h; y += n {
		clear(sums)
		rows := min(n, h-y)
		for i := range rows {
			row := src[(y+i)*srcStride:][:w]
			for x := range sums {
				var sum uint32
				for _, v := range row[x*n : min(x*n+n, w)] {
					sum += uint32(v)
				}
				sums[x] += sum
			}
		}
		out := dst[y/n*dstStride:]
		for x, sum := range sums {
			count := uint32(rows * min(n, w-x*n))
			out[x] = uint8((sum + count/2) / count)
		}
	}
}

// fit returns the size of a thumbnail of an image of w by h.
func fit(w, h int) (int, int) {
	long := max(w, h)
	if long <= Size {
		return w, h
	}
	scale := func(n int) int { return max((n*Size+long/2)/long, 1) }
	return scale(w), scale(h)
}

// orient turns img as the EXIF orientation o tells to show it.
func orient(img *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	size := image.Rect(0, 0, w, h)
	if o >= 5 {
		size = image.Rect(0, 0, h, w)
	}
	out := image.NewRGBA(size)
	for y := range h {
		for x := range w {
			var tx, ty int
			switch o {
			case 2:
				tx, ty = w-1-x, y
			case 3:
				tx, ty = w-1-x, h-1-y
			case 4:
				tx, ty = x, h-1-y
			case 5:
				tx, ty = y, x
			case 6:
				tx, ty = h-1-y, x
			case 7:
				tx, ty = h-1-y, w-1-x
			case 8:
				tx, ty = y, w-1-x
			}
			copy(out.Pix[out.PixOffset(tx, ty):][:4], img.Pix[img.PixOffset(x, y):][:4])
		}
	}
	return out
}
