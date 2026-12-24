package comfyui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

type promptNode struct {
	ClassType string         `json:"class_type"`
	Inputs    map[string]any `json:"inputs"`
	Meta      struct {
		Title string `json:"title"`
	} `json:"_meta"`
}

type uiWorkflow struct {
	Nodes []uiNode `json:"nodes"`
	Links []any    `json:"links"`
}

type uiNode struct {
	ID            any    `json:"id"`
	Type          string `json:"type"`
	Title         string `json:"title"`
	WidgetsValues any    `json:"widgets_values"`
}

func decodeJSON(s string, dst any) error {
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	return dec.Decode(dst)
}

func parseRaw(raw rawMeta) Workflow {
	wf := emptyWorkflow()

	var wfObj map[string]json.RawMessage
	var parsedUI *uiWorkflow
	if raw.workflow != "" && json.Unmarshal([]byte(raw.workflow), &wfObj) == nil && looksLikeWorkflow(wfObj) {
		var u uiWorkflow
		if decodeJSON(raw.workflow, &u) == nil {
			parsedUI = &u
			wf.WorkflowJSON = prettyJSON(raw.workflow)
		}
	}

	var prObj map[string]json.RawMessage
	var parsedPrompt map[string]promptNode
	if raw.prompt != "" && json.Unmarshal([]byte(raw.prompt), &prObj) == nil && looksLikePrompt(prObj) {
		var p map[string]promptNode
		if decodeJSON(raw.prompt, &p) == nil {
			parsedPrompt = p
			wf.PromptJSON = prettyJSON(raw.prompt)
		}
	}

	if parsedUI == nil && parsedPrompt == nil {
		return wf
	}
	wf.Found = true

	if parsedUI != nil {
		wf.Nodes = len(parsedUI.Nodes)
	} else {
		wf.Nodes = len(parsedPrompt)
	}

	if parsedPrompt != nil {
		extractFromPrompt(&wf, parsedPrompt)
	} else if parsedUI != nil {
		extractFromUI(&wf, parsedUI)
	}
	return wf
}

func looksLikeWorkflow(obj map[string]json.RawMessage) bool {
	nodesRaw, ok := obj["nodes"]
	if !ok {
		return false
	}
	var nodes []json.RawMessage
	if err := json.Unmarshal(nodesRaw, &nodes); err != nil {
		return false
	}
	// ComfyUI UI workflows carry links, last_node_id, or version alongside nodes.
	_, hasLinks := obj["links"]
	_, hasLastNode := obj["last_node_id"]
	_, hasVersion := obj["version"]
	return hasLinks || hasLastNode || hasVersion
}

func looksLikePrompt(obj map[string]json.RawMessage) bool {
	if len(obj) == 0 {
		return false
	}
	matched := 0
	for _, v := range obj {
		var n struct {
			ClassType string          `json:"class_type"`
			Inputs    json.RawMessage `json:"inputs"`
		}
		if err := json.Unmarshal(v, &n); err == nil && n.ClassType != "" && len(n.Inputs) > 0 && n.Inputs[0] == '{' {
			matched++
		}
	}
	return matched > 0
}

func prettyJSON(s string) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(s), "", "  "); err != nil {
		return s
	}
	return buf.String()
}

// ---- Extraction from ComfyUI API prompt graph ----

func extractFromPrompt(wf *Workflow, nodes map[string]promptNode) {
	ids := slices.SortedFunc(maps.Keys(nodes), compareNodeID)

	posLinks := map[string]bool{}
	negLinks := map[string]bool{}

	for _, id := range ids {
		n := nodes[id]
		ct := strings.ToLower(n.ClassType)

		// Models (checkpoints / UNET / diffusion models).
		for _, key := range []string{"ckpt_name", "unet_name", "model_name"} {
			if name := stringInput(n.Inputs, key); name != "" && isModelNode(ct, key) {
				appendUnique(&wf.Models, name)
			}
		}

		// LoRAs (standard loaders & rgthree Power Lora Loader).
		if name := stringInput(n.Inputs, "lora_name"); name != "" {
			strength := formatNumber(n.Inputs["strength_model"])
			appendUnique(&wf.LoRAs, formatLoRA(name, strength))
		}
		if strings.Contains(ct, "lora") {
			for _, k := range slices.Sorted(maps.Keys(n.Inputs)) {
				m, ok := n.Inputs[k].(map[string]any)
				if !ok {
					continue
				}
				on, _ := m["on"].(bool)
				lora, _ := m["lora"].(string)
				if on && lora != "" && strings.ToLower(lora) != "none" {
					appendUnique(&wf.LoRAs, formatLoRA(lora, formatNumber(m["strength"])))
				}
			}
		}

		// Samplers & linked conditioning prompts.
		if isSamplerNode(ct, n.Inputs) {
			s := extractSampler(n.Inputs, nodes)
			if s != (Sampler{}) {
				wf.Samplers = append(wf.Samplers, s)
			}
			collectPromptsFromInput(nodes, n.Inputs["positive"], &wf.Positive, posLinks, 0)
			collectPromptsFromInput(nodes, n.Inputs["negative"], &wf.Negative, negLinks, 0)
			if guiderID, ok := linkTarget(n.Inputs["guider"]); ok {
				if g, exists := nodes[guiderID]; exists {
					collectPromptsFromInput(nodes, g.Inputs["positive"], &wf.Positive, posLinks, 0)
					collectPromptsFromInput(nodes, g.Inputs["negative"], &wf.Negative, negLinks, 0)
					collectPromptsFromInput(nodes, g.Inputs["conditioning"], &wf.Positive, posLinks, 0)
				}
			}
		}
	}

	// Fallback: if no prompts were reached from samplers, inspect CLIPTextEncode
	// and similar text-encoding nodes directly.
	if len(wf.Positive) == 0 && len(wf.Negative) == 0 {
		for _, id := range ids {
			n := nodes[id]
			ct := strings.ToLower(n.ClassType)
			if !strings.Contains(ct, "cliptextencode") && !strings.Contains(ct, "prompt") {
				continue
			}
			texts := directPromptTexts(nodes, n)
			if len(texts) == 0 {
				continue
			}
			if isNegativeTitle(n.Meta.Title) {
				for _, t := range texts {
					appendUnique(&wf.Negative, t)
				}
			} else {
				for _, t := range texts {
					appendUnique(&wf.Positive, t)
				}
			}
		}
	}
}

func isModelNode(classLower, key string) bool {
	if key == "ckpt_name" || key == "unet_name" {
		return true
	}
	// Avoid picking up upscale/controlnet/detailer model_name as base model unless
	// the node is a checkpoint/unet/diffusion loader.
	return strings.Contains(classLower, "checkpoint") ||
		strings.Contains(classLower, "unet") ||
		strings.Contains(classLower, "diffusion")
}

func isSamplerNode(classLower string, inputs map[string]any) bool {
	if classLower == "ksamplerselect" {
		return false
	}
	if strings.Contains(classLower, "ksampler") || classLower == "samplercustom" || classLower == "samplercustomadvanced" {
		return true
	}
	_, hasSteps := inputs["steps"]
	_, hasSampler := inputs["sampler_name"]
	_, hasSeed := inputs["seed"]
	return hasSteps && (hasSampler || hasSeed)
}

func extractSampler(inputs map[string]any, nodes map[string]promptNode) Sampler {
	var s Sampler
	s.Seed = resolveScalar(inputs, nodes, "seed", "noise_seed")
	s.Steps = resolveScalar(inputs, nodes, "steps")
	s.CFG = resolveScalar(inputs, nodes, "cfg")
	s.Sampler = resolveScalar(inputs, nodes, "sampler_name")
	s.Scheduler = resolveScalar(inputs, nodes, "scheduler")
	s.Denoise = resolveScalar(inputs, nodes, "denoise")

	// Follow SamplerCustomAdvanced sub-nodes (noise, guider, sampler, sigmas).
	if s.Seed == "" {
		if id, ok := linkTarget(inputs["noise"]); ok {
			if n, exists := nodes[id]; exists {
				s.Seed = resolveScalar(n.Inputs, nodes, "noise_seed", "seed")
			}
		}
	}
	if s.Sampler == "" {
		if id, ok := linkTarget(inputs["sampler"]); ok {
			if n, exists := nodes[id]; exists {
				s.Sampler = resolveScalar(n.Inputs, nodes, "sampler_name")
			}
		}
	}
	if s.CFG == "" {
		if id, ok := linkTarget(inputs["guider"]); ok {
			if n, exists := nodes[id]; exists {
				s.CFG = resolveScalar(n.Inputs, nodes, "cfg")
			}
		}
	}
	if s.Steps == "" || s.Scheduler == "" || s.Denoise == "" {
		if id, ok := linkTarget(inputs["sigmas"]); ok {
			if n, exists := nodes[id]; exists {
				if s.Steps == "" {
					s.Steps = resolveScalar(n.Inputs, nodes, "steps")
				}
				if s.Scheduler == "" {
					s.Scheduler = resolveScalar(n.Inputs, nodes, "scheduler")
				}
				if s.Denoise == "" {
					s.Denoise = resolveScalar(n.Inputs, nodes, "denoise")
				}
			}
		}
	}
	return s
}

func resolveScalar(inputs map[string]any, nodes map[string]promptNode, keys ...string) string {
	for _, k := range keys {
		v, ok := inputs[k]
		if !ok || v == nil {
			continue
		}
		if id, isLink := linkTarget(v); isLink {
			if target, exists := nodes[id]; exists {
				if resolved := resolveLinkedValue(target, nodes, 0); resolved != "" {
					return resolved
				}
			}
			continue
		}
		if s := formatScalar(v); s != "" {
			return s
		}
	}
	return ""
}

func resolveLinkedValue(n promptNode, nodes map[string]promptNode, depth int) string {
	if depth > 4 {
		return ""
	}
	for _, k := range []string{"value", "seed", "noise_seed", "int", "float", "text", "string"} {
		v, ok := n.Inputs[k]
		if !ok || v == nil {
			continue
		}
		if id, isLink := linkTarget(v); isLink {
			if next, exists := nodes[id]; exists {
				if s := resolveLinkedValue(next, nodes, depth+1); s != "" {
					return s
				}
			}
			continue
		}
		if s := formatScalar(v); s != "" {
			return s
		}
	}
	return ""
}

func collectPromptsFromInput(nodes map[string]promptNode, val any, out *[]string, seen map[string]bool, depth int) {
	if depth > 16 || val == nil {
		return
	}
	id, ok := linkTarget(val)
	if !ok || seen[id] {
		return
	}
	seen[id] = true
	n, exists := nodes[id]
	if !exists {
		return
	}
	for _, t := range directPromptTexts(nodes, n) {
		appendUnique(out, t)
	}
	// Walk upstream conditioning wrappers (FluxGuidance, ConditioningCombine, ControlNetApply, etc.).
	for _, k := range []string{"conditioning", "conditioning_1", "conditioning_2", "conditioning_to", "conditioning_from", "positive", "cond"} {
		if sub, ok := n.Inputs[k]; ok {
			collectPromptsFromInput(nodes, sub, out, seen, depth+1)
		}
	}
}

var (
	// promptTextKeys are input keys that directly carry prompt text on
	// conditioning nodes such as CLIPTextEncode.
	promptTextKeys = []string{
		"text", "text_g", "text_l", "clip_l", "t5xxl",
		"prompt", "string", "string_a", "string_b", "text_a", "text_b",
	}
	// textNodeKeys are input keys checked on upstream string/text producer
	// nodes (e.g. PrimitiveStringMultiline, PreviewAny, StringConcatenate).
	textNodeKeys = []string{
		"text", "text_g", "text_l", "clip_l", "t5xxl",
		"prompt", "string", "string_a", "string_b", "text_a", "text_b",
		"value", "source",
	}
	// nonTextLinkKeys are link inputs that carry non-prompt resources (models,
	// images, dimensions, seeds, etc.) and should not be followed when tracing
	// an upstream text chain through custom nodes.
	nonTextLinkKeys = map[string]bool{
		"clip": true, "model": true, "vae": true,
		"image": true, "images": true, "pixels": true,
		"latent": true, "latent_image": true, "samples": true,
		"mask": true, "control_net": true,
		"width": true, "height": true,
		"seed": true, "noise_seed": true, "noise": true,
		"sigmas": true, "guider": true, "sampler": true,
		"conditioning": true,
	}
)

func directPromptTexts(nodes map[string]promptNode, n promptNode) []string {
	var out []string
	seen := map[string]bool{}
	for _, key := range promptTextKeys {
		v, ok := n.Inputs[key]
		if !ok || v == nil {
			continue
		}
		if s, ok := v.(string); ok {
			if s = strings.TrimSpace(s); s != "" {
				appendUnique(&out, s)
			}
			continue
		}
		if id, ok := linkTarget(v); ok {
			traceTextNode(nodes, id, &out, seen, 0)
		}
	}
	return out
}

// traceTextNode walks upstream from a text link (through PreviewAny, Reroute,
// PrimitiveStringMultiline, or custom prompt-processing nodes) to find the
// prompt string(s).
func traceTextNode(nodes map[string]promptNode, id string, out *[]string, seen map[string]bool, depth int) {
	if depth > 20 || seen[id] {
		return
	}
	seen[id] = true
	n, exists := nodes[id]
	if !exists {
		return
	}

	foundKnown := false
	for _, key := range textNodeKeys {
		v, ok := n.Inputs[key]
		if !ok || v == nil {
			continue
		}
		if s, ok := v.(string); ok {
			if s = strings.TrimSpace(s); s != "" {
				appendUnique(out, s)
				foundKnown = true
			}
			continue
		}
		if targetID, ok := linkTarget(v); ok {
			foundKnown = true
			traceTextNode(nodes, targetID, out, seen, depth+1)
		}
	}
	if foundKnown {
		return
	}

	// Passthrough / custom nodes (e.g. localized or non-standard link input
	// names): follow remaining non-structural link inputs in deterministic order.
	for _, key := range slices.Sorted(maps.Keys(n.Inputs)) {
		if nonTextLinkKeys[strings.ToLower(key)] {
			continue
		}
		if targetID, ok := linkTarget(n.Inputs[key]); ok {
			traceTextNode(nodes, targetID, out, seen, depth+1)
		}
	}
}

func linkTarget(v any) (string, bool) {
	arr, ok := v.([]any)
	if !ok || len(arr) != 2 {
		return "", false
	}
	id, ok := arr[0].(string)
	if !ok || id == "" {
		return "", false
	}
	switch arr[1].(type) {
	case json.Number, float64, int:
		return id, true
	default:
		return "", false
	}
}

// ---- Fallback extraction from ComfyUI UI workflow ----

func extractFromUI(wf *Workflow, u *uiWorkflow) {
	for _, n := range u.Nodes {
		vals, ok := n.WidgetsValues.([]any)
		if !ok || len(vals) == 0 {
			continue
		}
		t := strings.ToLower(n.Type)
		switch {
		case strings.Contains(t, "checkpointloader") || strings.Contains(t, "unetloader"):
			if s, ok := vals[0].(string); ok && strings.TrimSpace(s) != "" {
				appendUnique(&wf.Models, strings.TrimSpace(s))
			}
		case strings.Contains(t, "loraloader"):
			if s, ok := vals[0].(string); ok && strings.TrimSpace(s) != "" {
				strength := ""
				if len(vals) > 1 {
					strength = formatNumber(vals[1])
				}
				appendUnique(&wf.LoRAs, formatLoRA(strings.TrimSpace(s), strength))
			}
		case strings.Contains(t, "cliptextencode"):
			if s, ok := vals[0].(string); ok && strings.TrimSpace(s) != "" {
				if isNegativeTitle(n.Title) {
					appendUnique(&wf.Negative, strings.TrimSpace(s))
				} else {
					appendUnique(&wf.Positive, strings.TrimSpace(s))
				}
			}
		case t == "ksampler" && len(vals) >= 7:
			// [seed, control_after_generate, steps, cfg, sampler_name, scheduler, denoise]
			s := Sampler{
				Seed:      formatScalar(vals[0]),
				Steps:     formatScalar(vals[2]),
				CFG:       formatScalar(vals[3]),
				Sampler:   formatScalar(vals[4]),
				Scheduler: formatScalar(vals[5]),
				Denoise:   formatScalar(vals[6]),
			}
			if s != (Sampler{}) {
				wf.Samplers = append(wf.Samplers, s)
			}
		}
	}
}

// ---- Helpers ----

func stringInput(inputs map[string]any, key string) string {
	s, ok := inputs[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func isNegativeTitle(title string) bool {
	lower := strings.ToLower(title)
	// Match English "neg" and common CJK labels for negative prompt nodes.
	return strings.Contains(lower, "neg") ||
		strings.Contains(title, "\u53cd\u5411") ||
		strings.Contains(title, "\u8d1f\u9762")
}

func formatScalar(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return formatNumberString(x.String())
	case float64:
		return formatFloat(x)
	case bool:
		return strconv.FormatBool(x)
	default:
		return ""
	}
}

func formatNumber(v any) string {
	switch x := v.(type) {
	case json.Number:
		return formatNumberString(x.String())
	case float64:
		return formatFloat(x)
	default:
		return ""
	}
}

func formatNumberString(s string) string {
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return strconv.FormatInt(i, 10)
	}
	if u, err := strconv.ParseUint(s, 10, 64); err == nil {
		return strconv.FormatUint(u, 10)
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return formatFloat(f)
	}
	return s
}

func formatFloat(f float64) string {
	if f == float64(int64(f)) {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func formatLoRA(name, strength string) string {
	if strength == "" || strength == "1" {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, strength)
}

func appendUnique(list *[]string, item string) {
	if item == "" || slices.Contains(*list, item) {
		return
	}
	*list = append(*list, item)
}

func compareNodeID(a, b string) int {
	ai, aerr := strconv.Atoi(a)
	bi, berr := strconv.Atoi(b)
	if aerr == nil && berr == nil {
		return ai - bi
	}
	return strings.Compare(a, b)
}
