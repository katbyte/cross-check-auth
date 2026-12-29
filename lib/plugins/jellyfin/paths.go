package jellyfin

import (
	"net/http"

	"github.com/katbyte/cross-check-auth/lib/plugins"
)

// read is the methods of a request that only fetches.
var read = []string{http.MethodGet, http.MethodHead}

// The reasons a path is listed, each said once.
const (
	whyStreams   = "Jellyfin sends the film, episode or track itself to anyone who has its id, with no key or with a made-up one."
	whySubtitles = "Jellyfin sends a subtitle to anyone who has the film's id, with no key or with a made-up one."
	whyLive      = "Live TV as it is watched or recorded, which Jellyfin's own description of itself says needs no key. Not measured: it takes a tuner."
	whyWebApp    = "The web app's own files, which a browser loads before anyone has signed in."
	whyBefore    = "An app asks this before sign-in, to find the server and draw its sign-in screen."
	whySignIn    = "Signing in, with a password or Quick Connect, and asking for a forgotten password: the caller has no key yet."
	whyHealth    = "Whether the server is up, as a monitor asks it. The answer is one word."
	whyPreflight = "A browser asks this before a request from another site's page, and never puts a key on it."
)

// paths is every path of Jellyfin's the gate treats in a way of its own. Those not open are the ones Jellyfin answers without checking the key,
// which a proxy that sends only some paths past the gate must include. The open ones matter once every request goes past it.
var paths = []plugins.Path{
	{Methods: read, Template: "/Videos/{ItemId}/stream", Why: whyStreams},
	{Methods: read, Template: "/Videos/{ItemId}/stream.{Container}", Why: whyStreams},
	{Methods: read, Template: "/Audio/{ItemId}/stream", Why: whyStreams},
	{Methods: read, Template: "/Audio/{ItemId}/stream.{Container}", Why: whyStreams},
	{Methods: read, Template: "/Videos/{ItemId}/{MediaSourceId}/Subtitles/{Index}/Stream.{Format}", Why: whySubtitles},
	{Methods: read, Template: "/Videos/{ItemId}/{MediaSourceId}/Subtitles/{Index}/{StartPositionTicks}/Stream.{Format}", Why: whySubtitles},
	{Methods: read, Template: "/LiveTv/LiveRecordings/{RecordingId}/stream", Why: whyLive},
	{Methods: read, Template: "/LiveTv/LiveStreamFiles/{StreamId}/stream.{Container}", Why: whyLive},

	{Methods: read, Template: "/", Open: true, Why: whyWebApp},
	{Methods: read, Template: "/web/*", Open: true, Why: whyWebApp},
	{Methods: read, Template: "/System/Info/Public", Open: true, Why: whyBefore},
	{Methods: []string{http.MethodGet, http.MethodHead, http.MethodPost}, Template: "/System/Ping", Open: true, Why: whyBefore},
	{Methods: read, Template: "/Users/Public", Open: true, Why: whyBefore},
	{Methods: read, Template: "/Branding/Configuration", Open: true, Why: whyBefore},
	{Methods: read, Template: "/Branding/Css", Open: true, Why: whyBefore},
	{Methods: read, Template: "/Branding/Css.css", Open: true, Why: whyBefore},
	{Methods: read, Template: "/Branding/Splashscreen", Open: true, Why: whyBefore},
	{Methods: read, Template: "/QuickConnect/Enabled", Open: true, Why: whyBefore},
	{Methods: []string{http.MethodPost}, Template: "/Users/AuthenticateByName", Open: true, Why: whySignIn},
	{Methods: []string{http.MethodPost}, Template: "/Users/AuthenticateWithQuickConnect", Open: true, Why: whySignIn},
	{Methods: []string{http.MethodPost}, Template: "/QuickConnect/Initiate", Open: true, Why: whySignIn},
	{Methods: read, Template: "/QuickConnect/Connect", Open: true, Why: whySignIn},
	{Methods: []string{http.MethodPost}, Template: "/Users/ForgotPassword", Open: true, Why: whySignIn},
	{Methods: []string{http.MethodPost}, Template: "/Users/ForgotPassword/Pin", Open: true, Why: whySignIn},
	{Methods: read, Template: "/health", Open: true, Why: whyHealth},
	{Methods: []string{http.MethodOptions}, Template: "/*", Open: true, Why: whyPreflight},
}
