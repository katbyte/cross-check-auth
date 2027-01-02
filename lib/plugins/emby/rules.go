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

// The reasons a path is listed, each said once, with the name --open and --close take for it.
var (
	whyWebApp     = plugins.Reason{Name: "web-app", Why: "The web app's own files, which a browser loads before anyone has signed in."}
	whyIcon       = plugins.Reason{Name: "icon", Why: "The icon a browser asks for by itself, to show beside the page's name."}
	whyBefore     = plugins.Reason{Name: "before-sign-in", Why: "An app asks this before sign-in, to find the server and draw its sign-in screen."}
	whySignIn     = plugins.Reason{Name: "sign-in", Why: "Signing in: the caller has no key yet."}
	whyPlayer     = plugins.Reason{Name: "player", Why: "An app's player asks for each piece of the stream it is playing with no key."}
	whySubtitles  = plugins.Reason{Name: "subtitles", Why: "An app's player asks for the subtitles of what it is playing with no key."}
	whyPictures   = plugins.Reason{Name: "pictures", Why: "An app asks for a picture with no key."}
	whyPlugInPage = plugins.Reason{Name: "plugin-page", Why: "The web app asks for a plug-in's settings page with no key."}
	whyForgot     = plugins.Reason{Name: "forgot-password", Why: "Asking for a forgotten password: the caller has no key yet."}
	whyConnect    = plugins.Reason{Name: "connect", Why: "Signing in with Emby Connect: the key on it is Emby Connect's, not one of this server's."}
	whyPing       = plugins.Reason{Name: "ping", Why: "Whether the server is there, as a monitor asks it."}
	whyPreflight  = plugins.Reason{Name: "preflight", Why: "A browser asks this before a request from another site's page, and never puts a key on it."}
)

// plugInPages are a plug-in's settings page and the list of them, which live in the web app's folder and are not its files.
var plugInPages = []string{"/web/ConfigurationPage", "/web/ConfigurationPages"}

// rules is every path of Emby's the gate passes with no key: open ones from anywhere, and a bypass only from an address a key was just accepted
// from. Everything else needs a key. A bypass is listed only once a real app has been seen to ask for it with no key. The optional ones are
// left out when --strict is set.
//
// A player's paths are a bypass for what is playing: passed only for an item the address asked to play with a key, which every app below was
// seen to do first. Pictures cannot be tied to an item that way, since an app fetches them for everything it lists.
//
// The apps seen asking for a bypass with no key, on a server in use in December 2026 and January 2027:
//   - player: the web app in a browser, Emby for Android, and the players of a Samsung TV and a Roku
//   - subtitles: a Samsung TV's player. Emby for Android sends no key in the address either; its headers were not seen
//   - pictures: the web app in a browser, Emby for Android on phones and TVs, and a Roku
//
// Emby answers all of these without a key, so no app learns it left one off. While playing, an app sends its key with other requests, which is
// what keeps its address signed in. Paused, it sends nothing, and a Roku asks for pictures before its key when it wakes. That is why --bypass-for
// defaults to 90 minutes and not the ten it was, which refused a viewer back from an hour's pause.
var rules = []plugins.Rule{
	// before sign-in: the web app's own files. Plug-in pages share the folder and are not among them
	{Methods: read, Path: "/", Pass: plugins.Open, Reason: whyWebApp},
	{Methods: read, Path: "/web/*", Except: plugInPages, Pass: plugins.Open, Reason: whyWebApp},

	// before sign-in: the icon a browser asks for by itself
	{Methods: read, Path: "/favicon.ico", Pass: plugins.Open, Reason: whyIcon},

	// before sign-in: what an app asks to find the server and draw its sign-in screen
	{Methods: read, Path: "/System/Info/Public", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/Users/Public", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/Branding/Configuration", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/Branding/Css", Pass: plugins.Open, Reason: whyBefore},
	{Methods: read, Path: "/Branding/Css.css", Pass: plugins.Open, Reason: whyBefore},

	// signing in
	{Methods: post, Path: "/Users/AuthenticateByName", Pass: plugins.Open, Reason: whySignIn},

	// playing: the pieces of the stream, which a player fetches with no key, for an item the address asked to play
	{Methods: read, Path: "/Videos/{Id}/hls1/{PlaylistId}/{SegmentId}.{SegmentContainer}", Pass: plugins.BypassPlaying, Item: "Id", Reason: whyPlayer},

	// playing: a whole subtitle file, which some players fetch with no key, for an item the address asked to play. Emby sends it to anyone, so it
	// is a bypass and never open. Only the address a player has been seen to ask is listed: the others Emby answers the same way still need a key
	{Methods: read, Path: "/Videos/{Id}/{MediaSourceId}/Subtitles/{Index}/Stream.{Format}", Pass: plugins.BypassPlaying, Item: "Id", Reason: whySubtitles},

	// browsing and playing: pictures, which an app fetches with no key, an item's main one and numbered ones such as chapters and backdrops
	{Methods: read, Path: "/Items/{Id}/Images/{Type}", Pass: plugins.BypassIP, Reason: whyPictures},
	{Methods: read, Path: "/Items/{Id}/Images/{Type}/{Index}", Pass: plugins.BypassIP, Reason: whyPictures},

	// signed in: a plug-in's settings page, which the web app fetches with no key. Emby sends it to anyone
	{Methods: read, Path: "/web/ConfigurationPage", Pass: plugins.BypassIP, Reason: whyPlugInPage},

	// optional, closed by --strict: asking for a forgotten password
	{Methods: post, Path: "/Users/ForgotPassword", Pass: plugins.Open, Optional: true, Reason: whyForgot},
	{Methods: post, Path: "/Users/ForgotPassword/Pin", Pass: plugins.Open, Optional: true, Reason: whyForgot},

	// optional, closed by --strict: signing in with Emby Connect
	{Methods: read, Path: "/Connect/Exchange", Pass: plugins.Open, Optional: true, Reason: whyConnect},

	// optional, closed by --strict: a monitor asking whether the server is there
	{Methods: read, Path: "/System/Ping", Pass: plugins.Open, Optional: true, Reason: whyPing},

	// optional, closed by --strict: what a browser asks before a request from another site's page
	{Methods: options, Path: "/*", Pass: plugins.Open, Optional: true, Reason: whyPreflight},
}
