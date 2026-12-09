package agent

// A fnOS app (飞牛 fnOS, a NAS system: developer.fnnas.com) runs each of
// its apps as its own user with its own folders, so an agent installed
// from its app center — Hermes (trim.hermes), PicoClaw (picoclaw) — keeps
// its config where that user's home is, not magpie's, and magpie's user
// can't open it: the folders are 0700, and fnOS's resource model lets an
// app share what it owns, not read what another app keeps. So magpie
// finds them by name in /var/apps (where the app center puts every
// installed app's tree), shows them on the Agents page as agents of
// their own — hermes@fnos:trim.hermes, like a WSL distro's
// codex@wsl:Ubuntu — and hands the user the one line to run as that
// app's user, which points the agent at magpie's gateway in the agent's
// own words. The line is in the page's Launch field, to copy; magpie
// never writes into another app's folder.
//
// The gateway the line names is 127.0.0.1's — every app on the NAS
// shares the host's network — with the key magpie makes for the agent
// (gateway.TokenFor), so what the agent asks is counted as its own on
// the Routing page.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/yetone/magpie/internal/gateway"
)

// fnosOn says this magpie is a fnOS app: the gui sets it from
// MAGPIE_WEB_SIGN_IN once the environment is read, so the scan runs on a
// NAS and nowhere else — on a desktop /var/apps is nothing's.
var fnosOn = func() bool { return false }

// FnosApp says this magpie is a fnOS app.
func FnosApp(on bool) { fnosOn = func() bool { return on } }

// fnosAppsDir is where the app center puts an installed app's tree,
// /var/apps/<appname>, a link to its @appcenter folder; a var for tests.
var fnosAppsDir = "/var/apps"

// FnosVolumes are the storage volumes' roots, each holding the app
// center's @appcenter/<app>, @apphome/<app> and @appdata/<app>; a var for
// tests. fnOS names them vol1, vol2…, mounted at /vol1, /vol2…. The
// provider package's FLM reader looks in them too (importapps_fnos.go).
var FnosVolumes = func() []string {
	fs, _ := filepath.Glob("/vol*")
	var out []string
	for _, v := range fs {
		if isDir(filepath.Join(v, "@appcenter")) {
			out = append(out, v)
		}
	}
	return out
}

// fnosAgent is one fnOS app magpie knows the config of.
type fnosAgent struct {
	app  string // the app center's name (manifest appname)
	id   string // magpie's id for the agent (hermes)
	name string // as the page shows it
	// home: the agent's config folder under the app's data (@appdata) or
	// home (@apphome) folder; config: the config file under it
	home      string
	underHome bool
	config    string
}

// fnosAgents are the apps magpie wires: Hermes, a fnOS-built package
// (trim.hermes), whose config is in its data folder under hermes/; and
// PicoClaw, an OpenClaw fork, whose is in its home folder under
// .picoclaw/ (its format differs from OpenClaw's: agents.defaults.provider
// and model_name, a model_list of {model_name, model, api_base}). The
// order is the page's.
var fnosAgents = []fnosAgent{
	{app: "trim.hermes", id: "hermes", name: "Hermes Agent", home: "hermes", config: "config.yaml"},
	{app: "picoclaw", id: "picoclaw", name: "PicoClaw", home: ".picoclaw", underHome: true, config: "config.json"},
}

// fnosInstalled says an app of that name is installed: /var/apps has its
// folder, a link the app center keeps while the app is.
func fnosInstalled(app string) bool { return isDir(filepath.Join(fnosAppsDir, app)) }

// fnosHomeOf finds the app's folder: @appdata/<app>, or @apphome/<app>
// for an agent keeping its config in its home, on whichever volume holds
// it. "" when none does.
func fnosHomeOf(a fnosAgent) string {
	kind := "@appdata"
	if a.underHome {
		kind = "@apphome"
	}
	for _, v := range FnosVolumes() {
		if d := filepath.Join(v, kind, a.app); isDir(d) {
			return d
		}
	}
	return ""
}

// fnosPlace is the agent's place on this NAS: its home is the app's, and
// its gateway is the one every app reaches, 127.0.0.1's. spell is set so
// place.getenv reads nothing of magpie's environment for it — the app's
// variables aren't magpie's — and place.open keeps a path as it is.
func fnosPlace(a fnosAgent, home string) place {
	return place{
		home:  home,
		id:    a.id + "@fnos",
		spell: func(p string) string { return p },
		base:  func() string { return gateway.URL() },
	}
}

// fnosHermes is Hermes as a fnOS app: hermesIn's wiring at the app's
// home, with the folder found by name and a detector that doesn't open
// it. The agent is hermes@fnos:trim.hermes, its rows on the Agents page
// saying where its config is; connecting it runs the same hermesPut as
// on this machine, which writes the file — and fails on a stock fnOS,
// where magpie's user can't open the app's 0700 folder: the page then
// offers the Launch line to run as the app's user instead (api.go's
// agentJSON.Launch, FnosLaunch).
func fnosHermes(a fnosAgent, home string) *Agent {
	at := fnosPlace(a, home)
	ag := hermesIn(at)
	dir := filepath.Join(home, a.home)
	ag.ID = a.id + "@fnos:" + a.app
	ag.Name = a.name + " · 飞牛 " + a.app
	ag.Aliases, ag.Bin, ag.UA = nil, "", nil
	ag.Dir, ag.Path, ag.Home = dir, filepath.Join(dir, a.config), dir
	// found by the app's being installed and its folder being there:
	// magpie's user can't look inside (another user's 0700 folder), and
	// on a stock fnOS the file is not readable, so the look is the
	// directory's being, not the file's being opened
	ag.detect = func() bool { return fnosInstalled(a.app) && isDir(dir) }
	// every app on the NAS shares the host's loopback: the gateway at
	// 127.0.0.1 answers the agent as it answers magpie, known and asked
	ag.Gateway = at.base
	ag.reachFrom = func(base string) (ok, known bool) { return true, true }
	// connecting writes the file, which on a stock fnOS is the app's
	// user's alone: said so, with the line to run as that user
	ag.connectHook = func() (Connection, error) { return fnosConnect(ag) }
	ag.fnos = &fnosInfo{app: a.app, config: ag.Path, home: home}
	return ag
}

// fnosInfo is what the page shows of an agent that is a fnOS app: the
// app center's name of it, its config's place, and the home the app's
// user runs with (for the administrator's line).
type fnosInfo struct {
	app    string
	config string
	home   string
}

// Fnos is the agent's fnOS info: the app's name, its config's place and
// its user's home, for the gui to build the administrator's line. nil
// when the agent is not a fnOS app's.
func (a *Agent) Fnos() *fnosInfo { return a.fnos }

// AdminLine is the launch line an administrator runs as is, from any
// shell on the NAS: fnOS's apps log in with nologin shells, so "run as
// the app's user" is a sudo with its env — the app's home, its Hermes
// home, and its runtime's python, which is where trim.hermes ships the
// CLI's interpreter (runtime/python/bin/python.real under @appcenter).
// "" when the app's layout isn't Hermes's; the page leaves it out then,
// and the launch line alone stands.
func (f *fnosInfo) AdminLine(launch string) string {
	runtime := fnosRuntimeOf(f.app)
	if runtime == "" {
		return ""
	}
	// HERMES_HOME is the hermes folder, not the config.yaml inside it
	home := filepath.Dir(f.config)
	return "sudo -u " + f.app + " env HOME=" + f.home + " HERMES_HOME=" + home + " " + runtime + " -m hermes_cli.main " + strings.TrimPrefix(launch, "hermes ")
}

// fnosRuntimeOf names the python that runs the app's CLI, probed where
// trim.hermes ships it; "" elsewhere.
func fnosRuntimeOf(app string) string {
	for _, vol := range FnosVolumes() {
		if p := filepath.Join(vol, "@appcenter", app, "runtime", "python", "bin", "python.real"); isFile(p) {
			return p
		}
	}
	return ""
}

// fnosAgentsList is every fnOS agent installed, as All lists them.
func fnosAgentsList() []*Agent {
	if !fnosOn() {
		return nil
	}
	var out []*Agent
	for _, a := range fnosAgents {
		if !fnosInstalled(a.app) {
			continue
		}
		home := fnosHomeOf(a)
		if home == "" {
			continue
		}
		if a.id == "hermes" {
			out = append(out, fnosHermes(a, home))
		}
	}
	return out
}

// FnosLaunch is the line to run as the app's user that points the agent
// at magpie's gateway, in the agent's own words: Hermes's `hermes model
// set custom`, with the gateway's URL, the key magpie made for the agent
// and the first model of the catalog. "" for an agent that isn't a fnOS
// app's. It is the page's Launch for the row, to copy: an administrator
// runs it through runuser -u <app> on the NAS's terminal, or it goes in
// the agent's own terminal.
func FnosLaunch(a *Agent) string {
	if a == nil || a.fnos == nil || !fnosOn() || !strings.HasPrefix(a.ID, "hermes@") {
		return ""
	}
	gw := gateway.URL()
	// the model as the gateway names it (provider/model, as /v1/models
	// lists it): asked of the gateway on the wire, not of magpie's page
	model := fnosFirstModel()
	// Hermes's own config command, four keys of its model section — the
	// same ones its interactive `hermes model` writes for a custom
	// endpoint (hermes_cli/auth.py reads model.provider, base_url,
	// api_key and default). Its config set stores the key as a reference
	// into .env (HERMES_MODEL_API_KEY), which is where Hermes keeps
	// secrets; on fnOS the wrapper merges .env on start and keeps what's
	// there, so the key survives restarts. The keys are joined with &&
	// so a failure stops the rest.
	key := agentKeyAt("hermes", gw)
	return strings.Join([]string{
		"hermes config set model.provider custom",
		"hermes config set model.base_url " + gw + "/v1",
		"hermes config set model.api_key " + key,
		"hermes config set model.default " + model,
	}, " && ")
}

// fnosFirstModel is the catalog's first model, for the line's default;
// the gateway takes it as provider/model. "openai/gpt-4o-mini" when the
// catalog is empty (no provider added yet), which the user edits in the
// line anyway — the gateway says "unknown model" until one serves it.
var fnosModels = func() []string { return nil }

// FnosCatalog gives fnos.go the catalog's models, for FnosLaunch.
func FnosCatalog(models []string) { fnosModels = func() []string { return models } }

// fnosFirstModel: the first of the catalog; "openai/gpt-4o-mini" when the
// catalog is empty, which the user edits in the line anyway.
func fnosFirstModel() string {
	if ms := fnosModels(); len(ms) > 0 {
		return ms[0]
	}
	return "openai/gpt-4o-mini"
}

// FnosOtherUserError is a change to a fnOS app's agent that magpie
// can't make: the app's config is its own user's, 0700, and magpie's
// user isn't that one. Line is the command to run instead, as the app's
// user; Admin, the same with sudo and the user's env spelled out, for an
// administrator's shell on the NAS (the app's user logs in with nologin).
type FnosOtherUserError struct {
	App   string
	Line  string
	Admin string
	Err   error
}

func (e *FnosOtherUserError) Error() string {
	return e.App + " keeps its config as its own user on fnOS, which magpie's user can't open (" + e.Err.Error() + "). Run this as " + e.App + "'s user, in its own terminal on fnOS (where its hermes is on PATH), and it puts magpie's gateway in " + e.App + "'s config the same way:\n\n" + e.Line
}

// fnosConnect is a.connect for a fnOS app's agent: the same, when the
// config is magpie's to write (an administrator put magpie's user in the
// app's group, say); and otherwise FnosOtherUserError with the line to
// run as the app's user, not the bare permission denied.
func fnosConnect(a *Agent) (Connection, error) {
	if a.fnos != nil && !fnosWritable(a.Path) {
		return Connection{}, &FnosOtherUserError{App: a.fnos.app, Line: FnosLaunch(a), Admin: a.fnos.AdminLine(FnosLaunch(a)), Err: errNotYours}
	}
	return a.connect()
}

// errNotYours stands in for the open's error when magpie's user can't
// even see whether the file is there (the folder is 0700 and another's).
var errNotYours = errors.New("permission denied")

// fnosWritable says the file at path is one magpie's user may write: the
// file's own mode when it's there, its folder's when it isn't (the file
// is made in it). Looked at, never tried: opening the file to find out
// would truncate it.
func fnosWritable(path string) bool {
	p := path
	if _, err := os.Stat(path); err != nil {
		p = filepath.Dir(path)
	}
	fi, err := os.Stat(p)
	if err != nil {
		return false
	}
	m := fi.Mode().Perm()
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return m&0o002 != 0
	}
	if st.Uid == uint32(os.Getuid()) {
		return m&0o200 != 0
	}
	if inGroup(st.Gid) {
		return m&0o020 != 0
	}
	return m&0o002 != 0
}

// inGroup says magpie's user is in group gid.
func inGroup(gid uint32) bool {
	ids, err := os.Getgroups()
	if err != nil {
		return false
	}
	for _, i := range ids {
		if uint32(i) == gid {
			return true
		}
	}
	return false
}
