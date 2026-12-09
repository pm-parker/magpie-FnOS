package provider

import (
	"encoding/json"
	"testing"
)

// The rows are FastFlowLM's own, as its /v1/models answered on a Ryzen AI
// PC's NPU (Ryzen 7 8845HS, FLM 1.0.14 on fnOS): chat models beside the
// d3 family, capabilities of words, no decision marker anywhere.
func TestListedFLMDecide(t *testing.T) {
	b := []byte(`{"object":"list","data":[
		{"architecture":{"input_modalities":["text"],"output_modalities":["text"]},"backend":"flm","capabilities":["completion","thinking"],"context_length":16384,"device":"npu","id":"deepseek-r1:8b","object":"model","owned_by":"FastFlowLM"},
		{"architecture":{"input_modalities":["text","image"],"output_modalities":["text"]},"backend":"flm","capabilities":["completion","vision"],"context_length":65536,"device":"npu","id":"gemma3:4b","object":"model","owned_by":"FastFlowLM"},
		{"architecture":{"input_modalities":["text"],"output_modalities":["text"]},"backend":"flm","capabilities":["completion"],"context_length":4096,"device":"npu","id":"d3:edge","object":"model","owned_by":"FastFlowLM"},
		{"architecture":{"input_modalities":["text"],"output_modalities":["text"]},"backend":"flm","capabilities":["completion"],"context_length":8192,"device":"npu","id":"d3:turbo","object":"model","owned_by":"FastFlowLM"},
		{"architecture":{"input_modalities":["text"],"output_modalities":["text"]},"backend":"flm","capabilities":["completion"],"context_length":2048,"device":"npu","id":"d3x:odd","object":"model","owned_by":"FastFlowLM"}
	]}`)
	ms, err := listedFLMDecide(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 {
		t.Fatalf("%d decision models, want 2 (the d3: family alone; d3x: is not one)", len(ms))
	}
	if ms[0].ID != "d3:edge" || ms[1].ID != "d3:turbo" {
		t.Errorf("ids %v", []string{ms[0].ID, ms[1].ID})
	}
	if ms[0].Context != 4096 {
		t.Errorf("d3:edge's window %d", ms[0].Context)
	}
	if ms[0].Images {
		t.Error("d3:edge takes no images")
	}
	// a row the list isn't: not FLM's
	if _, err := listedFLMDecide([]byte(`{"models":[]}`)); err == nil {
		t.Error("another server's list taken for FLM's")
	}
}

// flmDecision is the id's shape: d3 and a name.
func TestFLMDecision(t *testing.T) {
	for id, want := range map[string]bool{
		"d3:edge": true, "d3:ultra": true, "d3:": false, "d3": false,
		"d3:a/b": false, "d3x:odd": false, "gemma3:4b": false, "": false,
	} {
		if got := flmDecision(id); got != want {
			t.Errorf("%q: %v, want %v", id, got, want)
		}
	}
}

// the preset is a local one with a decision API and no key, on the port
// FLM's serve binds
func TestFLMPreset(t *testing.T) {
	pr, err := FromPreset(FLMPreset)
	if err != nil {
		t.Fatal(err)
	}
	d := Preset(FLMPreset)
	if d == nil || d.Kind != KindLocal || !d.NoKey || d.Decide == "" {
		t.Fatalf("preset %+v", d)
	}
	if pr.Chat != "http://localhost:52625/v1" {
		t.Errorf("chat %q", pr.Chat)
	}
	if !pr.flmDecides() {
		t.Error("the preset does not decide")
	}
	// a provider of another preset does not
	pr.Preset = "ollama"
	if pr.flmDecides() {
		t.Error("an ollama provider decides as FLM")
	}
}

// flmAlive asks briefly and takes a refusal for an answer: the serve is
// there even when it has no model loaded. It is a network ask, so the
// test only checks the shape on a dead port.
func TestFLMAliveIsFalseOnADeadPort(t *testing.T) {
	t.Setenv("FLM_PORT", "1")
	if flmAlive() {
		t.Error("port 1 answered")
	}
}

// the reader hands FastFlowLM itself, with its NPU name; with the serve
// down it says so, and with the app missing the path is empty
func TestFLMReader(t *testing.T) {
	if p := flmPath(); p != "" {
		t.Log("on this machine the app is at", p, "(a fnOS NAS has it)")
	}
	if _, err := readFLM("/tmp"); err == nil && !flmAlive() {
		t.Error("no error with the serve down")
	}
	if !flmAlive() {
		return // the rest needs a serve; its shape is tested above
	}
	its, err := readFLM(flmPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(its) != 1 || its[0].Ref != "flm" || its[0].Provider.Preset != FLMPreset {
		t.Errorf("imports %+v", its)
	}
	b, _ := json.Marshal(its[0].Provider)
	if len(b) == 0 {
		t.Error("the provider does not marshal")
	}
}

// no preset names 127.0.0.1: presetHosts (balance_probe.go) takes the
// presets' hosts as never probed, and a relay a user added at 127.0.0.1
// would have its balance query never asked — every local server's preset
// says localhost, and FastFlowLM must too (found by the balance tests
// failing once it didn't).
func TestPresetsNeverName127(t *testing.T) {
	for _, d := range presets {
		for _, b := range []string{d.Chat, d.Responses, d.Anthropic, d.Decide} {
			if h := hostnameOf(b); h == "127.0.0.1" {
				t.Errorf("%s names 127.0.0.1 in %q — a user's relay there is never probed", d.ID, b)
			}
		}
	}
}
