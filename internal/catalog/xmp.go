package catalog

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/CirillaQL/JingHua/locales"
)

// ExportResult tells what an export did, with names of images.
type ExportResult struct {
	// Written is the number of XMP files written.
	Written int `json:"written"`
	// Kept are the images whose XMP file another program made, left as is.
	Kept []string `json:"kept"`
	// Failed are the images whose XMP file could not be written, and Error
	// why the first could not.
	Failed []string `json:"failed"`
	Error  string   `json:"error,omitempty"`
}

// toolkit names the maker in the XMP files, which tells them from those of
// other programs: a program that writes one puts its own name there.
const toolkit = `x:xmptk="JingHua"`

var errForeign = errors.New("XMP file of another program")

// ExportXMP writes the tags of the images at paths to XMP files next to
// them: photo.jpg.xmp for photo.jpg. Images without tags get none, though
// one exported before is brought up to date. It replaces no file of another
// program, which may hold its edits of the image.
func (c *Catalog) ExportXMP(paths []string) (ExportResult, error) {
	out := ExportResult{Kept: []string{}, Failed: []string{}}
	if _, err := c.Tags(); err != nil {
		return out, err // no database: every image would fail
	}
	for _, p := range paths {
		tags, err := c.ImageTags(p)
		if err == nil {
			var written bool
			if written, err = writeXMP(p+".xmp", tags); written {
				out.Written++
			}
		}
		switch {
		case errors.Is(err, errForeign):
			out.Kept = append(out.Kept, filepath.Base(p))
		case err != nil:
			if out.Error == "" {
				out.Error = err.Error()
				if errors.Is(err, fs.ErrPermission) {
					out.Error = locales.ErrNoWritePermission()
				}
			}
			out.Failed = append(out.Failed, filepath.Base(p))
		}
	}
	return out, nil
}

// writeXMP writes tags to file, and reports whether it did.
func writeXMP(file string, tags []string) (bool, error) {
	info, err := os.Lstat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if len(tags) == 0 {
			return false, nil
		}
	case err != nil:
		return false, err
	case !info.Mode().IsRegular():
		return false, errForeign
	default:
		old, err := os.ReadFile(file)
		if err != nil {
			return false, err
		}
		if !bytes.Contains(old, []byte(toolkit)) {
			return false, errForeign
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(file), ".jinghua-*.xmp")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(xmp(tags))
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return false, err
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return false, err
	}
	return true, nil
}

// xmp returns an XMP packet with tags as the keywords, dc:subject.
func xmp(tags []string) []byte {
	var b strings.Builder
	b.WriteString("<?xpacket begin=\"\ufeff\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>\n" +
		`<x:xmpmeta xmlns:x="adobe:ns:meta/" ` + toolkit + `>
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/">
   <dc:subject>
    <rdf:Bag>
`)
	for _, t := range tags {
		b.WriteString("     <rdf:li>")
		_ = xml.EscapeText(&b, []byte(t))
		b.WriteString("</rdf:li>\n")
	}
	b.WriteString(`    </rdf:Bag>
   </dc:subject>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>
`)
	return []byte(b.String())
}
