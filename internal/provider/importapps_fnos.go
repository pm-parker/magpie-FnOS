package provider

import (
	"errors"
	"net/http"
	"os"
	"time"
)

// FastFlowLM on a fnOS NAS (fnos_reader): the AI stack's FastFlowLM
// runs `flm serve` at 127.0.0.1:52625 (FLM_PORT to move), on the Ryzen
// AI PC's NPU. It is not a file to read, as the other apps here are: it
// is a server on this computer, so the reader is alive only when
// /opt/fastflowlm is (the stack installed — the app center lays it
// there, not in @appcenter) and its /v1/models answers (the serve is
// up) — and what it holds is FastFlowLM itself, a local provider with no
// key. Found beside the file readers, it shows on the Providers page's
// discovery banner and imports like one of them.

// flmAppDir is where a FastFlowLM install lives: /opt/fastflowlm on a
// fnOS NAS (the app center lays the stack there, with flm-real under
// it — nothing in @appcenter). fnosVolumes is not consulted: provider
// may not import agent (agent imports gateway imports provider).
func flmAppDir() string {
	if st, err := os.Stat("/opt/fastflowlm"); err == nil && st.IsDir() {
		return "/opt/fastflowlm"
	}
	return ""
}

// flmAlive reports whether a FastFlowLM serve answers at the address the
// preset names, and the port its app's FLM_PORT moves. A short ask: the
// reader is probed on every Providers page draw, behind the page's own
// 60s throttle.
func flmAlive() bool {
	addr := "http://127.0.0.1:52625/v1/models"
	if p := os.Getenv("FLM_PORT"); p != "" {
		addr = "http://127.0.0.1:" + p + "/v1/models"
	}
	c := &http.Client{Timeout: 1200 * time.Millisecond}
	res, err := c.Get(addr)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// readFLM is the app's one import: FastFlowLM itself. The path is the
// app's folder, as the others' is their config file.
func readFLM(path string) ([]AppImport, error) {
	if !flmAlive() {
		return nil, errors.New("FastFlowLM's serve is not up: start it in the app center's FastFlowLM (flm serve)")
	}
	pr, err := FromPreset(FLMPreset)
	if err != nil {
		return nil, err
	}
	pr.Name = "FastFlowLM (NPU)"
	return []AppImport{{Ref: "flm", From: "FastFlowLM · NPU", Provider: pr}}, nil
}

// flmPath is the reader's path: the stack's install folder (/opt on a
// fnOS NAS — the binary is flm-real under it, and nothing lays the app
// in @appcenter), "" when it isn't installed — importSources takes that
// as not found, as it takes a file reader's missing path.
func flmPath() string {
	if st, err := os.Stat("/opt/fastflowlm"); err == nil && st.IsDir() {
		return "/opt/fastflowlm/flm"
	}
	return ""
}
