package emby

import (
	"net/http"

	"github.com/katbyte/cross-check-auth/lib/plugins"
)

// read is the methods of a request that only fetches.
var read = []string{http.MethodGet, http.MethodHead}

// The reasons a path is listed, each said once.
const (
	whySubtitles = "Emby sends a subtitle to anyone who asks, with no key or with a made-up one."
	whyWebApp    = "The web app's own files, which a browser loads before anyone has signed in."
	whyBefore    = "An app asks this before sign-in, to find the server and draw its sign-in screen."
	whySignIn    = "Signing in, and asking for a forgotten password: the caller has no key yet."
	whyPreflight = "A browser asks this before a request from another site's page, and never puts a key on it."
	whyPlayer    = "An app's player asks for each piece of the stream it is playing with no key."
	whyPictures  = "An app asks for a picture with no key."
)

// paths is every path of Emby's the gate treats in a way of its own. Those neither open nor a bypass are the ones Emby answers without checking
// the key, which a proxy that sends only some paths past the gate must include. The rest matter once every request goes past it. A bypass is
// listed only once a real app has been seen to ask for it with no key.
var paths = []plugins.Path{
	{Methods: read, Template: "/Videos/{Id}/{MediaSourceId}/Subtitles/{Index}/Stream.{Format}", Why: whySubtitles},
	{Methods: read, Template: "/Videos/{Id}/{MediaSourceId}/Subtitles/{Index}/{StartPositionTicks}/Stream.{Format}", Why: whySubtitles},
	{Methods: read, Template: "/Items/{Id}/{MediaSourceId}/Subtitles/{Index}/Stream.{Format}", Why: whySubtitles},
	{Methods: read, Template: "/Items/{Id}/{MediaSourceId}/Subtitles/{Index}/{StartPositionTicks}/Stream.{Format}", Why: whySubtitles},

	{Methods: read, Template: "/Videos/{Id}/hls1/{PlaylistId}/{SegmentId}.{SegmentContainer}", Bypass: true, Why: whyPlayer},
	{Methods: read, Template: "/Items/{Id}/Images/{Type}", Bypass: true, Why: whyPictures},

	{Methods: read, Template: "/", Open: true, Why: whyWebApp},
	{Methods: read, Template: "/web/*", Open: true, Why: whyWebApp},
	{Methods: read, Template: "/System/Info/Public", Open: true, Why: whyBefore},
	{Methods: read, Template: "/System/Ping", Open: true, Why: whyBefore},
	{Methods: read, Template: "/Users/Public", Open: true, Why: whyBefore},
	{Methods: read, Template: "/Branding/Configuration", Open: true, Why: whyBefore},
	{Methods: read, Template: "/Branding/Css", Open: true, Why: whyBefore},
	{Methods: read, Template: "/Branding/Css.css", Open: true, Why: whyBefore},
	{Methods: []string{http.MethodPost}, Template: "/Users/AuthenticateByName", Open: true, Why: whySignIn},
	{Methods: []string{http.MethodPost}, Template: "/Users/ForgotPassword", Open: true, Why: whySignIn},
	{Methods: []string{http.MethodPost}, Template: "/Users/ForgotPassword/Pin", Open: true, Why: whySignIn},
	{Methods: read, Template: "/Connect/Exchange", Open: true, Why: "Signing in with Emby Connect: the key on it is Emby Connect's, not one of this server's."},
	{Methods: []string{http.MethodOptions}, Template: "/*", Open: true, Why: whyPreflight},
}
