package gui

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
)

// On a 飞牛 fnOS NAS (developer.fnnas.com) an app is reached through the
// system's unified gateway (统一网关): the user opens
// https://<nas>/app/magpie, fnOS checks the user's session with the NAS
// itself, and forwards the request to the app's Unix socket
// (gatewaySocket, ${TRIM_APPDEST}/app.sock) with the user put on it, in
// place of whatever the caller sent: the account's uid (X-Trim-Userid),
// whether it is one of the NAS's administrators (X-Trim-Isadmin, true or
// false) and its name (X-Trim-Username). A request that reached the socket
// came through the gateway: the socket is the app's own, under
// /var/apps/<app>/target, which another user's process can't write to; the
// gateway is the only thing that dials it.
//
// So magpie web on the socket can take the NAS's sign-in for its key
// (MAGPIE_WEB_SIGN_IN=fnos): the NAS's administrators open the page from
// the fnOS desktop with no key to paste. It sets no cookie of the page's
// own, so a browser that came in that way is signed out of the page when
// it signs out of the NAS. The key's link still signs a browser in, and
// its cookie keeps that browser in.
//
// The setting is the package's word that the page is reached through the
// gateway alone. magpie can't check that, so it refuses fnos unless the
// page is on a Unix socket (MAGPIE_WEB_SOCKET, which the package sets):
// a TCP port would be one any process on the NAS could dial with headers
// of its own. The gateway's client routes (/v1/…) are judged by the
// gateway (onePort), with a gateway key, as everywhere.

// fnosSocket is the environment variable naming the Unix socket magpie
// web's page listens on (web.go): fnOS's unified gateway forwards to it.
const fnosSocket = "MAGPIE_WEB_SOCKET"

// fnosHeaders are the three headers fnOS's gateway puts on every request
// it forwards, each named once, in place of the caller's.
var fnosHeaders = []string{"X-Trim-Userid", "X-Trim-Isadmin", "X-Trim-Username"}

// fnosSignIn lets in a request the NAS's gateway passed from one of the
// NAS's administrators in a browser: a uid and its name, a role of admin
// (X-Trim-Isadmin true), for a request the page itself or a browser
// opening it asked for (boxFetched). Another account is turned away — the
// page holds magpie's keys and sign-ins, which are the administrators' —
// and so is a request that names any of the three twice, which the
// gateway doesn't.
func fnosSignIn(r *http.Request) (why, short string) {
	if !fnosPeer(r.RemoteAddr) {
		return "This request didn't come through fnOS's gateway on the app's socket, so the headers it carries (X-Trim-*) are the caller's own, not the gateway's.", "peer " + r.RemoteAddr + " is not on the app's socket"
	}
	for _, k := range fnosHeaders {
		if n := len(r.Header.Values(k)); n > 1 {
			return fmt.Sprintf("This request names %s %d times, and the gateway names it once, in place of what the caller sent: it didn't come through the NAS's sign-in alone.", k, n), fmt.Sprintf("%s sent %d times", k, n)
		}
	}
	uid, admin, name := r.Header.Get("X-Trim-Userid"), r.Header.Get("X-Trim-Isadmin"), r.Header.Get("X-Trim-Username")
	switch {
	case uid == "":
		return "The NAS's gateway sent no signed-in account with this request (X-Trim-Userid), so it came past the gateway: dial the page through /app/magpie, signed in to the NAS.", "no NAS account sent"
	case admin != "true":
		role := "not an administrator's"
		if admin == "false" {
			role = "an ordinary user's"
		} else if admin != "" {
			role = fmt.Sprintf("%q, which is no role the gateway sends", admin)
		}
		return fmt.Sprintf("The NAS account %s (uid %s) isn't one of the NAS's administrators (X-Trim-Isadmin %s), and magpie's settings and keys are theirs. An administrator can give it a gateway key for its agents.", fnosAccount(name, uid), uid, role), fmt.Sprintf("NAS account %s is %s", uid, admin)
	case name == "":
		return fmt.Sprintf("The NAS's gateway sent the account's uid (%s) but not its name (X-Trim-Username), which it puts on every request it forwards.", uid), "no X-Trim-Username sent"
	}
	return fnosFetched(r)
}

// fnosFetched is boxFetched for a NAS reached over plain HTTP: a browser
// sends no Sec-Fetch-Site on an insecure origin (Chrome on http://nas:5666
// leaves it out), so an empty one is not an old browser but the NAS's
// own address, and the gateway's account is the sign-in. The page's own
// API check (ownPageCheck) reads it the same way: with no Sec-Fetch-Site,
// an Origin that is absent or names the request's own Host is the page's
// own; any other is turned away, as before.
func fnosFetched(r *http.Request) (why, short string) {
	if r.Header.Get("Sec-Fetch-Site") == "" {
		if o := r.Header.Get("Origin"); o != "" && !ownOrigin(r, o) {
			return "Another page (Origin " + o + ") asked for this over the NAS's plain HTTP, where the browser names no Sec-Fetch-Site; the page's own asks name the NAS itself.", "asked by another page (" + o + ")"
		}
		return "", ""
	}
	return boxFetched(r)
}

// ownOrigin says the Origin header o names the request's own host, as the
// page's own requests do (scheme aside: the gateway is HTTP, a proxy may
// be HTTPS).
func ownOrigin(r *http.Request, o string) bool {
	u, err := url.Parse(o)
	if err != nil || u.Host == "" {
		return false
	}
	h := r.Host
	if i := strings.Index(h, "/"); i >= 0 {
		h = h[:i]
	}
	return strings.EqualFold(u.Host, h)
}

// fnosAccount is how a sign-in's refusal names the account: its name when
// the gateway sent one, else its uid.
func fnosAccount(name, uid string) string {
	if name == "" {
		return uid
	}
	return fmt.Sprintf("%q", name)
}

// fnosPeer says addr, a request's peer, is the gateway's connection on
// the app's Unix socket: which the socket's own name, the peer's
// (the empty name, as Go gives it for an unnamed peer socket) or "@" —
// and not a TCP address, which a socket never has. An address it can't
// read as either is not. The empty string is not either: a peer with no
// address at all is a request built in this process's memory (a test's,
// or a handler's internal ask), which the gateway's trust is not for —
// the gateway's dial has a name, unnamed or the socket's path (audit #7:
// it trusted "" too, and a handler could then put the admin headers on
// an ask of its own).
func fnosPeer(addr string) bool {
	if addr == "" {
		return false
	}
	// Go's http server on a Unix socket gives RemoteAddr as "@" for a
	// peer with no name (an unnamed socket, as the gateway's is), or as
	// the peer socket's path.
	if addr == "@" || strings.HasPrefix(addr, "/") {
		return true
	}
	// a host:port is a TCP peer: never the socket's
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return false
	}
	// anything else (a path with no leading slash, an abstract name with
	// a leading NUL) is read as a socket name only when it isn't an IP
	_, err := netip.ParseAddr(addr)
	return err != nil
}

// fnosOnSocket says whether the page is being served on a Unix socket,
// which is what lets MAGPIE_WEB_SIGN_IN=fnos be taken: the socket is the
// app's own, which the NAS's gateway alone dials. It errs when the setting
// is fnos and no socket is named.
func fnosOnSocket() error {
	if strings.TrimSpace(os.Getenv(fnosSocket)) == "" {
		return errors.New("MAGPIE_WEB_SIGN_IN=fnos is for magpie web on a fnOS app's Unix socket, and MAGPIE_WEB_SOCKET, which the app's package sets, isn't: on a TCP port any process on the NAS could send the headers it reads")
	}
	return nil
}

// FnosApp says whether this magpie runs as a fnOS app: signed in by the
// NAS on the app's socket. The app's binary is the package's (fnpack put
// it there, an fpk upgrade replaces it), so the updater must not replace
// it itself — an upstream binary doesn't know the fnos sign-in and dies
// at once on start, and the package manager's next upgrade would put
// back over what it wrote (the fight update.Packaged tells of). The
// page's Update button offers the release page instead; an fpk upgrade
// is how the binary moves.
func FnosApp() bool {
	return os.Getenv("MAGPIE_WEB_SIGN_IN") == "fnos" && strings.TrimSpace(os.Getenv(fnosSocket)) != ""
}

// fnosGatewayPrefix is the path prefix fnOS's gateway forwards the page
// under (/app/<appname>), which the gateway leaves on the request: from
// MAGPIE_WEB_PREFIX, which the package sets, or "" when the page is served
// at the root of its address.
func fnosGatewayPrefix() string {
	p := strings.TrimSpace(os.Getenv("MAGPIE_WEB_PREFIX"))
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}
