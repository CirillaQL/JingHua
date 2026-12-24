// Package comfyui reads ComfyUI workflow and prompt metadata embedded in
// PNG, WebP and JPEG images, and extracts key generation parameters from it.
package comfyui

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf16"
)

const (
	// maxChunkBytes bounds a single metadata chunk (compressed or uncompressed)
	// so malformed files cannot exhaust memory.
	maxChunkBytes = 16 << 20 // 16 MiB
)

// Workflow is the ComfyUI metadata embedded in an image.
type Workflow struct {
	// Found reports whether the image holds ComfyUI workflow or prompt metadata.
	Found bool `json:"found"`
	// Nodes is the number of nodes in the workflow (or prompt graph).
	Nodes int `json:"nodes"`
	// Positive and Negative are the extracted prompt texts, if any.
	Positive []string `json:"positive"`
	Negative []string `json:"negative"`
	// Models and LoRAs are the model and LoRA names found in the graph.
	Models []string `json:"models"`
	LoRAs  []string `json:"loras"`
	// Samplers are the sampling parameters found in the graph.
	Samplers []Sampler `json:"samplers"`
	// WorkflowJSON is the pretty-printed ComfyUI UI workflow JSON, if present.
	WorkflowJSON string `json:"workflowJSON,omitempty"`
	// PromptJSON is the pretty-printed ComfyUI API prompt JSON, if present.
	PromptJSON string `json:"promptJSON,omitempty"`
}

// Sampler holds the generation parameters of a sampler node.
type Sampler struct {
	Seed      string `json:"seed,omitempty"`
	Steps     string `json:"steps,omitempty"`
	CFG       string `json:"cfg,omitempty"`
	Sampler   string `json:"sampler,omitempty"`
	Scheduler string `json:"scheduler,omitempty"`
	Denoise   string `json:"denoise,omitempty"`
}

// rawMeta holds the raw JSON strings extracted from image chunks.
type rawMeta struct {
	workflow string
	prompt   string
}

// ReadFile reads ComfyUI metadata from the image file at path.
// Non-ComfyUI images and unsupported formats return Workflow{Found: false}, nil.
func ReadFile(path string) (Workflow, error) {
	f, err := os.Open(path)
	if err != nil {
		return Workflow{}, err
	}
	defer f.Close()
	return Read(f)
}

// Read reads ComfyUI metadata from an image stream.
func Read(r io.ReadSeeker) (Workflow, error) {
	var head [12]byte
	n, err := io.ReadFull(r, head[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return Workflow{}, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return Workflow{}, err
	}

	var raw rawMeta
	switch {
	case n >= 8 && bytes.Equal(head[:8], pngSig):
		raw = readPNG(r)
	case n >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		raw = readWebP(r)
	case n >= 2 && head[0] == 0xff && head[1] == 0xd8:
		raw = readJPEG(r)
	default:
		return emptyWorkflow(), nil
	}

	return parseRaw(raw), nil
}

// RawJSON returns the compact or indented raw JSON for kind ("workflow" or "prompt")
// from the image at path, or empty string if that kind is not present.
func RawJSON(path, kind string) (string, error) {
	wf, err := ReadFile(path)
	if err != nil {
		return "", err
	}
	switch kind {
	case "workflow":
		return wf.WorkflowJSON, nil
	case "prompt":
		return wf.PromptJSON, nil
	default:
		return "", nil
	}
}

func emptyWorkflow() Workflow {
	return Workflow{
		Positive: []string{},
		Negative: []string{},
		Models:   []string{},
		LoRAs:    []string{},
		Samplers: []Sampler{},
	}
}

// ---- PNG ----

var pngSig = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

func readPNG(r io.ReadSeeker) rawMeta {
	var raw rawMeta
	if _, err := r.Seek(8, io.SeekStart); err != nil {
		return raw
	}
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return raw
		}
		length := int64(binary.BigEndian.Uint32(hdr[:4]))
		kind := string(hdr[4:8])
		if kind == "IEND" {
			return raw
		}
		if (kind != "tEXt" && kind != "zTXt" && kind != "iTXt") || length <= 0 || length > maxChunkBytes {
			if _, err := r.Seek(length+4, io.SeekCurrent); err != nil {
				return raw
			}
			continue
		}
		data := make([]byte, length)
		if _, err := io.ReadFull(r, data); err != nil {
			return raw
		}
		// Skip CRC.
		if _, err := r.Seek(4, io.SeekCurrent); err != nil {
			return raw
		}
		var key, val string
		var ok bool
		switch kind {
		case "tEXt":
			key, val, ok = parsePNGtEXt(data)
		case "zTXt":
			key, val, ok = parsePNGzTXt(data)
		case "iTXt":
			key, val, ok = parsePNGiTXt(data)
		}
		if ok {
			assignMeta(&raw, key, val)
		}
	}
}

func parsePNGtEXt(data []byte) (string, string, bool) {
	i := bytes.IndexByte(data, 0)
	if i <= 0 {
		return "", "", false
	}
	return string(data[:i]), string(data[i+1:]), true
}

func parsePNGzTXt(data []byte) (string, string, bool) {
	i := bytes.IndexByte(data, 0)
	if i <= 0 || i+2 > len(data) || data[i+1] != 0 {
		return "", "", false
	}
	text, ok := inflateZlib(data[i+2:])
	if !ok {
		return "", "", false
	}
	return string(data[:i]), text, true
}

func parsePNGiTXt(data []byte) (string, string, bool) {
	i := bytes.IndexByte(data, 0)
	if i <= 0 || i+3 > len(data) {
		return "", "", false
	}
	key := string(data[:i])
	compFlag := data[i+1]
	compMethod := data[i+2]
	rest := data[i+3:]
	// Skip language tag\0 and translated keyword\0.
	langEnd := bytes.IndexByte(rest, 0)
	if langEnd < 0 {
		return "", "", false
	}
	rest = rest[langEnd+1:]
	transEnd := bytes.IndexByte(rest, 0)
	if transEnd < 0 {
		return "", "", false
	}
	rest = rest[transEnd+1:]
	if compFlag == 0 {
		return key, string(rest), true
	}
	if compFlag == 1 && compMethod == 0 {
		text, ok := inflateZlib(rest)
		if !ok {
			return "", "", false
		}
		return key, text, true
	}
	return "", "", false
}

func inflateZlib(data []byte) (string, bool) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return "", false
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, maxChunkBytes+1))
	if err != nil || len(out) > maxChunkBytes {
		return "", false
	}
	return string(out), true
}

// ---- WebP ----

func readWebP(r io.ReadSeeker) rawMeta {
	var raw rawMeta
	if _, err := r.Seek(12, io.SeekStart); err != nil {
		return raw
	}
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return raw
		}
		fourCC := string(hdr[:4])
		size := int64(binary.LittleEndian.Uint32(hdr[4:8]))
		pad := size & 1
		if fourCC == "EXIF" && size > 0 && size <= maxChunkBytes {
			data := make([]byte, size)
			if _, err := io.ReadFull(r, data); err != nil {
				return raw
			}
			if pad == 1 {
				_, _ = r.Seek(1, io.SeekCurrent)
			}
			tiff := data
			if stripped, ok := bytes.CutPrefix(data, []byte("Exif\x00\x00")); ok {
				tiff = stripped
			}
			readEXIF(&raw, tiff)
			continue
		}
		if _, err := r.Seek(size+pad, io.SeekCurrent); err != nil {
			return raw
		}
	}
}

// ---- JPEG ----

func readJPEG(r io.ReadSeeker) rawMeta {
	var raw rawMeta
	if _, err := r.Seek(2, io.SeekStart); err != nil {
		return raw
	}
	var buf [4]byte
	for {
		if _, err := io.ReadFull(r, buf[:2]); err != nil || buf[0] != 0xff {
			return raw
		}
		marker := buf[1]
		for marker == 0xff {
			if _, err := io.ReadFull(r, buf[1:2]); err != nil {
				return raw
			}
			marker = buf[1]
		}
		// SOS or EOI: stop before pixel data.
		if marker == 0xda || marker == 0xd9 {
			return raw
		}
		// Standalone markers without length (RST0-RST7, TEM).
		if (marker >= 0xd0 && marker <= 0xd7) || marker == 0x01 {
			continue
		}
		if _, err := io.ReadFull(r, buf[2:4]); err != nil {
			return raw
		}
		size := int64(binary.BigEndian.Uint16(buf[2:4]))
		if size < 2 {
			return raw
		}
		payloadLen := size - 2
		if (marker == 0xe1 || marker == 0xfe) && payloadLen > 0 && payloadLen <= maxChunkBytes {
			data := make([]byte, payloadLen)
			if _, err := io.ReadFull(r, data); err != nil {
				return raw
			}
			if marker == 0xe1 {
				if tiff, ok := bytes.CutPrefix(data, []byte("Exif\x00\x00")); ok {
					readEXIF(&raw, tiff)
				}
			} else if marker == 0xfe {
				assignText(&raw, string(data))
			}
			continue
		}
		if _, err := r.Seek(payloadLen, io.SeekCurrent); err != nil {
			return raw
		}
	}
}

// ---- EXIF / TIFF ----

func readEXIF(raw *rawMeta, tiff []byte) {
	if len(tiff) < 8 {
		return
	}
	var order binary.ByteOrder
	switch string(tiff[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return
	}
	ifd0 := int64(order.Uint32(tiff[4:8]))
	readIFD(raw, tiff, order, ifd0, 0)
}

func readIFD(raw *rawMeta, tiff []byte, order binary.ByteOrder, offset int64, depth int) {
	if depth > 2 || offset < 8 || offset+2 > int64(len(tiff)) {
		return
	}
	count := int64(order.Uint16(tiff[offset : offset+2]))
	end := offset + 2 + count*12
	if end > int64(len(tiff)) {
		return
	}
	for i := range count {
		entry := tiff[offset+2+i*12 : offset+2+(i+1)*12]
		tag := order.Uint16(entry[0:2])
		typ := order.Uint16(entry[2:4])
		cnt := int64(order.Uint32(entry[4:8]))
		if tag == 0x8769 && (typ == 4 || typ == 3) && cnt == 1 {
			sub := int64(order.Uint32(entry[8:12]))
			readIFD(raw, tiff, order, sub, depth+1)
			continue
		}
		switch tag {
		case 0x010e, 0x010f, 0x0110, 0x9286:
			valBytes := readIFDBytes(tiff, order, entry, typ, cnt)
			if len(valBytes) == 0 {
				continue
			}
			text := decodeEXIFString(tag, valBytes, order)
			assignText(raw, text)
		}
	}
}

func readIFDBytes(tiff []byte, order binary.ByteOrder, entry []byte, typ uint16, cnt int64) []byte {
	// ASCII (2), BYTE (1), UNDEFINED (7) -> 1 byte per element.
	if typ != 1 && typ != 2 && typ != 7 {
		return nil
	}
	if cnt <= 0 || cnt > maxChunkBytes {
		return nil
	}
	if cnt <= 4 {
		return entry[8 : 8+cnt]
	}
	off := int64(order.Uint32(entry[8:12]))
	if off < 0 || off+cnt > int64(len(tiff)) {
		return nil
	}
	return tiff[off : off+cnt]
}

func decodeEXIFString(tag uint16, data []byte, order binary.ByteOrder) string {
	if tag == 0x9286 && len(data) >= 8 {
		prefix := data[:8]
		body := data[8:]
		switch {
		case bytes.Equal(prefix, []byte("ASCII\x00\x00\x00")):
			return strings.TrimRight(string(body), "\x00")
		case bytes.Equal(prefix, []byte("UNICODE\x00")):
			return decodeUTF16(body, order)
		}
	}
	return strings.TrimRight(string(data), "\x00")
}

func decodeUTF16(b []byte, order binary.ByteOrder) string {
	if len(b) < 2 {
		return ""
	}
	// Check BOM if present.
	if b[0] == 0xfe && b[1] == 0xff {
		order = binary.BigEndian
		b = b[2:]
	} else if b[0] == 0xff && b[1] == 0xfe {
		order = binary.LittleEndian
		b = b[2:]
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[i*2 : i*2+2])
	}
	return strings.TrimRight(string(utf16.Decode(u)), "\x00")
}

// ---- Metadata assignment ----

func assignMeta(raw *rawMeta, key, val string) {
	val = strings.TrimSpace(val)
	if val == "" {
		return
	}
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "workflow":
		if raw.workflow == "" {
			raw.workflow = val
		}
	case "prompt":
		if raw.prompt == "" {
			raw.prompt = val
		}
	}
}

func assignText(raw *rawMeta, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	lower := strings.ToLower(text)
	switch {
	case strings.HasPrefix(lower, "workflow:"):
		assignMeta(raw, "workflow", text[len("workflow:"):])
		return
	case strings.HasPrefix(lower, "prompt:"):
		assignMeta(raw, "prompt", text[len("prompt:"):])
		return
	}
	if !strings.HasPrefix(text, "{") {
		return
	}
	// Could be a wrapper object {"workflow": ..., "prompt": ...} or a direct
	// workflow/prompt JSON object.
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &obj); err != nil {
		return
	}
	if wf, ok := obj["workflow"]; ok {
		assignRawOrString(raw, "workflow", wf)
	}
	if pr, ok := obj["prompt"]; ok {
		assignRawOrString(raw, "prompt", pr)
	}
	if raw.workflow == "" && looksLikeWorkflow(obj) {
		raw.workflow = text
	} else if raw.prompt == "" && looksLikePrompt(obj) {
		raw.prompt = text
	}
}

func assignRawOrString(raw *rawMeta, key string, msg json.RawMessage) {
	var s string
	if err := json.Unmarshal(msg, &s); err == nil {
		assignMeta(raw, key, s)
		return
	}
	assignMeta(raw, key, string(msg))
}
