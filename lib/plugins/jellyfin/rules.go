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

// The reasons a path is listed, each said once, with the name --open and --close take for it.
var (
	whyWebApp     = plugins.Reason{Name: "web-app", Why: "The web app's own files, which a browser loads before anyone has signed in."}
	whyBefore     = plugins.Reason{Name: "before-sign-in", Why: "An app asks this before sign-in, to find the server and draw its sign-in screen."}
	whySignIn     = plugins.Reason{Name: "sign-in", Why: "Signing in: the caller has no key yet."}
	whyPlugInPage = plugins.Reason{Name: "plugin-page", Why: "A plug-in's settings page, which the web app may ask for with no key."}
	whyForgot     = plugins.Reason{Name: "forgot-password", Why: "Asking for a forgotten password: the caller has no key yet."}
	whyQuick      = plugins.Reason{Name: "quick-connect", Why: "Signing in with Quick Connect: the caller has no key yet."}
	whyPing       = plugins.Reason{Name: "ping", Why: "Whether the server is there, as a monitor asks it."}
	whyPreflight  = plugins.Reason{Name: "preflight", Why: "A browser asks this before a request from another site's page, and never puts a key on it."}
)

// plugInPages are a plug-in's settings page and the list of them, which live in the web app's folder and are not its files.
var plugInPages = []string{"/web/ConfigurationPage", "/web/ConfigurationPages"}

// rules is every path of Jellyfin's the gate passes with no key. Everything else needs a key. The optional ones are left out when --strict is set.
var rules = []plugins.Rule{
	// before sign-in: the web app's own files. Plug-in pages share the folder and are not among them
	{Methods: read, Path: "/", Pass: plugins.Open, Reason: whyWebApp},
	{Methods: read, Path: "/web/*", Except: plugInPages, Pass: plugins.Open, Reason: whyWebApp},

	// before sign-in: what an app asks to find the server and draw its sign-in screen
	{Methods: read, Path: "/System/Info/Public", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/Users/Public", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/Branding/Configuration", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/Branding/Css", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/Branding/Css.css", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/Branding/Splashscreen", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/QuickConnect/Enabled", Pass: plugins.Open, Reason: whyBefore},

	// signing in with a password
	{Methods: post, Path: "/Users/AuthenticateByName", Pass: plugins.Open, Reason: whySignIn},

	// signed in: a plug-in's settings page, which Jellyfin sends to anyone. A bypass and not closed, since how its web app asks is not measured
	{Methods: read, Path: "/web/ConfigurationPage", Pass: plugins.BypassIP, Reason: whyPlugInPage},

	// optional, closed by --strict: asking for a forgotten password
	{Methods: post, Path: "/Users/ForgotPassword", Pass: plugins.Open, Optional: true, Reason: whyForgot},
	{Methods: post, Path: "/Users/ForgotPassword/Pin", Pass: plugins.Open, Optional: true, Reason: whyForgot},

	// optional, closed by --strict: signing in with Quick Connect
	{Methods: post, Path: "/QuickConnect/Initiate", Pass: plugins.Open, Optional: true, Reason: whyQuick},
	{Methods: read, Path: "/QuickConnect/Connect", Pass: plugins.Open, Optional: true, Reason: whyQuick},
	{Methods: post, Path: "/Users/AuthenticateWithQuickConnect", Pass: plugins.Open, Optional: true, Reason: whyQuick},

	// optional, closed by --strict: a monitor asking whether the server is there
	{Methods: readOrPost, Path: "/System/Ping", Pass: plugins.Open, Optional: true, Reason: whyPing},
	{Methods: read, Path: "/health", Pass: plugins.Open, Optional: true, Reason: whyPing},

	// optional, closed by --strict: what a browser asks before a request from another site's page
	{Methods: options, Path: "/*", Pass: plugins.Open, Optional: true, Reason: whyPreflight},
}
