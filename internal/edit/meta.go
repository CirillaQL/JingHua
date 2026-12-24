package edit

import (
	"bytes"
	"encoding/binary"
)

// jpegMeta is what an edited JPEG takes from the one there was, besides its
// pixels.
type jpegMeta struct {
	// orientation is EXIF's, 1 to 8, or 0 when there is none.
	orientation int
	// exif and profile are whole segments.
	exif, profile []byte
}

// readJPEG reads the segments of a JPEG up to its pixels.
func readJPEG(data []byte) jpegMeta {
	var m jpegMeta
	for pos := 2; pos+4 <= len(data) && data[pos] == 0xff; {
		marker := data[pos+1]
		if marker == 0xff { // a fill byte
			pos++
			continue
		}
		size := int(binary.BigEndian.Uint16(data[pos+2:]))
		end := pos + 2 + size
		if marker == 0xda || marker == 0xd9 || size < 2 || end > len(data) {
			break
		}
		segment := data[pos:end]
		switch {
		case marker == 0xe1 && m.exif == nil && bytes.HasPrefix(segment[4:], []byte("Exif\x00\x00")):
			exif := bytes.Clone(segment)
			// One that can't be read whole might show what was cropped.
			if o, ok := cleanEXIF(exif[10:]); ok {
				m.orientation, m.exif = o, exif
			}
		case marker == 0xe2 && bytes.HasPrefix(segment[4:], []byte("ICC_PROFILE\x00")):
			m.profile = append(m.profile, segment...)
		}
		pos = end
	}
	return m
}

// cleanEXIF takes the orientation and the thumbnail out of EXIF data, in
// place, and returns the orientation there was, 0 for none. It reports
// whether it could read the data.
func cleanEXIF(tiff []byte) (orientation int, ok bool) {
	if len(tiff) < 8 {
		return 0, false
	}
	var order binary.ByteOrder
	switch string(tiff[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return 0, false
	}
	// directory returns the entries of the one at pos, 12 bytes each, and
	// where the position of the next one is.
	directory := func(pos int64) ([]byte, int64, bool) {
		if pos < 8 || pos+2 > int64(len(tiff)) {
			return nil, 0, false
		}
		end := pos + 2 + 12*int64(order.Uint16(tiff[pos:]))
		if end+4 > int64(len(tiff)) {
			return nil, 0, false
		}
		return tiff[pos+2 : end], end, true
	}

	entries, next, ok := directory(int64(order.Uint32(tiff[4:])))
	if !ok {
		return 0, false
	}
	for ; len(entries) > 0; entries = entries[12:] {
		if order.Uint16(entries) != 0x0112 {
			continue
		}
		if o := int(order.Uint16(entries[8:])); o >= 1 && o <= 8 {
			orientation = o
		}
		order.PutUint16(entries[8:], 1)
	}

	// The second directory is the thumbnail's.
	second := int64(order.Uint32(tiff[next:]))
	if second == 0 {
		return orientation, true
	}
	order.PutUint32(tiff[next:], 0)
	if entries, _, ok = directory(second); !ok {
		return orientation, false
	}
	var at, size int64
	for ; len(entries) > 0; entries = entries[12:] {
		switch order.Uint16(entries) {
		case 0x0201:
			at = int64(order.Uint32(entries[8:]))
		case 0x0202:
			size = int64(order.Uint32(entries[8:]))
		case 0x0111: // not a JPEG, but pixels in strips
			return orientation, false
		}
	}
	if at+size > int64(len(tiff)) {
		return orientation, false
	}
	clear(tiff[at : at+size])
	return orientation, true
}

// pngHeader is the size of a PNG's signature and its first chunk.
const pngHeader = 8 + 25

// readPNG returns the chunks of a PNG that tell what its colors are, whole,
// and whether it is animated.
func readPNG(data []byte) (colors []byte, animated bool) {
	for pos := pngHeader; pos+12 <= len(data); {
		size := int64(binary.BigEndian.Uint32(data[pos:]))
		end := int64(pos) + 12 + size
		if end > int64(len(data)) {
			break
		}
		switch string(data[pos+4 : pos+8]) {
		case "cICP", "iCCP", "sRGB", "gAMA", "cHRM":
			colors = append(colors, data[pos:end]...)
		case "acTL":
			animated = true
		case "IDAT":
			return colors, animated
		}
		pos = int(end)
	}
	return colors, animated
}
