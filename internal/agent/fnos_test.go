package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fnosBox makes a NAS's tree in a temp folder: /var/apps/<app> for each
// installed app, and /vol1 with @appcenter, @appdata and @apphome, the
// agent's config folder in the one it keeps it in. It swaps fnosAppsDir
// and fnosVolumes for it, and fnosOn for true; the tests put each back.
func fnosBox(t *testing.T, apps ...string) {
	t.Helper()
	root := t.TempDir()
	vol := filepath.Join(root, "vol1")
	for _, d := range []string{"@appcenter", "@appdata", "@apphome"} {
		os.MkdirAll(filepath.Join(vol, d), 0o755)
	}
	for _, d := range []string{"@appdata/trim.hermes/hermes", "@apphome/picoclaw/.picoclaw"} {
		os.MkdirAll(filepath.Join(vol, d), 0o700)
	}
	os.MkdirAll(filepath.Join(root, "apps"), 0o755)
	for _, a := range apps {
		os.MkdirAll(filepath.Join(root, "apps", a), 0o755)
	}
	oldApps, oldVols, oldOn := fnosAppsDir, fnosVolumes, fnosOn
	fnosAppsDir, fnosVolumes, fnosOn = filepath.Join(root, "apps"), func() []string { return []string{vol} }, func() bool { return true }
	t.Cleanup(func() { fnosAppsDir, fnosVolumes, fnosOn = oldApps, oldVols, oldOn })
}

// fnosAgentIn is the fnOS agent of id in all, or nil.
func fnosAgentIn(all []*Agent, id string) *Agent {
	for _, a := range all {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// The Agents page of a fnOS app lists the agents installed beside it on
// the NAS, each as its own agent, named for the app it is: Hermes as
// trim.hermes is hermes@fnos:trim.hermes, found by the app's folder in
// /var/apps and its config folder in the volume's @appdata.
func TestFnosFindsTheNasAgents(t *testing.T) {
	fnosBox(t, "trim.hermes", "picoclaw", "lucky")
	all := fnosAgentsList()
	h := fnosAgentIn(all, "hermes@fnos:trim.hermes")
	if h == nil {
		t.Fatalf("Hermes of trim.hermes not listed; have %d", len(all))
	}
	if !h.Detected() {
		t.Error("listed, and not detected")
	}
	want := filepath.Join(fnosVolumes()[0], "@appdata", "trim.hermes", "hermes", "config.yaml")
	if h.Path != want {
		t.Errorf("Path: %q, not %q", h.Path, want)
	}
	if !strings.Contains(h.Name, "trim.hermes") || !strings.Contains(h.Name, "飞牛") {
		t.Errorf("Name doesn't say the app and the NAS: %q", h.Name)
	}
	if got := h.Gateway(); got == "" || !strings.HasPrefix(got, "http://") {
		t.Errorf("Gateway: %q", got)
	}
	if ok, known := h.reachFrom(h.Gateway()); !ok || !known {
		t.Errorf("reachFrom on the NAS's loopback: ok %v, known %v", ok, known)
	}
	if p := fnosAgentIn(all, "picoclaw@fnos:picoclaw"); p != nil {
		t.Log("PicoClaw is found (its wiring comes with its own config format)")
	}
	// an app not installed isn't listed: the one with no /var/apps folder
	// is gone
	os.RemoveAll(filepath.Join(fnosAppsDir, "trim.hermes"))
	if all = fnosAgentsList(); fnosAgentIn(all, "hermes@fnos:trim.hermes") != nil {
		t.Error("Hermes listed with the app not installed")
	}
}

// Not on a fnOS NAS: nothing is looked for, whatever /var/apps holds.
func TestFnosListsNothingElsewhere(t *testing.T) {
	fnosBox(t, "trim.hermes")
	fnosOn = func() bool { return false }
	if all := fnosAgentsList(); len(all) != 0 {
		t.Errorf("%d fnOS agents with fnOS off", len(all))
	}
}

// Builtins, the list every All() starts from, has them on a NAS.
func TestFnosAgentsAreBuiltins(t *testing.T) {
	fnosBox(t, "trim.hermes")
	home, cfg := t.TempDir(), t.TempDir()
	if b := builtins(home, cfg); fnosAgentIn(b, "hermes@fnos:trim.hermes") == nil {
		t.Error("builtins leaves the fnOS agents out")
	}
}

// The Launch line is Hermes's own config commands — what its `hermes
// model` picker writes for a custom endpoint (hermes_cli/auth.py reads
// model.provider, base_url, api_key and default) — with the gateway at
// the NAS's loopback, a key that names Hermes, and a model of the
// catalog; and nothing for an agent that isn't a fnOS app's.
func TestFnosLaunchIsHermesOwnLine(t *testing.T) {
	fnosBox(t, "trim.hermes")
	h := fnosAgentIn(fnosAgentsList(), "hermes@fnos:trim.hermes")
	if h == nil {
		t.Fatal("no Hermes")
	}
	FnosCatalog([]string{"openai/gpt-4o", "anthropic/claude-sonnet-4-5"})
	line := FnosLaunch(h)
	for _, want := range []string{
		"hermes config set model.provider custom",
		"hermes config set model.base_url http://127.0.0.1:",
		"hermes config set model.api-key ",
		"hermes config set model.default openai/gpt-4o",
	} {
		if want == "hermes config set model.api-key " {
			// the key is agentKeyAt's: Token + "-hermes" at the loopback
			if !strings.Contains(line, "model.api_key ") || strings.Contains(line, "model.api_key  ") {
				t.Errorf("the line's key is missing: %q", line)
			}
			continue
		}
		if !strings.Contains(line, want) {
			t.Errorf("the line lacks %q: %q", want, line)
		}
	}
	if n := strings.Count(line, " && "); n != 3 {
		t.Errorf("%d && in the line, not 3: %q", n, line)
	}
	if FnosLaunch(&Agent{ID: "hermes"}) != "" {
		t.Error("a line for a Hermes that isn't a fnOS app's")
	}
	if FnosLaunch(nil) != "" {
		t.Error("a line for no agent")
	}
	// the catalog empty: a model to edit
	FnosCatalog(nil)
	if line = FnosLaunch(h); !strings.Contains(line, "model.default openai/gpt-4o-mini") {
		t.Errorf("not the catalog-empty default in the line: %q", line)
	}
}

// A volume without @appcenter isn't one of the app center's; the
// agent's folder on it isn't looked at.
func TestFnosVolumeNeedsTheAppCenter(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "vol2", "@appdata", "trim.hermes"), 0o755)
	os.MkdirAll(filepath.Join(root, "vol3", "@appcenter"), 0o755)
	os.MkdirAll(filepath.Join(root, "vol3", "@appdata", "trim.hermes", "hermes"), 0o700)
	old := fnosVolumes
	fnosVolumes = func() []string {
		fs, _ := filepath.Glob(filepath.Join(root, "vol*"))
		var out []string
		for _, v := range fs {
			if isDir(filepath.Join(v, "@appcenter")) {
				out = append(out, v)
			}
		}
		return out
	}
	t.Cleanup(func() { fnosVolumes = old })
	if a := fnosHomeOf(fnosAgents[0]); a != filepath.Join(root, "vol3", "@appdata", "trim.hermes") {
		t.Errorf("home: %q", a)
	}
}

// Connecting a fnOS app's agent writes its config, which on a stock fnOS
// is the app's user's alone (0700, another's): Connect says so, with the
// line to run as that user, and never a bare permission denied.
func TestFnosConnectSaysWhoseItIs(t *testing.T) {
	// the box alone leaves the machine's own config visible, and any
	// provider on it gives Connect a model to give (no NoModelsError,
	// and no fnOS error on the unwritable folder either): the same home
	// the other connect tests read from
	syncHome(t)
	fnosBox(t, "trim.hermes")
	h := fnosAgentIn(fnosAgentsList(), "hermes@fnos:trim.hermes")
	if h == nil {
		t.Fatal("no Hermes")
	}
	// the test runs as its own user, and the box's folders are its own:
	// writable, so Connect is the plain connect, which needs a model
	// (NoModelsError, as anywhere) — not the fnOS error. When the catalog
	// has models (another test's saved providers kept, same stamp), the
	// plain connect succeeds and writes the config: unwired again, or the
	// second Connect below is "kept" before its hook is asked.
	err := h.Connect()
	var other *FnosOtherUserError
	if errors.As(err, &other) {
		t.Fatalf("writable folder, and the fnOS error: %v", err)
	}
	os.Remove(h.Path)
	h.Disconnect()
	t.Logf("writable: %T %v", err, err)
	// a folder of another's mode: 0700 with no write bit for magpie's
	// user, as the NAS's is — made so by the mode alone, since the test
	// can't change the owner
	dir := filepath.Dir(h.Path)
	os.Chmod(dir, 0o000)
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	err = h.Connect()
	if !errors.As(err, &other) {
		t.Fatalf("not the fnOS error on a folder magpie can't open: %T %v", err, err)
	}
	if !strings.Contains(err.Error(), "as trim.hermes's user") || !strings.Contains(err.Error(), "hermes config set model.provider custom") {
		t.Errorf("the error doesn't say the line to run: %q", err.Error())
	}
	// Disconnect of one not connected has nothing to undo, closed or not
	if err := h.Disconnect(); err != nil {
		t.Errorf("Disconnect of one not connected: %v", err)
	}
}

// fnosWritable: by the mode, for the owner, the group and others.
func TestFnosWritableByMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	os.WriteFile(p, []byte("a: b\n"), 0o600)
	if !fnosWritable(p) {
		t.Error("own file, 0600: not writable")
	}
	os.Chmod(p, 0o444)
	if fnosWritable(p) {
		t.Error("own file, 0444: writable")
	}
	os.Chmod(p, 0o600)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	os.Chmod(filepath.Dir(p), 0o500)
	t.Cleanup(func() { os.Chmod(filepath.Dir(p), 0o700) })
	if fnosWritable(p) {
		t.Error("a file to make in a folder of 0500: writable")
	}
	// the content wasn't touched by the look (never opened for writing)
	os.Chmod(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte("a: b\n"), 0o600)
	fnosWritable(p)
	if b, _ := os.ReadFile(p); string(b) != "a: b\n" {
		t.Error("the look wrote to the file")
	}
}
