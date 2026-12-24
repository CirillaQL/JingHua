package comfyui

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

const samplePrompt = `{
  "3": {
    "class_type": "KSampler",
    "inputs": {
      "seed": 9876543210123456789,
      "steps": 28,
      "cfg": 7.5,
      "sampler_name": "dpmpp_2m",
      "scheduler": "karras",
      "denoise": 0.85,
      "model": ["10", 0],
      "positive": ["6", 0],
      "negative": ["7", 0]
    }
  },
  "4": {
    "class_type": "CheckpointLoaderSimple",
    "inputs": {
      "ckpt_name": "sd_xl_base_1.0.safetensors"
    }
  },
  "6": {
    "class_type": "CLIPTextEncode",
    "inputs": {
      "text": "a sunlit mountain lake, detailed reflections",
      "clip": ["10", 1]
    }
  },
  "7": {
    "class_type": "CLIPTextEncode",
    "inputs": {
      "text": "blurry, watermark",
      "clip": ["10", 1]
    }
  },
  "10": {
    "class_type": "LoraLoader",
    "inputs": {
      "lora_name": "detail_tweaker.safetensors",
      "strength_model": 0.75,
      "strength_clip": 0.75,
      "model": ["4", 0],
      "clip": ["4", 1]
    }
  }
}`

const sampleWorkflow = `{
  "last_node_id": 10,
  "version": 0.4,
  "nodes": [
    {"id": 4, "type": "CheckpointLoaderSimple", "widgets_values": ["sd_xl_base_1.0.safetensors"]},
    {"id": 6, "type": "CLIPTextEncode", "title": "Positive", "widgets_values": ["a sunlit mountain lake"]},
    {"id": 7, "type": "CLIPTextEncode", "title": "Negative Prompt", "widgets_values": ["blurry, watermark"]},
    {"id": 10, "type": "LoraLoader", "widgets_values": ["detail_tweaker.safetensors", 0.75, 0.75]},
    {"id": 3, "type": "KSampler", "widgets_values": [9876543210123456789, "fixed", 28, 7.5, "dpmpp_2m", "karras", 0.85]}
  ],
  "links": []
}`

func makeBasePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 100, G: 150, B: 200, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pngChunk(kind string, data []byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(data)))
	buf.WriteString(kind)
	buf.Write(data)
	crc := crc32.NewIEEE()
	crc.Write([]byte(kind))
	crc.Write(data)
	_ = binary.Write(&buf, binary.BigEndian, crc.Sum32())
	return buf.Bytes()
}

func insertPNGChunks(t *testing.T, base []byte, chunks ...[]byte) []byte {
	t.Helper()
	// Insert right before the trailing IEND chunk (12 bytes).
	end := len(base) - 12
	var out bytes.Buffer
	out.Write(base[:end])
	for _, c := range chunks {
		out.Write(c)
	}
	out.Write(base[end:])
	return out.Bytes()
}

func makeTEXT(key, val string) []byte {
	var payload bytes.Buffer
	payload.WriteString(key)
	payload.WriteByte(0)
	payload.WriteString(val)
	return pngChunk("tEXt", payload.Bytes())
}

func makeZTXT(t *testing.T, key, val string) []byte {
	t.Helper()
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	if _, err := zw.Write([]byte(val)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	var payload bytes.Buffer
	payload.WriteString(key)
	payload.WriteByte(0)
	payload.WriteByte(0) // deflate
	payload.Write(z.Bytes())
	return pngChunk("zTXt", payload.Bytes())
}

func makeITXT(t *testing.T, key, val string, compressed bool) []byte {
	t.Helper()
	var payload bytes.Buffer
	payload.WriteString(key)
	payload.WriteByte(0)
	if compressed {
		payload.WriteByte(1)
	} else {
		payload.WriteByte(0)
	}
	payload.WriteByte(0) // compression method
	payload.WriteByte(0) // empty language tag
	payload.WriteByte(0) // empty translated keyword
	if compressed {
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		if _, err := zw.Write([]byte(val)); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		payload.Write(z.Bytes())
	} else {
		payload.WriteString(val)
	}
	return pngChunk("iTXt", payload.Bytes())
}

func TestReadPNGtEXt(t *testing.T) {
	data := insertPNGChunks(t, makeBasePNG(t), makeTEXT("prompt", samplePrompt), makeTEXT("workflow", sampleWorkflow))
	wf, err := Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !wf.Found {
		t.Fatal("expected Found=true")
	}
	if wf.Nodes != 5 {
		t.Errorf("Nodes = %d, want 5", wf.Nodes)
	}
	if !slices.Equal(wf.Positive, []string{"a sunlit mountain lake, detailed reflections"}) {
		t.Errorf("Positive = %v", wf.Positive)
	}
	if !slices.Equal(wf.Negative, []string{"blurry, watermark"}) {
		t.Errorf("Negative = %v", wf.Negative)
	}
	if !slices.Equal(wf.Models, []string{"sd_xl_base_1.0.safetensors"}) {
		t.Errorf("Models = %v", wf.Models)
	}
	if !slices.Equal(wf.LoRAs, []string{"detail_tweaker.safetensors (0.75)"}) {
		t.Errorf("LoRAs = %v", wf.LoRAs)
	}
	wantSampler := Sampler{
		Seed:      "9876543210123456789",
		Steps:     "28",
		CFG:       "7.5",
		Sampler:   "dpmpp_2m",
		Scheduler: "karras",
		Denoise:   "0.85",
	}
	if len(wf.Samplers) != 1 || wf.Samplers[0] != wantSampler {
		t.Errorf("Samplers = %+v, want [%+v]", wf.Samplers, wantSampler)
	}
	if !strings.Contains(wf.WorkflowJSON, `"last_node_id": 10`) {
		t.Errorf("WorkflowJSON missing expected content: %s", wf.WorkflowJSON)
	}
	if !strings.Contains(wf.PromptJSON, `"class_type": "KSampler"`) {
		t.Errorf("PromptJSON missing expected content: %s", wf.PromptJSON)
	}
}

func TestReadPNGiTXtAndzTXt(t *testing.T) {
	prompt := strings.Replace(samplePrompt, "a sunlit mountain lake, detailed reflections", "清晨的雪山湖泊", 1)
	data := insertPNGChunks(t, makeBasePNG(t),
		makeITXT(t, "prompt", prompt, true),
		makeZTXT(t, "workflow", sampleWorkflow),
	)
	wf, err := Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !wf.Found || !slices.Equal(wf.Positive, []string{"清晨的雪山湖泊"}) || wf.WorkflowJSON == "" {
		t.Fatalf("unexpected workflow: %+v", wf)
	}

	// Uncompressed iTXt as well.
	data2 := insertPNGChunks(t, makeBasePNG(t), makeITXT(t, "prompt", prompt, false))
	wf2, err := Read(bytes.NewReader(data2))
	if err != nil || !wf2.Found || !slices.Equal(wf2.Positive, []string{"清晨的雪山湖泊"}) {
		t.Fatalf("uncompressed iTXt failed: %+v, %v", wf2, err)
	}
}

func TestReadSamplerCustomAdvancedAndPowerLora(t *testing.T) {
	prompt := `{
	  "1": {"class_type": "UNETLoader", "inputs": {"unet_name": "flux1-dev.safetensors"}},
	  "2": {"class_type": "Power Lora Loader (rgthree)", "inputs": {
	    "lora_1": {"on": true, "lora": "style_a.safetensors", "strength": 0.6},
	    "lora_2": {"on": false, "lora": "disabled.safetensors", "strength": 0.9}
	  }},
	  "3": {"class_type": "CLIPTextEncode", "inputs": {"text": "neon cyberpunk street"}},
	  "4": {"class_type": "FluxGuidance", "inputs": {"guidance": 3.5, "conditioning": ["3", 0]}},
	  "5": {"class_type": "BasicGuider", "inputs": {"conditioning": ["4", 0]}},
	  "6": {"class_type": "RandomNoise", "inputs": {"noise_seed": 424242}},
	  "7": {"class_type": "KSamplerSelect", "inputs": {"sampler_name": "euler"}},
	  "8": {"class_type": "BasicScheduler", "inputs": {"scheduler": "simple", "steps": 20, "denoise": 1}},
	  "9": {"class_type": "SamplerCustomAdvanced", "inputs": {
	    "noise": ["6", 0],
	    "guider": ["5", 0],
	    "sampler": ["7", 0],
	    "sigmas": ["8", 0]
	  }}
	}`
	data := insertPNGChunks(t, makeBasePNG(t), makeTEXT("prompt", prompt))
	wf, err := Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !wf.Found || wf.Nodes != 9 {
		t.Fatalf("Found=%v Nodes=%d", wf.Found, wf.Nodes)
	}
	if !slices.Equal(wf.Positive, []string{"neon cyberpunk street"}) {
		t.Errorf("Positive = %v", wf.Positive)
	}
	if !slices.Equal(wf.Models, []string{"flux1-dev.safetensors"}) {
		t.Errorf("Models = %v", wf.Models)
	}
	if !slices.Equal(wf.LoRAs, []string{"style_a.safetensors (0.6)"}) {
		t.Errorf("LoRAs = %v", wf.LoRAs)
	}
	want := Sampler{Seed: "424242", Steps: "20", Sampler: "euler", Scheduler: "simple", Denoise: "1"}
	if len(wf.Samplers) != 1 || wf.Samplers[0] != want {
		t.Errorf("Samplers = %+v, want [%+v]", wf.Samplers, want)
	}
}

func TestReadChainedTextNodesAndPrimitiveString(t *testing.T) {
	// Models a real-world multi-stage workflow:
	// KSampler -> CLIPTextEncode -> PreviewAny(source) -> custom enhancer node
	// with localized link key -> PreviewAny -> layout node -> PrimitiveStringMultiline(value),
	// plus a second high-res SamplerCustomAdvanced pass and uint64 seed > MaxInt64.
	prompt := `{
	  "7": {
	    "class_type": "CustomPromptEnhancer",
	    "inputs": {
	      "prompt": ["9", 0],
	      "width": ["10", 0],
	      "height": ["10", 1],
	      "api_key": "should-not-be-extracted",
	      "clip": ["2", 0]
	    }
	  },
	  "9": {
	    "class_type": "PrimitiveStringMultiline",
	    "inputs": {
	      "value": "a quiet morning portrait by the window"
	    }
	  },
	  "10": {
	    "class_type": "ResolutionSelector",
	    "inputs": {"aspect_ratio": "9:16"}
	  },
	  "11": {
	    "class_type": "PreviewAny",
	    "inputs": {"source": ["7", 3]}
	  },
	  "12": {
	    "class_type": "CustomBoxEnhancer",
	    "inputs": {
	      "boxes": "[{\"desc\":\"ignore raw json\"}]",
	      "width": ["10", 0],
	      "upstream_desc": ["11", 0]
	    }
	  },
	  "13": {
	    "class_type": "PreviewAny",
	    "inputs": {"source": ["12", 0]}
	  },
	  "15": {
	    "class_type": "KSampler",
	    "inputs": {
	      "seed": 11003778971828250000,
	      "steps": 35,
	      "cfg": 3.5,
	      "sampler_name": "er_sde",
	      "scheduler": "simple",
	      "denoise": 1.0,
	      "positive": ["16", 0],
	      "negative": ["17", 0]
	    }
	  },
	  "16": {
	    "class_type": "CLIPTextEncode",
	    "inputs": {"text": ["13", 0], "clip": ["2", 0]}
	  },
	  "17": {
	    "class_type": "CLIPTextEncode",
	    "inputs": {"text": "worst quality, blurry", "clip": ["2", 0]}
	  },
	  "25": {
	    "class_type": "CLIPTextEncode",
	    "inputs": {"text": "Restore fine detail", "clip": ["23", 0]}
	  },
	  "28": {
	    "class_type": "BasicGuider",
	    "inputs": {"conditioning": ["25", 0]}
	  },
	  "35": {
	    "class_type": "SamplerCustomAdvanced",
	    "inputs": {"guider": ["28", 0]}
	  }
	}`
	data := insertPNGChunks(t, makeBasePNG(t), makeTEXT("prompt", prompt))
	wf, err := Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !wf.Found {
		t.Fatal("expected Found=true")
	}
	wantPos := []string{"a quiet morning portrait by the window", "Restore fine detail"}
	if !slices.Equal(wf.Positive, wantPos) {
		t.Errorf("Positive = %v, want %v", wf.Positive, wantPos)
	}
	if !slices.Equal(wf.Negative, []string{"worst quality, blurry"}) {
		t.Errorf("Negative = %v", wf.Negative)
	}
	if len(wf.Samplers) < 1 || wf.Samplers[0].Seed != "11003778971828250000" {
		t.Errorf("Samplers = %+v", wf.Samplers)
	}
}

func TestReadWorkflowOnlyFallback(t *testing.T) {
	data := insertPNGChunks(t, makeBasePNG(t), makeTEXT("workflow", sampleWorkflow))
	wf, err := Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !wf.Found || wf.PromptJSON != "" || wf.WorkflowJSON == "" {
		t.Fatalf("unexpected workflow-only result: %+v", wf)
	}
	if !slices.Equal(wf.Positive, []string{"a sunlit mountain lake"}) {
		t.Errorf("Positive = %v", wf.Positive)
	}
	if !slices.Equal(wf.Negative, []string{"blurry, watermark"}) {
		t.Errorf("Negative = %v", wf.Negative)
	}
	if !slices.Equal(wf.Models, []string{"sd_xl_base_1.0.safetensors"}) {
		t.Errorf("Models = %v", wf.Models)
	}
	if !slices.Equal(wf.LoRAs, []string{"detail_tweaker.safetensors (0.75)"}) {
		t.Errorf("LoRAs = %v", wf.LoRAs)
	}
	if len(wf.Samplers) != 1 || wf.Samplers[0].Seed != "9876543210123456789" || wf.Samplers[0].Sampler != "dpmpp_2m" {
		t.Errorf("Samplers = %+v", wf.Samplers)
	}
}

func makeTIFFWithTags(entries []struct {
	tag uint16
	typ uint16
	val []byte
}) []byte {
	// Little-endian TIFF with single IFD0.
	var tiff bytes.Buffer
	tiff.WriteString("II*\x00")
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(len(entries)))

	dataOffset := uint32(8 + 2 + len(entries)*12 + 4)
	var extra bytes.Buffer
	for _, e := range entries {
		_ = binary.Write(&tiff, binary.LittleEndian, e.tag)
		_ = binary.Write(&tiff, binary.LittleEndian, e.typ)
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(len(e.val)))
		if len(e.val) <= 4 {
			var inline [4]byte
			copy(inline[:], e.val)
			tiff.Write(inline[:])
		} else {
			_ = binary.Write(&tiff, binary.LittleEndian, dataOffset+uint32(extra.Len()))
			extra.Write(e.val)
		}
	}
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0)) // next IFD
	tiff.Write(extra.Bytes())
	return tiff.Bytes()
}

func TestReadWebPEXIF(t *testing.T) {
	tiff := makeTIFFWithTags([]struct {
		tag uint16
		typ uint16
		val []byte
	}{
		{tag: 0x010e, typ: 2, val: append([]byte("Workflow:"+sampleWorkflow), 0)},
		{tag: 0x010f, typ: 2, val: append([]byte("Prompt:"+samplePrompt), 0)},
	})
	// Build minimal RIFF WEBP with an EXIF chunk.
	var body bytes.Buffer
	body.WriteString("WEBP")
	body.WriteString("EXIF")
	_ = binary.Write(&body, binary.LittleEndian, uint32(len(tiff)))
	body.Write(tiff)
	if len(tiff)%2 == 1 {
		body.WriteByte(0)
	}
	var riff bytes.Buffer
	riff.WriteString("RIFF")
	_ = binary.Write(&riff, binary.LittleEndian, uint32(body.Len()))
	riff.Write(body.Bytes())

	wf, err := Read(bytes.NewReader(riff.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !wf.Found || wf.WorkflowJSON == "" || wf.PromptJSON == "" {
		t.Fatalf("WebP EXIF failed: %+v", wf)
	}
	if !slices.Equal(wf.Models, []string{"sd_xl_base_1.0.safetensors"}) {
		t.Errorf("Models = %v", wf.Models)
	}
}

func TestReadJPEGEXIFAndCOM(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var base bytes.Buffer
	if err := jpeg.Encode(&base, img, nil); err != nil {
		t.Fatal(err)
	}
	rawJPEG := base.Bytes()

	// Case 1: JPEG COM segment with wrapper JSON.
	comment := `{"workflow":` + sampleWorkflow + `,"prompt":` + samplePrompt + `}`
	var withCOM bytes.Buffer
	withCOM.Write(rawJPEG[:2])
	withCOM.Write([]byte{0xff, 0xfe})
	_ = binary.Write(&withCOM, binary.BigEndian, uint16(len(comment)+2))
	withCOM.WriteString(comment)
	withCOM.Write(rawJPEG[2:])

	wf, err := Read(bytes.NewReader(withCOM.Bytes()))
	if err != nil || !wf.Found || wf.WorkflowJSON == "" || wf.PromptJSON == "" {
		t.Fatalf("JPEG COM failed: %+v, %v", wf, err)
	}

	// Case 2: JPEG APP1 EXIF with UTF-16 UserComment in Exif SubIFD.
	encoded := utf16.Encode([]rune("prompt:" + samplePrompt))
	uc := make([]byte, 8+len(encoded)*2)
	copy(uc[:8], "UNICODE\x00")
	for i, u := range encoded {
		binary.LittleEndian.PutUint16(uc[8+i*2:], u)
	}
	// IFD0 points to Exif SubIFD (0x8769) at offset 26; SubIFD has UserComment (0x9286).
	var tiff bytes.Buffer
	tiff.WriteString("II*\x00")
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8)) // IFD0 at 8
	// IFD0: 1 entry (12 bytes) + 2 + 4 = 18 -> ends at 26
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x8769))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(4))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(26))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))
	// SubIFD at 26: 1 entry -> ends at 44
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x9286))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(7))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(len(uc)))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(44))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))
	tiff.Write(uc)

	app1Payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var withEXIF bytes.Buffer
	withEXIF.Write(rawJPEG[:2])
	withEXIF.Write([]byte{0xff, 0xe1})
	_ = binary.Write(&withEXIF, binary.BigEndian, uint16(len(app1Payload)+2))
	withEXIF.Write(app1Payload)
	withEXIF.Write(rawJPEG[2:])

	wf2, err := Read(bytes.NewReader(withEXIF.Bytes()))
	if err != nil || !wf2.Found || !slices.Equal(wf2.Positive, []string{"a sunlit mountain lake, detailed reflections"}) {
		t.Fatalf("JPEG EXIF UserComment failed: %+v, %v", wf2, err)
	}
}

func TestNonComfyUIAndMalformedImages(t *testing.T) {
	// Ordinary PNG without text chunks.
	wf, err := Read(bytes.NewReader(makeBasePNG(t)))
	if err != nil || wf.Found {
		t.Fatalf("plain PNG: %+v, %v", wf, err)
	}

	// PNG with A1111 parameters or invalid JSON in prompt/workflow.
	a1111 := insertPNGChunks(t, makeBasePNG(t),
		makeTEXT("parameters", "a cat\nSteps: 20, Sampler: Euler"),
		makeTEXT("prompt", "not json at all"),
		makeTEXT("workflow", `{"hello":"world"}`),
	)
	wf, err = Read(bytes.NewReader(a1111))
	if err != nil || wf.Found {
		t.Fatalf("non-ComfyUI PNG should not match: %+v, %v", wf, err)
	}

	// Corrupt zlib in zTXt should fail gracefully without error or panic.
	badZ := insertPNGChunks(t, makeBasePNG(t), pngChunk("zTXt", []byte("prompt\x00\x00not-zlib")))
	wf, err = Read(bytes.NewReader(badZ))
	if err != nil || wf.Found {
		t.Fatalf("bad zTXt: %+v, %v", wf, err)
	}

	// Non-image bytes.
	wf, err = Read(bytes.NewReader([]byte("plain text file")))
	if err != nil || wf.Found {
		t.Fatalf("plain text: %+v, %v", wf, err)
	}
}

func TestReadFileAndRawJSON(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "comfy.png")
	data := insertPNGChunks(t, makeBasePNG(t), makeTEXT("prompt", samplePrompt), makeTEXT("workflow", sampleWorkflow))
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}

	wf, err := ReadFile(file)
	if err != nil || !wf.Found {
		t.Fatalf("ReadFile: %+v, %v", wf, err)
	}
	rawW, err := RawJSON(file, "workflow")
	if err != nil || !strings.Contains(rawW, `"last_node_id"`) {
		t.Fatalf("RawJSON workflow: %q, %v", rawW, err)
	}
	rawP, err := RawJSON(file, "prompt")
	if err != nil || !strings.Contains(rawP, `"KSampler"`) {
		t.Fatalf("RawJSON prompt: %q, %v", rawP, err)
	}
	rawNone, err := RawJSON(file, "other")
	if err != nil || rawNone != "" {
		t.Fatalf("RawJSON other: %q, %v", rawNone, err)
	}
}
