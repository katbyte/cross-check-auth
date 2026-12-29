package jellyfin

import (
	"net/http"

	"github.com/katbyte/cross-check-auth/lib/plugins"
)

// The methods a path is listed for: read only fetches, post sends, and options is what a browser asks before a request from another site.
var (
	read    = []string{http.MethodGet, http.MethodHead}
	post    = []string{http.MethodPost}
	options = []string{http.MethodOptions}

	// a monitor pings either way
	readOrPost = []string{http.MethodGet, http.MethodHead, http.MethodPost}
)

// The reasons a path is listed, each said once.
const (
	whyWebApp    = "The web app's own files, which a browser loads before anyone has signed in."
	whyBefore    = "An app asks this before sign-in, to find the server and draw its sign-in screen."
	whySignIn    = "Signing in, with a password or Quick Connect, and asking for a forgotten password: the caller has no key yet."
	whyHealth    = "Whether the server is up, as a monitor asks it. The answer is one word."
	whyPreflight = "A browser asks this before a request from another site's page, and never puts a key on it."
)

// rules is every path of Jellyfin's the gate passes with no key. Everything else needs a key.
var rules = []plugins.Rule{
	// before sign-in: the web app's own files
	{Methods: read, Path: "/", Pass: plugins.Open, Why: whyWebApp},
	{Methods: read, Path: "/web/*", Pass: plugins.Open, Why: whyWebApp},

	// before sign-in: what an app asks to find the server and draw its sign-in screen
	{Methods: read, Path: "/System/Info/Public", Pass: plugins.Open, Why: whyBefore},
	{Methods: readOrPost, Path: "/System/Ping", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Users/Public", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Configuration", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Css", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Css.css", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Splashscreen", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/QuickConnect/Enabled", Pass: plugins.Open, Why: whyBefore},

	// signing in with a password, and asking for a forgotten one
	{Methods: post, Path: "/Users/AuthenticateByName", Pass: plugins.Open, Why: whySignIn},
	{Methods: post, Path: "/Users/ForgotPassword", Pass: plugins.Open, Why: whySignIn},
	{Methods: post, Path: "/Users/ForgotPassword/Pin", Pass: plugins.Open, Why: whySignIn},

	// signing in with Quick Connect
	{Methods: post, Path: "/Users/AuthenticateWithQuickConnect", Pass: plugins.Open, Why: whySignIn},
	{Methods: post, Path: "/QuickConnect/Initiate", Pass: plugins.Open, Why: whySignIn},
	{Methods: read, Path: "/QuickConnect/Connect", Pass: plugins.Open, Why: whySignIn},

	// any time: what a browser asks before a request from another site's page
	{Methods: options, Path: "/*", Pass: plugins.Open, Why: whyPreflight},

	// any time: whether the server is up, as a monitor asks
	{Methods: read, Path: "/health", Pass: plugins.Open, Why: whyHealth},
}
