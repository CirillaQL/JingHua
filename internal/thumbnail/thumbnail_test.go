package thumbnail

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/CirillaQL/JingHua/internal/library"
)

var red, blue = color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}

// halves is an image of w by h, red on the left and blue on the right.
func halves(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := red
			if x >= w/2 {
				c = blue
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func is(c color.Color, want color.RGBA) bool {
	r, g, b, _ := c.RGBA()
	near := func(a uint32, b uint8) bool { d := int(a>>8) - int(b); return d > -40 && d < 40 }
	return near(r, want.R) && near(g, want.G) && near(b, want.B)
}

func jpegOf(t *testing.T, img image.Image, segments ...[]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	out := append([]byte{}, b.Bytes()[:2]...)
	for _, s := range segments {
		out = append(out, s...)
	}
	return append(out, b.Bytes()[2:]...)
}

func segment(marker byte, body string) []byte {
	out := binary.BigEndian.AppendUint16([]byte{0xff, marker}, uint16(len(body)+2))
	return append(out, body...)
}

func exif(orientation byte) []byte {
	return segment(0xe1, "Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"+string(rune(orientation))+"\x00\x00\x00\x00\x00\x00")
}

type fixture struct {
	*Server
	t    *testing.T
	pics string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	pics := filepath.Join(root, "pics")
	if err := os.Mkdir(pics, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := library.Open(filepath.Join(root, "folders.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Add(pics); err != nil {
		t.Fatal(err)
	}
	f := &fixture{Server: New(filepath.Join(root, "cache"), store), t: t, pics: pics}
	t.Cleanup(f.settle)
	return f
}

func (f *fixture) write(name string, data []byte) string {
	f.t.Helper()
	path := filepath.Join(f.pics, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func (f *fixture) get(path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	f.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://localhost/thumbnail?path="+url.QueryEscape(path), nil))
	return w
}

// thumb returns the thumbnail of the image at path, decoded.
func (f *fixture) thumb(path string) (image.Image, string) {
	f.t.Helper()
	w := f.get(path)
	if w.Code != http.StatusOK {
		f.t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	img, format, err := image.Decode(w.Body)
	if err != nil {
		f.t.Fatalf("%s: %v", path, err)
	}
	if got := w.Header().Get("Content-Type"); got != "image/"+format {
		f.t.Errorf("%s: Content-Type %s of a %s", path, got, format)
	}
	return img, format
}

// settle waits for trim to end.
func (f *fixture) settle() {
	for {
		f.mu.Lock()
		done := !f.trimming
		f.mu.Unlock()
		if done {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (f *fixture) cached() []string {
	var files []string
	filepath.WalkDir(f.dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			files = append(files, p)
		}
		return nil
	})
	return files
}

func TestShrinksAndCaches(t *testing.T) {
	f := newFixture(t)
	path := f.write("a.jpg", jpegOf(t, halves(4000, 2000)))
	img, format := f.thumb(path)
	if img.Bounds().Dx() != 480 || img.Bounds().Dy() != 240 || format != "jpeg" {
		t.Fatalf("thumbnail is a %s of %v", format, img.Bounds())
	}
	if !is(img.At(60, 120), red) || !is(img.At(420, 120), blue) {
		t.Fatal("its colors are wrong")
	}
	files := f.cached()
	if len(files) != 1 {
		t.Fatalf("cached: %v", files)
	}

	// The next one comes from the cache.
	if err := os.WriteFile(files[0], []byte("from the cache"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := f.get(path).Body.String(); got != "from the cache" {
		t.Fatalf("made again: %d bytes", len(got))
	}
	// Not once the image changed.
	f.write("a.jpg", jpegOf(t, halves(800, 1600)))
	if img, _ := f.thumb(path); img.Bounds().Dy() != 480 {
		t.Fatalf("after a change: %v", img.Bounds())
	}
	// A cache deleted is made again.
	f.settle()
	os.RemoveAll(f.dir)
	f.thumb(path)
}

func TestOrientation(t *testing.T) {
	f := newFixture(t)
	// Where the red left half shows, for each orientation.
	at := map[byte][2]int{1: {0, 1}, 2: {2, 1}, 3: {2, 1}, 4: {0, 1}, 5: {1, 0}, 6: {1, 0}, 7: {1, 2}, 8: {1, 2}}
	for o, p := range at {
		path := f.write("o"+string('0'+rune(o))+".jpg", jpegOf(t, halves(1000, 500), exif(o)))
		img, _ := f.thumb(path)
		b := img.Bounds()
		if wide := o < 5; wide != (b.Dx() > b.Dy()) {
			t.Errorf("orientation %d: %v", o, b)
		}
		x, y := b.Dx()*(1+2*p[0])/6, b.Dy()*(1+2*p[1])/6
		if !is(img.At(x, y), red) || !is(img.At(b.Dx()-1-x, b.Dy()-1-y), blue) {
			t.Errorf("orientation %d is turned wrong", o)
		}
	}
}

func TestOrientSameAsCorners(t *testing.T) {
	// The corner of the stored image that shows at the top left.
	want := map[int]image.Point{2: {2, 0}, 3: {2, 1}, 4: {0, 1}, 5: {0, 0}, 6: {0, 1}, 7: {2, 1}, 8: {2, 0}}
	for o, p := range want {
		img := image.NewRGBA(image.Rect(0, 0, 3, 2))
		img.SetRGBA(p.X, p.Y, red)
		if got := orient(img, o).RGBAAt(0, 0); got != red {
			t.Errorf("orientation %d: the top left is not %v", o, p)
		}
	}
}

// Photos are reduced by whole numbers first, whatever the sampling of their
// colors and however the squares fit.
func TestReduce(t *testing.T) {
	for _, ratio := range []image.YCbCrSubsampleRatio{
		image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420,
		image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410,
	} {
		for _, size := range []image.Point{{400, 200}, {401, 203}, {7, 5}, {1, 1}} {
			img := image.NewYCbCr(image.Rectangle{Max: size}, ratio)
			for y := range size.Y {
				for x := range size.X {
					c := red
					if x >= size.X/2 && size.X > 1 {
						c = blue
					}
					i, j := img.YOffset(x, y), img.COffset(x, y)
					img.Y[i], img.Cb[j], img.Cr[j] = color.RGBToYCbCr(c.R, c.G, c.B)
				}
			}
			for _, n := range []int{2, 3, 4} {
				got := reduce(img, n)
				b := got.Bounds()
				if b.Dx() != (size.X+n-1)/n || b.Dy() != (size.Y+n-1)/n {
					t.Fatalf("%v %v by %d: %v", ratio, size, n, b)
				}
				if size.X < 100 {
					continue
				}
				if !is(got.At(2, b.Dy()-1), red) || !is(got.At(b.Dx()-1, b.Dy()-1), blue) || !is(got.At(b.Dx()-1, 0), blue) {
					t.Errorf("%v %v by %d: wrong colors", ratio, size, n)
				}
			}
		}
	}
}

func TestKeepsColorProfile(t *testing.T) {
	f := newFixture(t)
	profile := segment(0xe2, "ICC_PROFILE\x00\x01\x01a wide gamut")
	w := f.get(f.write("p3.jpg", jpegOf(t, halves(1000, 500), profile)))
	if !bytes.Contains(w.Body.Bytes(), profile) {
		t.Fatal("the color profile is lost")
	}
	if _, err := jpeg.Decode(w.Body); err != nil {
		t.Fatal(err)
	}
}

func TestTransparent(t *testing.T) {
	f := newFixture(t)
	img := halves(1000, 1000)
	for y := range 500 {
		for x := range 1000 {
			img.SetRGBA(x, y, color.RGBA{})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	got, format := f.thumb(f.write("a.png", b.Bytes()))
	if _, _, _, a := got.At(10, 10).RGBA(); a != 0 || format != "png" {
		t.Fatalf("a %s with alpha %d", format, a)
	}
}

func TestServesOriginal(t *testing.T) {
	f := newFixture(t)
	var small bytes.Buffer
	gif.Encode(&small, halves(100, 50), nil)
	for name, data := range map[string][]byte{"small.gif": small.Bytes(), "broken.jpg": []byte("not an image")} {
		if w := f.get(f.write(name, data)); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), data) {
			t.Errorf("%s: %d, %d bytes", name, w.Code, w.Body.Len())
		}
	}
	if files := f.cached(); len(files) != 0 {
		t.Errorf("cached: %v", files)
	}
}

func TestRefuses(t *testing.T) {
	f := newFixture(t)
	outside := filepath.Join(filepath.Dir(f.pics), "secret.jpg")
	os.WriteFile(outside, jpegOf(t, halves(1000, 500)), 0o644)
	if w := f.get(outside); w.Code != http.StatusForbidden {
		t.Errorf("outside the granted folders: %d", w.Code)
	}
	if w := f.get(filepath.Join(f.pics, "missing.jpg")); w.Code != http.StatusNotFound {
		t.Errorf("missing: %d", w.Code)
	}

	// A cached one is refused too once its folder is not granted.
	path := f.write("a.jpg", jpegOf(t, halves(1000, 500)))
	f.thumb(path)
	if err := f.store.Remove(f.pics); err != nil {
		t.Fatal(err)
	}
	if w := f.get(path); w.Code != http.StatusForbidden {
		t.Errorf("after the folder was removed: %d", w.Code)
	}
}

func TestTooManyPixels(t *testing.T) {
	f := newFixture(t)
	data := jpegOf(t, halves(1000, 500))
	i := bytes.Index(data, []byte{0xff, 0xc0}) // the frame, with the size
	binary.BigEndian.PutUint16(data[i+5:], 60000)
	binary.BigEndian.PutUint16(data[i+7:], 60000)
	if w := f.get(f.write("bomb.jpg", data)); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d", w.Code)
	}
}

func TestTrim(t *testing.T) {
	f := newFixture(t)
	f.settle()
	for i, name := range []string{"aa/old", "aa/older", "bb/new"} {
		p := filepath.Join(f.dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, make([]byte, 100), 0o600)
		used := time.Now().Add(-time.Duration([]int{5, 9, 1}[i]) * time.Hour)
		os.Chtimes(p, used, used)
	}
	f.max = 250
	f.trim()
	if files := f.cached(); len(files) != 2 || f.size != 200 {
		t.Fatalf("left %v, %d bytes", files, f.size)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "aa", "older")); err == nil {
		t.Fatal("the one not used for longest is still there")
	}
}

func TestCanceledWhileWaiting(t *testing.T) {
	f := newFixture(t)
	for range cap(f.slots) {
		f.slots <- struct{}{}
	}
	image, err := f.store.Image(f.write("a.jpg", jpegOf(t, halves(1000, 500))))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Server.get(ctx, image); err != context.Canceled {
		t.Fatalf("err = %v", err)
	}
}

// A HEIC image turned by its orientation shows as the JPEG it is made from.
func TestSystemFormats(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS converts them")
	}
	f := newFixture(t)
	from := filepath.Join(t.TempDir(), "from.jpg")
	os.WriteFile(from, jpegOf(t, halves(1000, 500), exif(6)), 0o644)
	for _, format := range []string{"heic", "avif"} {
		path := filepath.Join(f.pics, "a."+format)
		if out, err := exec.Command("/usr/bin/sips", "-s", "format", format, from, "--out", path).CombinedOutput(); err != nil {
			t.Skipf("sips can't make %s: %s", format, out)
		}
		img, _ := f.thumb(path)
		b := img.Bounds()
		if max(b.Dx(), b.Dy()) != Size {
			t.Fatalf("%s: %v", format, b)
		}
		if format == "avif" {
			continue // sips writes no orientation to one
		}
		if b.Dx() != 240 || !is(img.At(120, 60), red) || !is(img.At(120, 420), blue) {
			t.Errorf("%s is turned wrong", format)
		}
	}
}

func BenchmarkRender12MP(b *testing.B) {
	path := filepath.Join(b.TempDir(), "a.jpg")
	img := image.NewRGBA(image.Rect(0, 0, 4032, 3024))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * i >> 9)
	}
	var data bytes.Buffer
	jpeg.Encode(&data, img, &jpeg.Options{Quality: 90})
	os.WriteFile(path, data.Bytes(), 0o644)
	for b.Loop() {
		if _, err := render(context.Background(), path); err != nil {
			b.Fatal(err)
		}
	}
}
