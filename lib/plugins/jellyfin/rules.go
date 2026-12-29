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
	whyWebApp     = "The web app's own files, which a browser loads before anyone has signed in."
	whyBefore     = "An app asks this before sign-in, to find the server and draw its sign-in screen."
	whySignIn     = "Signing in: the caller has no key yet."
	whyPlugInPage = "A plug-in's settings page, which the web app may ask for with no key."
	whyForgot     = "Asking for a forgotten password: the caller has no key yet."
	whyQuick      = "Signing in with Quick Connect: the caller has no key yet."
	whyPing       = "Whether the server is there, as a monitor asks it."
	whyPreflight  = "A browser asks this before a request from another site's page, and never puts a key on it."
)

// plugInPages are a plug-in's settings page and the list of them, which live in the web app's folder and are not its files.
var plugInPages = []string{"/web/ConfigurationPage", "/web/ConfigurationPages"}

// rules is every path of Jellyfin's the gate passes with no key. Everything else needs a key. The optional ones are left out when --strict is set.
var rules = []plugins.Rule{
	// before sign-in: the web app's own files. Plug-in pages share the folder and are not among them
	{Methods: read, Path: "/", Pass: plugins.Open, Why: whyWebApp},
	{Methods: read, Path: "/web/*", Except: plugInPages, Pass: plugins.Open, Why: whyWebApp},

	// before sign-in: what an app asks to find the server and draw its sign-in screen
	{Methods: read, Path: "/System/Info/Public", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Users/Public", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Configuration", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Css", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Css.css", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Splashscreen", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/QuickConnect/Enabled", Pass: plugins.Open, Why: whyBefore},

	// signing in with a password
	{Methods: post, Path: "/Users/AuthenticateByName", Pass: plugins.Open, Why: whySignIn},

	// signed in: a plug-in's settings page, which Jellyfin sends to anyone. A bypass and not closed, since how its web app asks is not measured
	{Methods: read, Path: "/web/ConfigurationPage", Pass: plugins.Bypass, Why: whyPlugInPage},

	// optional, closed by --strict: asking for a forgotten password
	{Methods: post, Path: "/Users/ForgotPassword", Pass: plugins.Open, Optional: true, Why: whyForgot},
	{Methods: post, Path: "/Users/ForgotPassword/Pin", Pass: plugins.Open, Optional: true, Why: whyForgot},

	// optional, closed by --strict: signing in with Quick Connect
	{Methods: post, Path: "/QuickConnect/Initiate", Pass: plugins.Open, Optional: true, Why: whyQuick},
	{Methods: read, Path: "/QuickConnect/Connect", Pass: plugins.Open, Optional: true, Why: whyQuick},
	{Methods: post, Path: "/Users/AuthenticateWithQuickConnect", Pass: plugins.Open, Optional: true, Why: whyQuick},

	// optional, closed by --strict: a monitor asking whether the server is there
	{Methods: readOrPost, Path: "/System/Ping", Pass: plugins.Open, Optional: true, Why: whyPing},
	{Methods: read, Path: "/health", Pass: plugins.Open, Optional: true, Why: whyPing},

	// optional, closed by --strict: what a browser asks before a request from another site's page
	{Methods: options, Path: "/*", Pass: plugins.Open, Optional: true, Why: whyPreflight},
}
