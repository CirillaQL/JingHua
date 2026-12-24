// Package edit makes an edited copy of an image: mirrored, turned and
// cropped. It never writes to the image itself.
package edit

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
)

const (
	// maxPixels bounds the memory editing one image takes.
	maxPixels = 150_000_000
	// quality is that of the JPEG files made: each edit of an edit loses a
	// little more.
	quality = 95
)

var (
	// ErrFormat tells that images of this kind can't be edited.
	ErrFormat = errors.New("only JPEG and PNG images can be edited")
	// ErrNothing tells that a change would leave the image as it is.
	ErrNothing = errors.New("nothing to change")
	// ErrTooLarge tells that an image has too many pixels.
	ErrTooLarge = errors.New("the image has too many pixels")
)

// Change is what to do to an image as it shows, in this order: mirror it,
// turn it, crop it.
type Change struct {
	// Flip mirrors the image, left to right.
	Flip bool `json:"flip"`
	// Turns is how many quarter turns clockwise to make.
	Turns int `json:"turns"`
	// Crop is the part to keep, of the image already turned.
	Crop Crop `json:"crop"`
}

// Crop is a part of an image, in fractions of its width and height. All of it
// is 0, 0, 1, 1.
type Crop struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Kinds names what the change does: "crop", "rotate" and "flip", with commas
// between.
func (c Change) Kinds() string {
	var kinds []string
	if c.Crop != (Crop{0, 0, 1, 1}) {
		kinds = append(kinds, "crop")
	}
	if c.turns() != 0 {
		kinds = append(kinds, "rotate")
	}
	if c.Flip {
		kinds = append(kinds, "flip")
	}
	return strings.Join(kinds, ",")
}

func (c Change) turns() int { return ((c.Turns % 4) + 4) % 4 }

// Apply returns the image in data, changed, in the same format. It keeps the
// color profile and, of a JPEG, the EXIF data, without the orientation, which
// the pixels have now, and the thumbnail, which would show what was cropped.
func Apply(data []byte, change Change) ([]byte, error) {
	if change.Kinds() == "" {
		return nil, ErrNothing
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if errors.Is(err, image.ErrFormat) || err == nil && format != "jpeg" && format != "png" {
		return nil, ErrFormat
	}
	if err != nil {
		return nil, err
	}
	if int64(config.Width)*int64(config.Height) > maxPixels {
		return nil, ErrTooLarge
	}
	if format == "png" {
		return applyPNG(data, change)
	}
	return applyJPEG(data, change)
}

func applyJPEG(data []byte, change Change) ([]byte, error) {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	meta := readJPEG(data)
	_, cmyk := img.(*image.CMYK)
	p := pixelsOf(img).orient(meta.orientation)
	if p, err = p.change(change); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, p.image(), &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	keep := meta.exif
	if !cmyk { // one is made RGB, which its profile is not of
		keep = append(keep, meta.profile...)
	}
	return insert(out.Bytes(), 2, keep), nil
}

func applyPNG(data []byte, change Change) ([]byte, error) {
	colors, animated := readPNG(data)
	if animated {
		return nil, ErrFormat // only its first picture would be left
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	p, err := pixelsOf(img).change(change)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, p.image()); err != nil {
		return nil, err
	}
	return insert(out.Bytes(), pngHeader, colors), nil
}

func insert(data []byte, at int, more []byte) []byte {
	out := make([]byte, 0, len(data)+len(more))
	return append(append(append(out, data[:at]...), more...), data[at:]...)
}

// pixels is an image whose pixels are size bytes each, w to a row.
type pixels struct {
	w, h, size int
	pix        []byte
	// image makes one of pixels like these an image again.
	wrap func(pix []byte, stride int, r image.Rectangle) image.Image
}

func (p pixels) image() image.Image {
	return p.wrap(p.pix, p.w*p.size, image.Rect(0, 0, p.w, p.h))
}

// pixelsOf returns the pixels of img, as they are where moving them about is
// all it takes.
func pixelsOf(img image.Image) pixels {
	r := img.Bounds()
	p := pixels{w: r.Dx(), h: r.Dy()}
	stride := 0
	switch m := img.(type) {
	case *image.NRGBA:
		p.size, p.pix, stride = 4, m.Pix, m.Stride
		p.wrap = func(b []byte, s int, r image.Rectangle) image.Image { return &image.NRGBA{Pix: b, Stride: s, Rect: r} }
	case *image.RGBA:
		p.size, p.pix, stride = 4, m.Pix, m.Stride
		p.wrap = func(b []byte, s int, r image.Rectangle) image.Image { return &image.RGBA{Pix: b, Stride: s, Rect: r} }
	case *image.NRGBA64:
		p.size, p.pix, stride = 8, m.Pix, m.Stride
		p.wrap = func(b []byte, s int, r image.Rectangle) image.Image {
			return &image.NRGBA64{Pix: b, Stride: s, Rect: r}
		}
	case *image.RGBA64:
		p.size, p.pix, stride = 8, m.Pix, m.Stride
		p.wrap = func(b []byte, s int, r image.Rectangle) image.Image { return &image.RGBA64{Pix: b, Stride: s, Rect: r} }
	case *image.Gray:
		p.size, p.pix, stride = 1, m.Pix, m.Stride
		p.wrap = func(b []byte, s int, r image.Rectangle) image.Image { return &image.Gray{Pix: b, Stride: s, Rect: r} }
	case *image.Gray16:
		p.size, p.pix, stride = 2, m.Pix, m.Stride
		p.wrap = func(b []byte, s int, r image.Rectangle) image.Image { return &image.Gray16{Pix: b, Stride: s, Rect: r} }
	case *image.Paletted:
		p.size, p.pix, stride = 1, m.Pix, m.Stride
		palette := m.Palette
		p.wrap = func(b []byte, s int, r image.Rectangle) image.Image {
			return &image.Paletted{Pix: b, Stride: s, Rect: r, Palette: palette}
		}
	default:
		rgba := image.NewRGBA(image.Rect(0, 0, p.w, p.h))
		draw.Draw(rgba, rgba.Rect, img, r.Min, draw.Src)
		return pixelsOf(rgba)
	}
	if stride != p.w*p.size {
		packed := make([]byte, 0, p.w*p.h*p.size)
		for y := range p.h {
			packed = append(packed, p.pix[y*stride:][:p.w*p.size]...)
		}
		p.pix = packed
	}
	return p
}

// orient turns p as the EXIF orientation o tells to show it.
func (p pixels) orient(o int) pixels {
	switch o {
	case 2:
		return p.flip()
	case 3:
		return p.turn(2)
	case 4:
		return p.flip().turn(2)
	case 5:
		return p.flip().turn(3)
	case 6:
		return p.turn(1)
	case 7:
		return p.flip().turn(1)
	case 8:
		return p.turn(3)
	}
	return p
}

func (p pixels) change(c Change) (pixels, error) {
	if c.Flip {
		p = p.flip()
	}
	return p.turn(c.turns()).crop(c.Crop)
}

// flip mirrors p, left to right.
func (p pixels) flip() pixels {
	return p.remap(p.w, p.h, func(x, y int) (int, int) { return p.w - 1 - x, y })
}

// turn turns p clockwise by n quarters.
func (p pixels) turn(n int) pixels {
	switch n {
	case 1:
		return p.remap(p.h, p.w, func(x, y int) (int, int) { return y, p.h - 1 - x })
	case 2:
		return p.remap(p.w, p.h, func(x, y int) (int, int) { return p.w - 1 - x, p.h - 1 - y })
	case 3:
		return p.remap(p.h, p.w, func(x, y int) (int, int) { return p.w - 1 - y, x })
	}
	return p
}

// remap makes an image of w by h, each pixel the one of p that from tells.
func (p pixels) remap(w, h int, from func(x, y int) (int, int)) pixels {
	out := p
	out.w, out.h, out.pix = w, h, make([]byte, len(p.pix))
	at := 0
	for y := range h {
		for x := range w {
			fx, fy := from(x, y)
			copy(out.pix[at:at+p.size], p.pix[(fy*p.w+fx)*p.size:])
			at += p.size
		}
	}
	return out
}

func (p pixels) crop(c Crop) (pixels, error) {
	x0, x1, err := span(c.X, c.Width, p.w)
	if err != nil {
		return p, err
	}
	y0, y1, err := span(c.Y, c.Height, p.h)
	if err != nil {
		return p, err
	}
	out := p
	out.w, out.h = x1-x0, y1-y0
	out.pix = make([]byte, 0, out.w*out.h*p.size)
	for y := y0; y < y1; y++ {
		out.pix = append(out.pix, p.pix[(y*p.w+x0)*p.size:(y*p.w+x1)*p.size]...)
	}
	return out, nil
}

// span returns the pixels, of n, from the fraction at on for size; one at
// least.
func span(at, size float64, n int) (int, int, error) {
	// Written so that NaN fails too.
	if !(at >= 0 && at <= 1 && size > 0 && size <= 1) {
		return 0, 0, errors.New("the crop is outside the image")
	}
	from := min(int(math.Round(at*float64(n))), n-1)
	to := min(int(math.Round((at+size)*float64(n))), n)
	return from, max(to, from+1), nil
}
