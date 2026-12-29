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
	whyWebApp    = "The web app's own files, which a browser loads before anyone has signed in."
	whyIcon      = "The icon a browser asks for by itself, to show beside the page's name."
	whyConnect   = "Signing in with Emby Connect: the key on it is Emby Connect's, not one of this server's."
	whyBefore    = "An app asks this before sign-in, to find the server and draw its sign-in screen."
	whySignIn    = "Signing in, and asking for a forgotten password: the caller has no key yet."
	whyPreflight = "A browser asks this before a request from another site's page, and never puts a key on it."
	whyPlayer    = "An app's player asks for each piece of the stream it is playing with no key."
	whyPictures  = "An app asks for a picture with no key."
)

// rules is every path of Emby's the gate passes with no key: open ones from anywhere, and a bypass only from an address a key was just accepted
// from. Everything else needs a key. A bypass is listed only once a real app has been seen to ask for it with no key.
var rules = []plugins.Rule{
	// before sign-in: the web app's own files
	{Methods: read, Path: "/", Pass: plugins.Open, Why: whyWebApp},
	{Methods: read, Path: "/web/*", Pass: plugins.Open, Why: whyWebApp},

	// before sign-in: the icon a browser asks for by itself
	{Methods: read, Path: "/favicon.ico", Pass: plugins.Open, Why: whyIcon},

	// before sign-in: what an app asks to find the server and draw its sign-in screen
	{Methods: read, Path: "/System/Info/Public", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/System/Ping", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Users/Public", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Configuration", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Css", Pass: plugins.Open, Why: whyBefore},
	{Methods: read, Path: "/Branding/Css.css", Pass: plugins.Open, Why: whyBefore},

	// signing in, and asking for a forgotten password
	{Methods: post, Path: "/Users/AuthenticateByName", Pass: plugins.Open, Why: whySignIn},
	{Methods: post, Path: "/Users/ForgotPassword", Pass: plugins.Open, Why: whySignIn},
	{Methods: post, Path: "/Users/ForgotPassword/Pin", Pass: plugins.Open, Why: whySignIn},

	// signing in with Emby Connect
	{Methods: read, Path: "/Connect/Exchange", Pass: plugins.Open, Why: whyConnect},

	// playing: the pieces of the stream, which a player fetches with no key
	{Methods: read, Path: "/Videos/{Id}/hls1/{PlaylistId}/{SegmentId}.{SegmentContainer}", Pass: plugins.Bypass, Why: whyPlayer},

	// browsing and playing: pictures, which an app fetches with no key, an item's main one and numbered ones such as chapters and backdrops
	{Methods: read, Path: "/Items/{Id}/Images/{Type}", Pass: plugins.Bypass, Why: whyPictures},
	{Methods: read, Path: "/Items/{Id}/Images/{Type}/{Index}", Pass: plugins.Bypass, Why: whyPictures},

	// any time: what a browser asks before a request from another site's page
	{Methods: options, Path: "/*", Pass: plugins.Open, Why: whyPreflight},
}
