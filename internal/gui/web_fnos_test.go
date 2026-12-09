package gui

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// fnosGateway is how Go's http server names the peer of a request on a Unix
// socket from an unnamed socket, as fnOS's gateway's is.
const fnosGateway = "@"

// fnosSignedIn are the headers fnOS's unified gateway put on a request it
// forwarded to the app's socket from a browser signed in to the NAS as one
// of its administrators: the account's uid, its role and its name.
var fnosSignedIn = []string{"X-Trim-Userid", "1000", "X-Trim-Isadmin", "true", "X-Trim-Username", "hegang"}

var (
	fnosPage = []string{"Accept", "text/html,application/xhtml+xml", "Sec-Fetch-Site", "none", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document"}
	fnosAPI  = []string{"Sec-Fetch-Site", "same-origin", "Sec-Fetch-Mode", "cors", "Sec-Fetch-Dest", "empty"}
)

// fnosCall is a request the NAS's gateway forwarded to the page.
func fnosCall(t *testing.T, h http.Handler, method, target string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(""))
	r.RemoteAddr, r.Host = fnosGateway, "nas.local"
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// fnosHome sets the package's settings: sign-in by the NAS, on the app's
// socket, under the gateway's prefix.
func fnosHome(t *testing.T) {
	t.Helper()
	onePortHome(t)
	t.Setenv("MAGPIE_WEB_SIGN_IN", "fnos")
	t.Setenv("MAGPIE_WEB_SOCKET", filepath.Join(t.TempDir(), "app.sock"))
	t.Setenv("MAGPIE_WEB_PREFIX", "/app/magpie")
}

// fnosBox is magpie web's page as StartWeb serves it in a fnOS app;
// reached says the page answered.
func fnosBox(t *testing.T, reached *bool) http.Handler {
	t.Helper()
	box, err := webBoxSignIn()
	if err != nil || box == nil {
		t.Fatalf("MAGPIE_WEB_SIGN_IN=fnos: %v", err)
	}
	return webServed("3425", onePortWebKey, "", box, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		*reached = true
		rw.WriteHeader(http.StatusTeapot)
	}))
}

// An administrator of the NAS, signed in to it, opens the page and its
// API through the gateway with no key: none asked for, no cookie set.
func TestFnosSignInOpensThePage(t *testing.T) {
	fnosHome(t)
	var reached bool
	h := fnosBox(t, &reached)
	open := func(name, method, target string, hdr ...string) {
		t.Helper()
		reached = false
		w := fnosCall(t, h, method, target, hdr...)
		if w.Code != http.StatusTeapot || !reached {
			t.Errorf("%s: %d, reached %v: %s", name, w.Code, reached, w.Body)
		}
		if sc := w.Header().Values("Set-Cookie"); len(sc) > 0 {
			t.Errorf("%s: set %v", name, sc)
		}
	}
	open("the page", "GET", "/app/magpie/", over(fnosSignedIn, fnosPage...)...)
	open("the page, asked for its view", "GET", "/app/magpie/?view=providers", over(fnosSignedIn, fnosPage...)...)
	open("its API, read", "GET", "/app/magpie/api/settings", over(fnosSignedIn, fnosAPI...)...)
	open("its API, written", "POST", "/app/magpie/api/settings", over(fnosSignedIn, over(fnosAPI, "Origin", "https://nas.local")...)...)
	open("its script", "GET", "/app/magpie/boot.js", over(fnosSignedIn, "Sec-Fetch-Site", "same-origin", "Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "script")...)
}

// The NAS on its plain HTTP address (http://nas:5666): a browser sends no
// Sec-Fetch-Site on an insecure origin, and the page opens all the same —
// the gateway's account is the sign-in — with the Origin naming the NAS
// when there is one, as a fetch of the page's own sends. Seen on a NAS:
// the desktop opened magpie to its sign-in page, over HTTP, for this.
func TestFnosSignInOverPlainHTTP(t *testing.T) {
	fnosHome(t)
	var reached bool
	h := fnosBox(t, &reached)
	open := func(name, method, target string, hdr ...string) {
		t.Helper()
		reached = false
		w := fnosCall(t, h, method, target, hdr...)
		if w.Code != http.StatusTeapot || !reached {
			t.Errorf("%s: %d, reached %v: %s", name, w.Code, reached, w.Body)
		}
	}
	// no Sec-Fetch-Site at all, as Chrome sends it on http://
	open("the page, navigated", "GET", "/app/magpie/", over(fnosSignedIn, "Accept", "text/html,application/xhtml+xml", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document")...)
	open("its API, read", "GET", "/app/magpie/api/settings", fnosSignedIn...)
	// the page's own fetch names the NAS as Origin, in either scheme
	open("its API, written, Origin the NAS", "POST", "/app/magpie/api/settings", over(fnosSignedIn, "Origin", "http://nas.local")...)
	open("its API, read, Origin the NAS behind HTTPS", "GET", "/app/magpie/api/settings", over(fnosSignedIn, "Origin", "https://nas.local")...)
	// a Sec-Fetch-Site that is sent is read as before: another site's page
	reached = false
	w := fnosCall(t, h, "GET", "/app/magpie/api/settings", over(fnosSignedIn, "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "cors", "Sec-Fetch-Dest", "empty")...)
	if w.Code != http.StatusUnauthorized || reached {
		t.Errorf("cross-site with the header sent: %d, reached %v", w.Code, reached)
	}
}

// Only the NAS's administrators get in by its sign-in, from the gateway on
// the app's socket: a request that came another way (a TCP peer, which the
// package's settings never serve), one with no account, an ordinary
// user's, one with no name, or one naming a header twice. The page and the
// API are both refused, with the gateway's reason.
func TestFnosSignInTurnsAway(t *testing.T) {
	fnosHome(t)
	var reached bool
	h := fnosBox(t, &reached)
	refused := func(name, method, target, peer string, hdr ...string) {
		t.Helper()
		reached = false
		r := httptest.NewRequest(method, target, strings.NewReader(""))
		r.RemoteAddr, r.Host = peer, "nas.local"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized || reached {
			t.Errorf("%s: %d, reached %v: %s", name, w.Code, reached, w.Body)
		}
	}
	refused("no account", "GET", "/app/magpie/api/settings", fnosGateway, fnosAPI...)
	refused("an ordinary user", "GET", "/app/magpie/api/settings", fnosGateway, over(fnosAPI, "X-Trim-Userid", "1001", "X-Trim-Isadmin", "false", "X-Trim-Username", "guest")...)
	refused("a role the gateway doesn't send", "GET", "/app/magpie/api/settings", fnosGateway, over(fnosAPI, "X-Trim-Userid", "1001", "X-Trim-Isadmin", "1", "X-Trim-Username", "guest")...)
	refused("no name", "GET", "/app/magpie/api/settings", fnosGateway, over(fnosAPI, "X-Trim-Userid", "1000", "X-Trim-Isadmin", "true")...)
	refused("a TCP peer with the headers", "GET", "/app/magpie/api/settings", "127.0.0.1:5555", over(fnosSignedIn, fnosAPI...)...)
	// over plain HTTP the browser names no Sec-Fetch-Site, and an Origin of
	// another page is then the one thing that says it was asked for: refused
	refused("another page over plain HTTP", "GET", "/app/magpie/api/settings", fnosGateway, over(fnosSignedIn, "Origin", "https://evil.example")...)
	refused("another page's navigation over plain HTTP", "GET", "/app/magpie/", fnosGateway, over(fnosSignedIn, "Accept", "text/html", "Origin", "https://evil.example")...)
	// the uid named twice
	reached = false
	r := httptest.NewRequest("GET", "/app/magpie/api/settings", nil)
	r.RemoteAddr, r.Host = fnosGateway, "nas.local"
	for i := 0; i+1 < len(fnosSignedIn); i += 2 {
		r.Header.Set(fnosSignedIn[i], fnosSignedIn[i+1])
	}
	r.Header.Add("X-Trim-Userid", "1000")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || reached {
		t.Errorf("uid sent twice: %d, reached %v: %s", w.Code, reached, w.Body)
	}
}

// The gateway forwards the page under /app/magpie: a request under it is
// served as the page's own, one not under it is 404 (the page has one
// address), /app/magpie goes to /app/magpie/, and a redirect the page
// sends names the page under the prefix.
func TestFnosPrefixServesThePageUnderIt(t *testing.T) {
	fnosHome(t)
	var reached bool
	h := fnosBox(t, &reached)
	reached = false
	w := fnosCall(t, h, "GET", "/app/magpie/", over(fnosSignedIn, fnosPage...)...)
	if w.Code != http.StatusTeapot || !reached {
		t.Errorf("under the prefix: %d, reached %v", w.Code, reached)
	}
	// outside the prefix is 404, with the sign-in or without
	for _, hdr := range [][]string{fnosSignedIn, nil} {
		reached = false
		if w := fnosCall(t, h, "GET", "/", hdr...); w.Code != http.StatusNotFound || reached {
			t.Errorf("the root, outside the prefix: %d, reached %v", w.Code, reached)
		}
		if w := fnosCall(t, h, "GET", "/api/settings", hdr...); w.Code != http.StatusNotFound || reached {
			t.Errorf("/api, outside the prefix: %d, reached %v", w.Code, reached)
		}
	}
	// /app/magpie → /app/magpie/
	if w := fnosCall(t, h, "GET", "/app/magpie", over(fnosSignedIn, fnosPage...)...); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/app/magpie/" {
		t.Errorf("/app/magpie: %d, Location %q", w.Code, w.Header().Get("Location"))
	}
	// a .. segment under the prefix reads past it once stripped; the
	// wrapper refuses it itself, not counting on the mux's cleaning
	// (audit #12)
	for _, p := range []string{"/app/magpie/../api/settings", "/app/magpie/api/..", "/app/magpie/x/../../api/settings"} {
		reached = false
		if w := fnosCall(t, h, "GET", p, fnosSignedIn...); w.Code != http.StatusNotFound || reached {
			t.Errorf("%s: %d, reached %v", p, w.Code, reached)
		}
	}
	// a redirect the page sends gets the prefix back on
	redirecting := underPrefix(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		http.Redirect(rw, r, "/?view=x", http.StatusSeeOther)
	}))
	w = fnosCall(t, redirecting, "GET", "/app/magpie/_magpie/sign-in", fnosSignedIn...)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/app/magpie/?view=x" {
		t.Errorf("the page's redirect: %d, Location %q", w.Code, w.Header().Get("Location"))
	}
	// a Location that already carries the prefix, or another site's, is
	// left alone
	redirecting = underPrefix(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a" {
			http.Redirect(rw, r, "/app/magpie/b", http.StatusFound)
		} else {
			http.Redirect(rw, r, "https://other.example/", http.StatusFound)
		}
	}))
	if w := fnosCall(t, redirecting, "GET", "/app/magpie/a"); w.Header().Get("Location") != "/app/magpie/b" {
		t.Errorf("already under the prefix: %q", w.Header().Get("Location"))
	}
	if w := fnosCall(t, redirecting, "GET", "/app/magpie/c"); w.Header().Get("Location") != "https://other.example/" {
		t.Errorf("another site's: %q", w.Header().Get("Location"))
	}
}

// boot.js hands the page the prefix, so its scripts ask /api under it.
func TestFnosBootHandsThePageItsBase(t *testing.T) {
	fnosHome(t)
	mux := webPageHandler(t, webHost{}, nil)
	boot := func() string {
		r := httptest.NewRequest("GET", "/boot.js", nil)
		r.RemoteAddr, r.Host = fnosGateway, "nas.local"
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Body.String()
	}
	if body := boot(); !strings.Contains(body, `"base":"/app/magpie"`) {
		t.Errorf("boot.js doesn't name the prefix: %s", body[:min(len(body), 400)])
	}
	// and none without MAGPIE_WEB_PREFIX
	t.Setenv("MAGPIE_WEB_PREFIX", "")
	if body := boot(); strings.Contains(body, `"base"`) {
		t.Error("boot.js names a base with no prefix set")
	}
}

// The page listens on the socket the package named, and the socket is
// the app's user's alone.
func TestFnosPageOnItsSocket(t *testing.T) {
	fnosHome(t)
	sock := os.Getenv("MAGPIE_WEB_SOCKET")
	ln, err := webListen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	st, err := os.Stat(sock)
	if err != nil {
		t.Fatalf("no socket at %s: %v", sock, err)
	}
	if st.Mode()&0o007 != 0 {
		t.Errorf("socket %s is reachable by others (%v)", sock, st.Mode())
	}
	var reached bool
	go http.Serve(ln, fnosBox(t, &reached))
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	io.WriteString(conn, "GET /app/magpie/ HTTP/1.1\r\nHost: nas.local\r\nX-Trim-Userid: 1000\r\nX-Trim-Isadmin: true\r\nX-Trim-Username: a\r\nAccept: text/html\r\nSec-Fetch-Site: none\r\nSec-Fetch-Mode: navigate\r\nConnection: close\r\n\r\n")
	out, _ := io.ReadAll(conn)
	if !strings.Contains(string(out), "418") || !reached {
		t.Errorf("on the socket: %q, reached %v", string(out)[:min(80, len(out))], reached)
	}
}

// fnos is refused without the socket: on a TCP port any process on the NAS
// could send the headers it reads.
// A request with no peer address at all — one built in this process's
// memory, as a handler's internal ask or a test's httptest.Request is —
// is not the gateway's: the trust on the admin headers is the socket's
// dial alone (audit #7).
func TestFnosSignInNeedsAPeer(t *testing.T) {
	fnosHome(t)
	var reached bool
	h := fnosBox(t, &reached)
	r := httptest.NewRequest("GET", "/app/magpie/api/settings", nil)
	r.Header.Set("X-Trim-Userid", "1000")
	r.Header.Set("X-Trim-Isadmin", "true")
	r.Header.Set("X-Trim-Username", "admin")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.RemoteAddr = ""
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || reached {
		t.Errorf("a request with no peer: %d, reached %v (the admin headers must not count)", w.Code, reached)
	}
}

func TestFnosSignInNeedsTheSocket(t *testing.T) {
	onePortHome(t)
	t.Setenv("MAGPIE_WEB_SIGN_IN", "fnos")
	t.Setenv("MAGPIE_WEB_SOCKET", "")
	if _, err := webBoxSignIn(); err == nil || !strings.Contains(err.Error(), "MAGPIE_WEB_SOCKET") {
		t.Errorf("fnos without a socket: %v", err)
	}
	t.Setenv("MAGPIE_WEB_SIGN_IN", "fnos2")
	if _, err := webBoxSignIn(); err == nil || !strings.Contains(err.Error(), "fnos") {
		t.Errorf("fnos2: %v", err)
	}
}

// Artifacts' links, with a public address named, point under the gateway's
// prefix; without one, nowhere.
func TestFnosArtifactsUnderThePrefix(t *testing.T) {
	fnosHome(t)
	if got := ArtifactsAt(); got != "" {
		t.Errorf("no public address: %q", got)
	}
	t.Setenv("MAGPIE_PUBLIC_URL", "https://nas.local")
	if got := ArtifactsAt(); got != "https://nas.local/app/magpie" {
		t.Errorf("artifacts at: %q", got)
	}
	t.Setenv("MAGPIE_PUBLIC_URL", "not a url")
	if got := ArtifactsAt(); got != "" {
		t.Errorf("a bad address: %q", got)
	}
}

// A fnOS app is updated by the app center, which lays down the fpk, so
// the page has no update pill, button or check to draw, and its boot
// says so (app.js's about page draws one row in its place).
func TestFnosBootTellsThePageNotToUpdate(t *testing.T) {
	fnosHome(t)
	mux := webPageHandler(t, webHost{}, nil)
	r := httptest.NewRequest("GET", "/boot.js", nil)
	r.RemoteAddr, r.Host = fnosGateway, "nas.local"
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if body := w.Body.String(); !strings.Contains(body, `"fnos":true`) {
		t.Errorf("boot.js doesn't say fnOS: %s", body[:min(len(body), 400)])
	}
	// and not without MAGPIE_WEB_SIGN_IN
	t.Setenv("MAGPIE_WEB_SIGN_IN", "")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), `"fnos"`) {
		t.Error("boot.js says fnOS with no sign-in set")
	}
}

// And its updater is still: asked by the page or by the clock, nothing
// is asked of the feed, so no binary is found that the fpk can't use.
func TestFnosUpdaterAsksNothing(t *testing.T) {
	fnosHome(t)
	s := settings.Load()
	s.NoAutoUpdate = false // the settings may say on; fnOS overrides
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	updates.mu.Lock()
	asked := updates.asked
	updates.mu.Unlock()
	updates.check()
	updates.refreshLatest(settings.Load())
	updates.mu.Lock()
	state, latest := updates.state, updates.latest
	updates.mu.Unlock()
	if state != "" || latest != nil {
		t.Errorf("the updater moved in a fnOS app: state %q, latest %v", state, latest)
	}
	if !updateDue(settings.Load(), asked, time.Now()) {
		t.Log("updateDue: off, as it is for fnOS")
	}
	if updateDue(settings.Load(), asked, time.Now()) {
		t.Error("updateDue: on in a fnOS app")
	}
}
