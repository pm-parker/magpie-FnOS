package provider

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// FLMPreset is the FastFlowLM preset's id.
const FLMPreset = "flm"

// FastFlowLM (github.com/RockWithYou/FastFlowLM, ROCm's own for AMD's
// NPU) serves OpenAI's API at http://127.0.0.1:52625/v1 (its flm serve,
// port 52625 by default, FLM_PORT to move). Its models run on the NPU —
// the /v1/models row says device: "npu" — on a Ryzen AI PC. Its decision
// models, the d3 family (d3:edge, d3:lite, d3:nano, d3:mini, d3:flash,
// d3:turbo, d3:ultra), are served at POST /v1/systemone only when the
// server was started with --decision: until then the endpoint answers 404
// "no decision model is loaded", naming the family. The /v1/models rows
// mark nothing (capabilities are completion, thinking, vision, tools,
// audio), so the family is known by the id's shape — d3:<name> — and a
// server without the model loaded lists none: the 404's own words.
func (p Provider) flmDecides() bool {
	return p.Preset == FLMPreset && p.Decide != "" && !p.DecideOnly()
}

// flmDecision reports whether an id is one of FastFlowLM's d3 family.
func flmDecision(id string) bool {
	s, ok := strings.CutPrefix(id, "d3:")
	return ok && s != "" && !strings.ContainsAny(s, " /")
}

// flmDecisions is where FastFlowLM lists its models: the one list, chat
// and decision alike, with no marker to go by.
func flmDecisions(base string) string {
	return strings.TrimRight(base, "/") + "/models"
}

// listedFLMDecide are the decision models in FastFlowLM's /v1/models: the
// d3 family by its id, with the window and input modalities the row
// gives. The device ("npu" on a Ryzen AI PC) is the server's own word in
// each row, and nothing magpie keeps.
func listedFLMDecide(b []byte) ([]catalog.Model, error) {
	var out struct {
		Data *[]struct {
			ID            string   `json:"id"`
			ContextLength int      `json:"context_length"`
			Device        string   `json:"device"`
			Capabilities  []string `json:"capabilities"`
			Architecture  struct {
				InputModalities []string `json:"input_modalities"`
			} `json:"architecture"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &out); err != nil || out.Data == nil {
		return nil, fmt.Errorf("not FastFlowLM's model list")
	}
	ms := []catalog.Model{}
	for _, row := range *out.Data {
		if row.ID == "" || !flmDecision(row.ID) {
			continue
		}
		images := slices.Contains(row.Architecture.InputModalities, "image")
		ms = append(ms, catalog.Model{ID: row.ID, Name: row.ID, Context: row.ContextLength, ImageInput: &images, Images: images})
	}
	return ms, nil
}
