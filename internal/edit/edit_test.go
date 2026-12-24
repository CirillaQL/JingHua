package edit

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"testing"
)

var whole = Crop{0, 0, 1, 1}

// letters makes a gray image of rows, each letter a pixel.
func letters(rows ...string) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, len(rows[0]), len(rows)))
	for y, row := range rows {
		copy(img.Pix[y*img.Stride:], row)
	}
	return img
}

func rowsOf(t *testing.T, data []byte) string {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	r := img.Bounds()
	for y := range r.Dy() {
		if y > 0 {
			out += "/"
		}
		for x := range r.Dx() {
			out += string(rune(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y))
		}
	}
	return out
}

func encode(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestChanges(t *testing.T) {
	src := encode(t, letters("abc", "def"))
	for _, c := range []struct {
		change      Change
		want, kinds string
	}{
		{Change{Turns: 1, Crop: whole}, "da/eb/fc", "rotate"},
		{Change{Turns: 2, Crop: whole}, "fed/cba", "rotate"},
		{Change{Turns: 3, Crop: whole}, "cf/be/ad", "rotate"},
		{Change{Turns: -1, Crop: whole}, "cf/be/ad", "rotate"},
		{Change{Flip: true, Crop: whole}, "cba/fed", "flip"},
		{Change{Flip: true, Turns: 1, Crop: whole}, "fc/eb/da", "rotate,flip"},
		{Change{Crop: Crop{1. / 3, 0, 2. / 3, .5}}, "bc", "crop"},
		// Of the image turned.
		{Change{Turns: 1, Crop: Crop{0, 0, 1, 1. / 3}}, "da", "crop,rotate"},
		// One pixel at least.
		{Change{Crop: Crop{1, 1, 1e-9, 1e-9}}, "f", "crop"},
	} {
		got, err := Apply(src, c.change)
		if err != nil {
			t.Errorf("%+v: %v", c.change, err)
			continue
		}
		if rows := rowsOf(t, got); rows != c.want || c.change.Kinds() != c.kinds {
			t.Errorf("%+v = %s (%s), want %s (%s)", c.change, rows, c.change.Kinds(), c.want, c.kinds)
		}
	}
}

func TestRefused(t *testing.T) {
	src := encode(t, letters("ab"))
	if _, err := Apply(src, Change{Turns: 4, Crop: whole}); !errors.Is(err, ErrNothing) {
		t.Errorf("no change: %v", err)
	}
	for _, c := range []Crop{{}, {-.1, 0, 1, 1}, {0, 0, 2, 1}, {math.NaN(), 0, 1, 1}, {0, 0, math.Inf(1), 1}} {
		if _, err := Apply(src, Change{Crop: c}); err == nil {
			t.Errorf("crop %+v succeeded", c)
		}
	}
	var b bytes.Buffer
	_ = gif.Encode(&b, letters("ab"), nil)
	animated := insert(src, pngHeader, chunk("acTL", make([]byte, 8)))
	for name, data := range map[string][]byte{"GIF": b.Bytes(), "text": []byte("text"), "animated PNG": animated} {
		if _, err := Apply(data, Change{Turns: 1, Crop: whole}); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func chunk(name string, body []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	out = append(append(out, name...), body...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
}

func TestPNGKeepsColors(t *testing.T) {
	img := image.NewNRGBA64(image.Rect(0, 0, 2, 1))
	want := color.NRGBA64{0x1234, 0x5678, 0x9abc, 0x4321}
	img.SetNRGBA64(0, 0, want)
	gamma := chunk("gAMA", []byte{0, 0, 0xb1, 0x8f})
	got, err := Apply(insert(encode(t, img), pngHeader, gamma), Change{Flip: true, Crop: whole})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, gamma) {
		t.Error("the gamma is lost")
	}
	out, err := png.Decode(bytes.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	if c := out.At(1, 0); c != want {
		t.Errorf("a transparent pixel of 16 bits became %v", c)
	}
}

// exif is EXIF data with an orientation and a thumbnail.
func exif(orientation uint16, thumbnail string) []byte {
	le := binary.LittleEndian
	b := []byte("II*\x00")
	b = le.AppendUint32(b, 8)
	entry := func(tag, kind uint16, value uint32) {
		b = le.AppendUint16(b, tag)
		b = le.AppendUint16(b, kind)
		b = le.AppendUint32(b, 1)
		b = le.AppendUint32(b, value)
	}
	b = le.AppendUint16(b, 1)
	entry(0x0112, 3, uint32(orientation))
	b = le.AppendUint32(b, 26)
	b = le.AppendUint16(b, 2)
	entry(0x0201, 4, 56)
	entry(0x0202, 4, uint32(len(thumbnail)))
	b = le.AppendUint32(b, 0)
	return append(b, thumbnail...)
}

func segment(marker byte, body []byte) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xff, marker}, uint16(len(body)+2)), body...)
}

func TestJPEG(t *testing.T) {
	// Black at the left, white at the right; to show turned clockwise: black
	// at the top.
	img := image.NewGray(image.Rect(0, 0, 64, 32))
	for i := range img.Pix {
		if i%64 >= 32 {
			img.Pix[i] = 255
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	profile := segment(0xe2, []byte("ICC_PROFILE\x00\x01\x01profile"))
	tiff := exif(6, "SECRET THUMBNAIL")
	src := insert(b.Bytes(), 2, append(segment(0xe1, append([]byte("Exif\x00\x00"), tiff...)), profile...))
	before := bytes.Clone(src)

	// The top half as it shows.
	got, err := Apply(src, Change{Crop: Crop{0, 0, 1, .5}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(src, before) {
		t.Error("the image given was changed")
	}
	out, err := jpeg.Decode(bytes.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	if out.Bounds() != image.Rect(0, 0, 32, 32) {
		t.Fatalf("size = %v", out.Bounds())
	}
	if y := color.GrayModel.Convert(out.At(16, 16)).(color.Gray).Y; y > 20 {
		t.Errorf("the wrong half was kept: %d", y)
	}
	if !bytes.Contains(got, profile) {
		t.Error("the color profile is lost")
	}
	if bytes.Contains(got, []byte("SECRET")) {
		t.Error("the thumbnail of what was cropped is left")
	}
	if m := readJPEG(got); m.exif == nil || m.orientation != 1 {
		t.Errorf("EXIF: %d bytes, orientation %d", len(m.exif), m.orientation)
	}
}

func TestDamagedEXIF(t *testing.T) {
	good := exif(6, "thumbnail")
	for n := range good {
		cleanEXIF(bytes.Clone(good[:n])) // must not panic
	}
	if _, ok := cleanEXIF(bytes.Clone(good[:len(good)-1])); ok {
		t.Error("a thumbnail that is cut was taken for whole")
	}
}
