package emby

import (
	"net/http"

	"github.com/katbyte/cross-check-auth/lib/plugins"
)

// The methods a path is listed for: read only fetches, post sends, and options is what a browser asks before a request from another site.
var (
	read    = []string{http.MethodGet, http.MethodHead}
	post    = []string{http.MethodPost}
	options = []string{http.MethodOptions}
)

// The reasons a path is listed, each said once.
const (
	whyWebApp     = "The web app's own files, which a browser loads before anyone has signed in."
	whyIcon       = "The icon a browser asks for by itself, to show beside the page's name."
	whyBefore     = "An app asks this before sign-in, to find the server and draw its sign-in screen."
	whySignIn     = "Signing in: the caller has no key yet."
	whyPlayer     = "An app's player asks for each piece of the stream it is playing with no key."
	whyPictures   = "An app asks for a picture with no key."
	whyPlugInPage = "The web app asks for a plug-in's settings page with no key."
	whyForgot     = "Asking for a forgotten password: the caller has no key yet."
	whyConnect    = "Signing in with Emby Connect: the key on it is Emby Connect's, not one of this server's."
	whyPing       = "Whether the server is there, as a monitor asks it."
	whyPreflight  = "A browser asks this before a request from another site's page, and never puts a key on it."
)

// plugInPages are a plug-in's settings page and the list of them, which live in the web app's folder and are not its files.
var plugInPages = []string{"/web/ConfigurationPage", "/web/ConfigurationPages"}

// rules is every path of Emby's the gate passes with no key: open ones from anywhere, and a bypass only from an address a key was just accepted
// from. Everything else needs a key. A bypass is listed only once a real app has been seen to ask for it with no key. The optional ones are
// left out when --strict is set.
var rules = []plugins.Rule{
	// before sign-in: the web app's own files. Plug-in pages share the folder and are not among them
	{Methods: read, Path: "/", Pass: plugins.Open, Why: whyWebApp},
	{Methods: read, Path: "/web/*", Except: plugInPages, Pass: plugins.Open, Why: whyWebApp},

	// before sign-in: the icon a browser asks for by itself
	{Methods: read, Path: "/favicon.ico", Pass: plugins.Open, Why: whyIcon},

	// before sign-in: what an app asks to find the server and draw its sign-in screen
	{Methods: read, Path: "/System/Info/Public", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Users/Public", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Configuration", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Css", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Css.css", Pass: plugins.Open, Why: whyBefore},

	// signing in
	{Methods: post, Path: "/Users/AuthenticateByName", Pass: plugins.Open, Why: whySignIn},

	// playing: the pieces of the stream, which a player fetches with no key
	{Methods: read, Path: "/Videos/{Id}/hls1/{PlaylistId}/{SegmentId}.{SegmentContainer}", Pass: plugins.Bypass, Why: whyPlayer},

	// browsing and playing: pictures, which an app fetches with no key, an item's main one and numbered ones such as chapters and backdrops
	{Methods: read, Path: "/Items/{Id}/Images/{Type}", Pass: plugins.Bypass, Why: whyPictures},
	{Methods: read, Path: "/Items/{Id}/Images/{Type}/{Index}", Pass: plugins.Bypass, Why: whyPictures},

	// signed in: a plug-in's settings page, which the web app fetches with no key. Emby sends it to anyone
	{Methods: read, Path: "/web/ConfigurationPage", Pass: plugins.Bypass, Why: whyPlugInPage},

	// optional, closed by --strict: asking for a forgotten password
	{Methods: post, Path: "/Users/ForgotPassword", Pass: plugins.Open, Optional: true, Why: whyForgot},
	{Methods: post, Path: "/Users/ForgotPassword/Pin", Pass: plugins.Open, Optional: true, Why: whyForgot},

	// optional, closed by --strict: signing in with Emby Connect
	{Methods: read, Path: "/Connect/Exchange", Pass: plugins.Open, Optional: true, Why: whyConnect},

	// optional, closed by --strict: a monitor asking whether the server is there
	{Methods: read, Path: "/System/Ping", Pass: plugins.Open, Optional: true, Why: whyPing},

	// optional, closed by --strict: what a browser asks before a request from another site's page
	{Methods: options, Path: "/*", Pass: plugins.Open, Optional: true, Why: whyPreflight},
}
