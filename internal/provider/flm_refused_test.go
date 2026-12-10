package provider

import (
	"testing"
)

// FastFlowLM down is the fnOS app not started: the fetch says so, not
// "type its model ids in by hand". Go dials every address localhost
// resolves to, and fnOS resolves localhost to ::1 first, so the refusal
// the user sees names [::1].
func TestFLMDownSaysToStartIt(t *testing.T) {
	errs := []string{`Get "http://localhost:52625/v1/models": dial tcp [::1]:52625: connect: connection refused`}
	if !flmRefused(errs) {
		t.Error("a refused list is not taken for one")
	}
	if flmRefused([]string{`Get "http://localhost:52625/v1/models": context deadline exceeded`}) {
		t.Error("a timeout is not a refusal")
	}
	// one of two refused: not the serve's absence alone, said as before
	if flmRefused([]string{`dial tcp [::1]:52625: connect: connection refused`, "context deadline exceeded"}) {
		t.Error("partially refused is taken for all refused")
	}
	if flmRefused(nil) {
		t.Error("no errors, and refused")
	}
}
