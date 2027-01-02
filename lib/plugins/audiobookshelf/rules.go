package audiobookshelf

import (
	"net/http"

	"github.com/katbyte/cross-check-auth/lib/plugins"
)

// The methods a path is listed for: read only fetches, post sends, and options is what a browser asks before a request from another site.
var (
	read    = []string{http.MethodGet, http.MethodHead}
	post    = []string{http.MethodPost}
	patch   = []string{http.MethodPatch}
	options = []string{http.MethodOptions}

	// the web app renews its key either way
	readOrPost = []string{http.MethodGet, http.MethodHead, http.MethodPost}
)

// The reasons a path is listed, each said once, with the name --open and --close take for it.
var (
	whyWebApp    = plugins.Reason{Name: "web-app", Why: "The web app's own files, which a browser loads before anyone has signed in."}
	whyPage      = plugins.Reason{Name: "pages", Why: "A page of the web app, which Audiobookshelf draws only for a browser whose key it accepts and sends any other to sign in."}
	whyBefore    = plugins.Reason{Name: "before-sign-in", Why: "An app asks this before sign-in, to find the server and draw its sign-in screen."}
	whySignIn    = plugins.Reason{Name: "sign-in", Why: "Signing in: the caller has no key yet."}
	whyRenew     = plugins.Reason{Name: "renew", Why: "Renewing a key that has run out: the caller has none that works."}
	whyPlayer    = plugins.Reason{Name: "player", Why: "An app's player asks for the book it is playing with no key."}
	whyPictures  = plugins.Reason{Name: "pictures", Why: "An app asks for a picture with no key."}
	whyAction    = plugins.Reason{Name: "buttons", Why: "A button pressed in the web app after its key has run out, which is what renews the key."}
	whySignOut   = plugins.Reason{Name: "sign-out", Why: "Signing out after the key has run out."}
	whyLive      = plugins.Reason{Name: "live", Why: "An app's live connection, which carries its key inside where a proxy cannot see it."}
	whyOpenID    = plugins.Reason{Name: "openid", Why: "Signing in with OpenID: the caller has no key yet."}
	whyShare     = plugins.Reason{Name: "share", Why: "A book shared by a link, which whoever has the link opens with no key."}
	whyFeed      = plugins.Reason{Name: "feed", Why: "A podcast feed opened for a podcast app, which fetches it with no key."}
	whyPing      = plugins.Reason{Name: "ping", Why: "Whether the server is there, as a monitor asks it, and a phone app when a server is first added to it."}
	whyPreflight = plugins.Reason{Name: "preflight", Why: "A browser asks this before a request from another site's page, and never puts a key on it."}
)

// rules is every path of Audiobookshelf's the gate passes with no key: open ones from anywhere, and a bypass only from an address a key was just
// accepted from. Everything else needs a key. The optional ones are left out when --strict is set.
var rules = []plugins.Rule{
	// before sign-in: the web app's own files
	{Methods: read, Path: "/_next/static/*", Pass: plugins.Open, Reason: whyWebApp},
	{Methods: read, Path: "/images/*", Pass: plugins.Open, Reason: whyWebApp},
	{Methods: read, Path: "/favicon.ico", Pass: plugins.Open, Reason: whyWebApp},
	{Methods: read, Path: "/manifest.webmanifest", Pass: plugins.Open, Reason: whyWebApp},
	{Methods: read, Path: "/sw.js", Pass: plugins.Open, Reason: whyWebApp},

	// before sign-in: the sign-in page, and every other page, which sends a browser with no key there
	{Methods: read, Path: "/", Pass: plugins.Open, Reason: whyPage},
	{Methods: read, Path: "/login", Pass: plugins.Open, Reason: whyPage},
	{Methods: read, Path: "/library", Pass: plugins.Open, Reason: whyPage},
	{Methods: read, Path: "/library/*", Pass: plugins.Open, Reason: whyPage},
	{Methods: read, Path: "/settings", Pass: plugins.Open, Reason: whyPage},
	{Methods: read, Path: "/settings/*", Pass: plugins.Open, Reason: whyPage},
	{Methods: read, Path: "/account", Pass: plugins.Open, Reason: whyPage},
	{Methods: read, Path: "/account/*", Pass: plugins.Open, Reason: whyPage},

	// before sign-in: what an app asks to find the server and draw its sign-in screen
	{Methods: read, Path: "/status", Pass: plugins.Open, Reason: whyBefore},

	// signing in, from an app and from the web app
	{Methods: post, Path: "/login", Pass: plugins.Open, Reason: whySignIn},
	{Methods: post, Path: "/internal-api/login", Pass: plugins.Open, Reason: whySignIn},

	// renewing a key, which lasts an hour
	{Methods: post, Path: "/auth/refresh", Pass: plugins.Open, Reason: whyRenew},
	{Methods: readOrPost, Path: "/internal-api/refresh", Pass: plugins.Open, Reason: whyRenew},

	// playing: the book itself, whole or in pieces, which a player fetches with no key
	{Methods: read, Path: "/public/session/{Id}/track/{Index}", Pass: plugins.BypassIP, Reason: whyPlayer},
	{Methods: read, Path: "/hls/{Stream}/{File}", Pass: plugins.BypassIP, Reason: whyPlayer},

	// browsing: pictures, which an app fetches with no key
	{Methods: read, Path: "/api/items/{Id}/cover", Pass: plugins.BypassIP, Reason: whyPictures},
	{Methods: read, Path: "/api/authors/{Id}/image", Pass: plugins.BypassIP, Reason: whyPictures},

	// signed in: what a button in the web app sends. Sent when the key has just run out, it is what renews it
	{Methods: post, Path: "/library", Pass: plugins.BypassIP, Reason: whyAction},
	{Methods: post, Path: "/library/*", Pass: plugins.BypassIP, Reason: whyAction},
	{Methods: post, Path: "/settings", Pass: plugins.BypassIP, Reason: whyAction},
	{Methods: post, Path: "/settings/*", Pass: plugins.BypassIP, Reason: whyAction},
	{Methods: post, Path: "/account", Pass: plugins.BypassIP, Reason: whyAction},
	{Methods: post, Path: "/account/*", Pass: plugins.BypassIP, Reason: whyAction},

	// signed in: signing out, which the web app and an app each ask in a way of their own
	{Methods: post, Path: "/internal-api/logout", Pass: plugins.BypassIP, Reason: whySignOut},
	{Methods: post, Path: "/logout", Pass: plugins.BypassIP, Reason: whySignOut},

	// signed in: the live connection
	{Methods: readOrPost, Path: live, Pass: plugins.BypassIP, Reason: whyLive},

	// optional, closed by --strict: signing in with OpenID
	{Methods: read, Path: "/auth/openid", Pass: plugins.Open, Optional: true, Reason: whyOpenID},
	{Methods: read, Path: "/auth/openid/callback", Pass: plugins.Open, Optional: true, Reason: whyOpenID},
	{Methods: read, Path: "/auth/openid/mobile-redirect", Pass: plugins.Open, Optional: true, Reason: whyOpenID},

	// optional, closed by --strict: a book shared by a link
	{Methods: read, Path: "/share/{Slug}", Pass: plugins.Open, Optional: true, Reason: whyShare},
	{Methods: read, Path: "/public/share/{Slug}", Pass: plugins.Open, Optional: true, Reason: whyShare},
	{Methods: read, Path: "/public/share/{Slug}/cover", Pass: plugins.Open, Optional: true, Reason: whyShare},
	{Methods: read, Path: "/public/share/{Slug}/track/{Index}", Pass: plugins.Open, Optional: true, Reason: whyShare},
	{Methods: read, Path: "/public/share/{Slug}/download", Pass: plugins.Open, Optional: true, Reason: whyShare},
	{Methods: patch, Path: "/public/share/{Slug}/progress", Pass: plugins.Open, Optional: true, Reason: whyShare},

	// optional, closed by --strict: a podcast feed
	{Methods: read, Path: "/feed/{Slug}", Pass: plugins.Open, Optional: true, Reason: whyFeed},
	{Methods: read, Path: "/feed/{Slug}/cover", Pass: plugins.Open, Optional: true, Reason: whyFeed},
	{Methods: read, Path: "/feed/{Slug}/cover.{Format}", Pass: plugins.Open, Optional: true, Reason: whyFeed},
	{Methods: read, Path: "/feed/{Slug}/item/{EpisodeId}/*", Pass: plugins.Open, Optional: true, Reason: whyFeed},

	// optional, closed by --strict: a monitor asking whether the server is there
	{Methods: read, Path: "/ping", Pass: plugins.Open, Optional: true, Reason: whyPing},
	{Methods: read, Path: "/healthcheck", Pass: plugins.Open, Optional: true, Reason: whyPing},

	// optional, closed by --strict: what a browser asks before a request from another site's page
	{Methods: options, Path: "/*", Pass: plugins.Open, Optional: true, Reason: whyPreflight},
}
