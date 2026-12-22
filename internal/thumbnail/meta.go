package thumbnail

import (
	"bytes"
	"encoding/binary"
	"io"
)

// meta is what a thumbnail takes from the image besides its pixels.
type meta struct {
	// orientation is EXIF's, 1 to 8, or 0 when there is none.
	orientation int
	// profile is the JPEG segments of the color profile, whole.
	profile []byte
}

func readMeta(r io.ReaderAt, format string) meta {
	switch format {
	case "jpeg":
		return jpegMeta(r)
	case "tiff":
		return meta{orientation: tiffOrientation(r)}
	}
	return meta{}
}

// jpegMeta reads the segments of a JPEG up to its pixels.
func jpegMeta(r io.ReaderAt) meta {
	var m meta
	pos := int64(2) // after the start of the image
	for {
		var head [4]byte
		if _, err := r.ReadAt(head[:], pos); err != nil || head[0] != 0xff {
			return m
		}
		if head[1] == 0xff { // a fill byte
			pos++
			continue
		}
		marker, size := head[1], int64(binary.BigEndian.Uint16(head[2:]))
		if marker == 0xda || marker == 0xd9 || size < 2 {
			return m
		}
		if marker == 0xe1 || marker == 0xe2 {
			segment := make([]byte, 2+size)
			if _, err := r.ReadAt(segment, pos); err != nil {
				return m
			}
			body := segment[4:]
			if exif, ok := bytes.CutPrefix(body, []byte("Exif\x00\x00")); ok && marker == 0xe1 && m.orientation == 0 {
				m.orientation = tiffOrientation(bytes.NewReader(exif))
			}
			if marker == 0xe2 && bytes.HasPrefix(body, []byte("ICC_PROFILE\x00")) {
				m.profile = append(m.profile, segment...)
			}
		}
		pos += 2 + size
	}
}

// tiffOrientation reads the orientation of the first image of a TIFF file,
// which EXIF data is too.
func tiffOrientation(r io.ReaderAt) int {
	var head [8]byte
	if _, err := r.ReadAt(head[:], 0); err != nil {
		return 0
	}
	var order binary.ByteOrder
	switch string(head[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return 0
	}
	pos := int64(order.Uint32(head[4:]))
	var count [2]byte
	if _, err := r.ReadAt(count[:], pos); err != nil {
		return 0
	}
	for i := range int64(order.Uint16(count[:])) {
		var entry [12]byte
		if _, err := r.ReadAt(entry[:], pos+2+12*i); err != nil {
			return 0
		}
		if order.Uint16(entry[:]) == 0x0112 {
			if o := int(order.Uint16(entry[8:])); o >= 1 && o <= 8 {
				return o
			}
			return 0
		}
	}
	return 0
}
