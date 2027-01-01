package audiobookshelf_test

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/katbyte/cross-check-auth/lib/plugins"
	"github.com/katbyte/cross-check-auth/lib/plugins/audiobookshelf"
	"github.com/katbyte/cross-check-auth/lib/plugins/audiobookshelf/audiobookshelftest"
)

// junk is a key shaped like a real one that no server gave out.
var junk = audiobookshelftest.Token("mallory", time.Hour, 0xbad)

// of is the Audiobookshelf plug-in pointed at the stand-in.
func of(t *testing.T, s *audiobookshelftest.Server) *audiobookshelf.Audiobookshelf {
	t.Helper()

	return audiobookshelf.New(audiobookshelf.Options{Server: must(url.Parse(s.URL))})
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
}

// request is a listener's request for an address, with these headers as name, value pairs.
func request(method, address string, headers ...string) *plugins.Request {
	r := &plugins.Request{Method: method, Header: http.Header{}}
	r.Path, r.Query, _ = strings.Cut(address, "?")

	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}

	return r
}

// A key is found in every place Audiobookshelf reads one from and nowhere else: a bearer token, token in the address, its name as written, and the
// web app's cookie while the key in it has time left. What the door is sent holds each key and nothing else.
func TestKeysAreFoundWhereAudiobookshelfReadsThem(t *testing.T) {
	t.Parallel()

	kind := audiobookshelf.New(audiobookshelf.Options{})
	live, ended := audiobookshelftest.Token("alice", time.Hour, 1), audiobookshelftest.Token("alice", -time.Hour, 2)

	for name, c := range map[string]struct {
		r      *plugins.Request
		found  []string
		header http.Header
		params []plugins.Param
	}{
		"nothing":                       {r: request("GET", "/api/items")},
		"a bearer token":                {r: request("GET", "/api/items", "Authorization", "Bearer k1"), found: []string{"header Authorization"}, header: http.Header{"Authorization": {"Bearer k1"}}},
		"its scheme in lower case":      {r: request("GET", "/api/items", "Authorization", "bearer k1"), found: []string{"header Authorization"}, header: http.Header{"Authorization": {"Bearer k1"}}},
		"with more after it":            {r: request("GET", "/api/items", "Authorization", "  Bearer   k1 k2"), found: []string{"header Authorization"}, header: http.Header{"Authorization": {"Bearer k1"}}},
		"the first header of two":       {r: request("GET", "/api/items", "Authorization", "Bearer k1", "Authorization", "Bearer k2"), found: []string{"header Authorization"}, header: http.Header{"Authorization": {"Bearer k1"}}},
		"no token after the scheme":     {r: request("GET", "/api/items", "Authorization", "Bearer")},
		"a browser's own sign-in":       {r: request("GET", "/api/items", "Authorization", "Basic dXNlcjpwYXNz")},
		"a media server's scheme":       {r: request("GET", "/api/items", "Authorization", `MediaBrowser Token="k1"`)},
		"token in the address":          {r: request("GET", "/api/items?limit=1&token=k1"), found: []string{"address token"}, params: []plugins.Param{{Name: "token", Value: "k1"}}},
		"token percent-encoded":         {r: request("GET", "/api/items?tok%65n=k1"), found: []string{"address token"}, params: []plugins.Param{{Name: "token", Value: "k1"}}},
		"token in capitals":             {r: request("GET", "/api/items?TOKEN=k1&Token=k1")},
		"another server's name for it":  {r: request("GET", "/api/items?api_key=k1&apikey=k1")},
		"an empty key":                  {r: request("GET", "/api/items?token=", "Authorization", "Bearer ")},
		"the web app's cookie":          {r: request("GET", "/library", "Cookie", "theme=dark; access_token="+live+"; refresh_token=r1"), found: []string{"cookie access_token"}, header: http.Header{"Cookie": {"access_token=" + live}}},
		"a cookie whose time is up":     {r: request("GET", "/library", "Cookie", "access_token="+ended+"; refresh_token=r1")},
		"a cookie that says no end":     {r: request("GET", "/library", "Cookie", "access_token=k1"), found: []string{"cookie access_token"}, header: http.Header{"Cookie": {"access_token=k1"}}},
		"the cookie that renews a key":  {r: request("GET", "/library", "Cookie", "refresh_token="+live)},
		"a cookie of another name":      {r: request("GET", "/library", "Cookie", "xaccess_token="+live+"; access_token2="+live)},
		"a header whose time is up":     {r: request("GET", "/api/items", "Authorization", "Bearer "+ended), found: []string{"header Authorization"}, header: http.Header{"Authorization": {"Bearer " + ended}}},
		"a header and the address":      {r: request("GET", "/api/items?token=k2", "Authorization", "Bearer k1"), found: []string{"header Authorization", "address token"}, header: http.Header{"Authorization": {"Bearer k1"}}, params: []plugins.Param{{Name: "token", Value: "k2"}}},
		"a header and a cookie":         {r: request("GET", "/api/items", "Authorization", "Bearer k1", "Cookie", "access_token="+live), found: []string{"header Authorization", "cookie access_token"}, header: http.Header{"Authorization": {"Bearer k1"}, "Cookie": {"access_token=" + live}}},
		"the address twice":             {r: request("GET", "/api/items?token=k1&token=k2"), found: []string{"address token", "address token"}, params: []plugins.Param{{Name: "token", Value: "k1"}, {Name: "token", Value: "k2"}}},
		"the cookie twice":              {r: request("GET", "/library", "Cookie", "access_token=k1; access_token=k2"), found: []string{"cookie access_token", "cookie access_token"}, header: http.Header{"Cookie": {"access_token=k1", "access_token=k2"}}},
		"the cookie in two headers":     {r: request("GET", "/library", "Cookie", "access_token=k1", "Cookie", "access_token=k2"), found: []string{"cookie access_token", "cookie access_token"}, header: http.Header{"Cookie": {"access_token=k1", "access_token=k2"}}},
		"a cookie in quotes":            {r: request("GET", "/library", "Cookie", `access_token="k1"`), found: []string{"cookie access_token"}, header: http.Header{"Cookie": {"access_token=k1"}}},
		"a key as long as a real one":   {r: request("GET", "/api/items", "Authorization", "Bearer "+strings.Repeat("a", 400)), found: []string{"header Authorization"}, header: http.Header{"Authorization": {"Bearer " + strings.Repeat("a", 400)}}},
		"a key with every part of one":  {r: request("GET", "/api/items?token="+live), found: []string{"address token"}, params: []plugins.Param{{Name: "token", Value: live}}},
		"what a request says of itself": {r: request("GET", "/api/items", "X-Refresh-Token", live, "X-Return-Tokens", "true")},
	} {
		keys := kind.Keys(c.r)

		if !slices.Equal(keys.Found, c.found) {
			t.Errorf("%s: found in %q, want %q", name, keys.Found, c.found)
		}
		if keys.None() != (len(c.found) == 0) {
			t.Errorf("%s: None() = %v with %d found", name, keys.None(), len(c.found))
		}
		if len(keys.Header) != len(c.header) {
			t.Errorf("%s: the door is sent %d headers, want %d", name, len(keys.Header), len(c.header))
		}
		for header, want := range c.header {
			if got := keys.Header[header]; !slices.Equal(got, want) {
				t.Errorf("%s: the door is sent %s in another shape than wanted", name, header)
			}
		}
		if !slices.Equal(keys.Params, c.params) {
			t.Errorf("%s: the door is sent %d parameters, want %d", name, len(keys.Params), len(c.params))
		}
		if keys.Malformed {
			t.Errorf("%s: a plain key is called malformed", name)
		}
	}
}

// A key no server would give out is marked, wherever it is, so it can be refused without the server being asked.
func TestAMalformedKeyIsMarked(t *testing.T) {
	t.Parallel()

	kind := audiobookshelf.New(audiobookshelf.Options{})

	for name, r := range map[string]*plugins.Request{
		"a space in the address":       request("GET", "/api/items?token=two+words"),
		"far too long":                 request("GET", "/api/items?token="+strings.Repeat("a", 5000)),
		"a newline, percent-encoded":   request("GET", "/api/items?token=k1%0d%0aX-Injected:%20yes"),
		"a quote in the header":        request("GET", "/api/items", "Authorization", `Bearer k1"x`),
		"a comma in the header":        request("GET", "/api/items", "Authorization", "Bearer k1,k2"),
		"a percent in the cookie":      request("GET", "/library", "Cookie", "access_token=k%31"),
		"a slash":                      request("GET", "/api/items?token=a/b"),
		"an empty one beside a real":   request("GET", "/api/items?token=&token=k1"),
		"beside a good one":            request("GET", "/api/items?token=k1", "Authorization", "Bearer bad+key"),
		"a good header, a bad cookie":  request("GET", "/api/items", "Authorization", "Bearer k1", "Cookie", "access_token=bad key"),
		"letters that are not English": request("GET", "/api/items?token=cl%C3%A9"),
	} {
		if keys := kind.Keys(r); !keys.Malformed {
			t.Errorf("%s: not marked malformed", name)
		}
	}
}

// The door accepts every key Audiobookshelf gave out and refuses every other, and says whose a key is. An API key is somebody's too. Which of a
// header and the address counts is Audiobookshelf's to say. A cookie counts as well, and every key a request carries has to be accepted.
func TestAskAcceptsTheKeysAudiobookshelfGaveOut(t *testing.T) {
	t.Parallel()

	s := audiobookshelftest.New(t)
	alice, bob := s.User("alice"), s.User("bob")
	apiKey := s.APIKey("wendy")
	kind := of(t, s)

	for name, c := range map[string]struct {
		r        *plugins.Request
		accepted bool
		user     string
	}{
		"a user's key in the header":                             {request("GET", "/api/items", "Authorization", "Bearer "+alice), true, "alice"},
		"a user's key in the address":                            {request("GET", "/api/items?token="+alice), true, "alice"},
		"a user's key in the cookie":                             {request("GET", "/library", "Cookie", "access_token="+alice), true, "alice"},
		"an API key":                                             {request("GET", "/api/items", "Authorization", "Bearer "+apiKey), true, "wendy"},
		"an API key in the address":                              {request("GET", "/api/items?token="+apiKey), true, "wendy"},
		"a made-up key":                                          {request("GET", "/api/items", "Authorization", "Bearer "+junk), false, ""},
		"a made-up key in the address":                           {request("GET", "/api/items?token="+junk), false, ""},
		"a made-up key in the cookie":                            {request("GET", "/library", "Cookie", "access_token="+junk), false, ""},
		"a key whose time is up":                                 {request("GET", "/api/items", "Authorization", "Bearer "+s.Ended("alice")), false, ""},
		"a made-up key in the header, a real one in the address": {request("GET", "/api/items?token="+alice, "Authorization", "Bearer "+junk), false, ""},
		"a real key in the header, a made-up one in the address": {request("GET", "/api/items?token="+junk, "Authorization", "Bearer "+alice), true, "alice"},
		"a browser's own sign-in beside a real key":              {request("GET", "/api/items?token="+alice, "Authorization", "Basic dXNlcjpwYXNz"), true, "alice"},
		"a real key twice in the address":                        {request("GET", "/api/items?token="+alice+"&token="+alice), false, ""},
		"a real key in the header and the cookie":                {request("GET", "/api/items", "Authorization", "Bearer "+alice, "Cookie", "access_token="+alice), true, "alice"},
		"a real key in the header, a made-up cookie":             {request("GET", "/api/items", "Authorization", "Bearer "+alice, "Cookie", "access_token="+junk), false, ""},
		"a made-up key in the header, a real cookie":             {request("GET", "/api/items", "Authorization", "Bearer "+junk, "Cookie", "access_token="+alice), false, ""},
		"a real cookie beside a made-up one":                     {request("GET", "/library", "Cookie", "access_token="+alice+"; access_token="+junk), false, ""},
		"a real key beside a cookie whose time is up":            {request("GET", "/api/items", "Authorization", "Bearer "+alice, "Cookie", "access_token="+s.Ended("alice")), true, "alice"},
		"two people's keys":                                      {request("GET", "/api/items", "Authorization", "Bearer "+alice, "Cookie", "access_token="+bob), true, ""},
	} {
		answer, err := kind.Ask(t.Context(), kind.Keys(c.r))
		if err != nil || answer.Accepted != c.accepted || answer.User != c.user {
			t.Errorf("%s: accepted %v as %q (%v), want %v as %q", name, answer.Accepted, answer.User, err, c.accepted, c.user)
		}
	}

	if answer, err := kind.Ask(t.Context(), kind.MadeUp()); err != nil || answer.Accepted {
		t.Errorf("the made-up keys were accepted (%v, %v): the gate would never trust the door", answer, err)
	}
	if answer, err := kind.Ask(t.Context(), plugins.Keys{}); err != nil || answer.Accepted {
		t.Errorf("no key at all was accepted (%v, %v)", answer, err)
	}
}

// A made-up key is new each time, and shaped like one of Audiobookshelf's own: a server that only looks at the shape would take it.
func TestAMadeUpKeyLooksReal(t *testing.T) {
	t.Parallel()

	kind := audiobookshelf.New(audiobookshelf.Options{})
	first, second := kind.MadeUp(), kind.MadeUp()

	if first.Hash() == second.Hash() {
		t.Error("the same made-up key twice")
	}

	token := strings.TrimPrefix(first.Header.Get("Authorization"), "Bearer ")
	if parts := strings.Split(token, "."); len(parts) != 3 || slices.Contains(parts, "") {
		t.Errorf("a made-up key has %d parts, want the three of a real one", len(parts))
	}

	// read back as a request's, it is a key with time left and nothing wrong with it
	if keys := kind.Keys(request("GET", "/library", "Cookie", "access_token="+token)); keys.None() || keys.Malformed {
		t.Errorf("a made-up key read back: none %v, malformed %v", keys.None(), keys.Malformed)
	}
}

// The door is asked once for a header and the address together, and once more for each cookie, as a bearer token.
func TestEachCookieTakesAQuestionOfItsOwn(t *testing.T) {
	t.Parallel()

	s := audiobookshelftest.New(t)
	alice := s.User("alice")
	kind := of(t, s)

	for name, c := range map[string]struct {
		r    *plugins.Request
		want int
	}{
		"a header":                 {request("GET", "/api/items", "Authorization", "Bearer "+alice), 1},
		"a header and the address": {request("GET", "/api/items?token="+alice, "Authorization", "Bearer "+alice), 1},
		"a cookie":                 {request("GET", "/library", "Cookie", "access_token="+alice), 1},
		"a header and a cookie":    {request("GET", "/api/items", "Authorization", "Bearer "+alice, "Cookie", "access_token="+alice), 2},
		"a made-up header first":   {request("GET", "/api/items", "Authorization", "Bearer "+junk, "Cookie", "access_token="+alice), 1},
	} {
		before := len(s.Asked())
		if _, err := kind.Ask(t.Context(), kind.Keys(c.r)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		asked := s.Asked()[before:]
		if len(asked) != c.want {
			t.Errorf("%s: the server was asked %d times, want %d", name, len(asked), c.want)
		}
		for _, each := range asked {
			if each.Path != "/api/me" || each.Header.Get("Cookie") != "" || !strings.HasPrefix(each.Header.Get("Authorization"), "Bearer ") {
				t.Errorf("%s: the server was asked %s with a cookie or with no bearer token", name, each.Path)
			}
		}
	}
}

// The door is sent the key and nothing else of the listener's: not the rest of the address, not the other cookies, not the token that renews a
// key, and not what the app says of itself.
func TestTheDoorIsSentTheKeyAlone(t *testing.T) {
	t.Parallel()

	s := audiobookshelftest.New(t)
	alice := s.User("alice")
	kind := of(t, s)

	r := request("GET", "/api/items/6/play?ts=1700000000&width=400&token="+alice,
		"Authorization", "Bearer "+alice, "Cookie", "theme=dark; refresh-me=abc; refresh_token=the-renewing-token; access_token="+alice,
		"X-Refresh-Token", "the-renewing-token", "User-Agent", "AudioApp/1.14 (phone)")

	if answer, err := kind.Ask(t.Context(), kind.Keys(r)); err != nil || !answer.Accepted {
		t.Fatalf("alice's key was not accepted: %v, %v", answer, err)
	}

	for _, asked := range s.Asked() {
		for _, said := range []string{"1700000000", "width", "theme", "refresh-me", "the-renewing-token", "AudioApp", "phone"} {
			if strings.Contains(asked.Query, said) || strings.Contains(strings.Join(slices.Concat(asked.Header["Authorization"], asked.Header["Cookie"], asked.Header["User-Agent"], asked.Header["X-Refresh-Token"]), " "), said) {
				t.Errorf("the door %s was sent %q of the listener's request", asked.Path, said)
			}
		}

		if got := asked.Header.Get("Authorization"); got != "Bearer "+alice {
			t.Errorf("the door %s was sent Authorization: %q, want the key alone", asked.Path, strings.ReplaceAll(got, alice, "KEY"))
		}
	}
}

// The door is asked under the base path when the server's address names one.
func TestTheDoorIsUnderTheBasePath(t *testing.T) {
	t.Parallel()

	s := audiobookshelftest.New(t)
	alice := s.User("alice")
	kind := audiobookshelf.New(audiobookshelf.Options{Server: must(url.Parse(s.URL + "/audiobookshelf/"))})

	if answer, err := kind.Ask(t.Context(), kind.Keys(request("GET", "/api/items?token="+alice))); err != nil || !answer.Accepted || answer.User != "alice" {
		t.Fatalf("alice's key was not accepted: %v, %v", answer, err)
	}
	if asked := s.Asked(); len(asked) != 1 || asked[0].Path != "/audiobookshelf/api/me" {
		t.Errorf("the server was asked %v, want its door under the base path", asked)
	}
}

// A server that cannot be asked is an error and never an answer, whatever it is that went wrong: nothing listening, a server in trouble, a web
// page where its answer should be, or an address that sends requests on elsewhere. The error never holds the key.
func TestAServerThatCannotBeAskedIsAnError(t *testing.T) {
	t.Parallel()

	for name, breakIt := range map[string]func(s *audiobookshelftest.Server){
		"nothing listening":    func(s *audiobookshelftest.Server) { s.Close() },
		"a server in trouble":  func(s *audiobookshelftest.Server) { s.Answer(http.StatusInternalServerError, "Internal Server Error") },
		"a server starting up": func(s *audiobookshelftest.Server) { s.Answer(http.StatusServiceUnavailable, "") },
		"not found":            func(s *audiobookshelftest.Server) { s.Answer(http.StatusNotFound, "") },
		"a web page":           func(s *audiobookshelftest.Server) { s.Answer(http.StatusOK, "<html><body>Login</body></html>") },
		"sent to sign in":      func(s *audiobookshelftest.Server) { s.Answer(http.StatusTemporaryRedirect, "") },
	} {
		s := audiobookshelftest.New(t)
		key := s.User("alice")
		kind := of(t, s)
		breakIt(s)

		for _, r := range []*plugins.Request{request("GET", "/api/items?token="+key), request("GET", "/api/items", "Authorization", "Bearer "+key), request("GET", "/library", "Cookie", "access_token="+key)} {
			answer, err := kind.Ask(t.Context(), kind.Keys(r))
			if err == nil || answer.Accepted {
				t.Errorf("%s: accepted %v with no error, want an error", name, answer.Accepted)
			}
			if err != nil && strings.Contains(err.Error(), key) {
				t.Errorf("%s: the error holds the key: %s", name, strings.ReplaceAll(err.Error(), key, "KEY"))
			}
		}
	}

	// a redirect is not followed: it would carry the key to wherever it points
	elsewhere := audiobookshelftest.New(t)
	key := elsewhere.User("alice")
	s := audiobookshelftest.New(t)
	kind := audiobookshelf.New(audiobookshelf.Options{Server: must(url.Parse(s.URL)), Base: redirecting{to: elsewhere.URL}})

	if answer, err := kind.Ask(t.Context(), kind.Keys(request("GET", "/api/items?token="+key))); err == nil || answer.Accepted {
		t.Errorf("a redirect was followed: accepted %v, %v", answer.Accepted, err)
	}
	if n := len(elsewhere.Asked()); n != 0 {
		t.Errorf("the key was carried to where a redirect pointed, %d times", n)
	}
}

// redirecting answers every request with a redirect to another server.
type redirecting struct{ to string }

func (r redirecting) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasPrefix(req.URL.String(), r.to) {
		return http.DefaultTransport.RoundTrip(req)
	}

	return &http.Response{StatusCode: http.StatusFound, Status: "302 Found", Header: http.Header{"Location": {r.to + req.URL.RequestURI()}}, Body: http.NoBody, Request: req}, nil
}

// A question that is given up on is an error too, not a refusal.
func TestAQuestionGivenUpOnIsAnError(t *testing.T) {
	t.Parallel()

	s := audiobookshelftest.New(t)
	key := s.User("alice")
	kind := of(t, s)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if answer, err := kind.Ask(ctx, kind.Keys(request("GET", "/api/items?token="+key))); err == nil || answer.Accepted {
		t.Errorf("accepted %v with no error after the question was given up on", answer.Accepted)
	}
}

// Every open path is found however Audiobookshelf is known to be asked for it by an app: in any case, and under its base path or without it.
func TestOpenPathsAreFound(t *testing.T) {
	t.Parallel()

	plain := audiobookshelf.New(audiobookshelf.Options{Server: must(url.Parse("http://audiobookshelf:80"))})
	based := audiobookshelf.New(audiobookshelf.Options{Server: must(url.Parse("http://audiobookshelf:80/books/"))})

	for _, c := range []struct {
		kind         *audiobookshelf.Audiobookshelf
		method, path string
	}{
		{plain, "GET", "/"},
		{plain, "GET", "/audiobookshelf"},
		{plain, "GET", "/audiobookshelf/login"},
		{plain, "GET", "/login"},
		{plain, "GET", "/audiobookshelf/_next/static/chunks/0abc.js"},
		{plain, "GET", "/audiobookshelf/_next/static/media/font.woff2"},
		{plain, "GET", "/audiobookshelf/images/icon.svg"},
		{plain, "GET", "/audiobookshelf/manifest.webmanifest"},
		{plain, "GET", "/audiobookshelf/sw.js"},
		{plain, "GET", "/favicon.ico"},
		{plain, "GET", "/audiobookshelf/favicon.ico"},
		{plain, "GET", "/audiobookshelf/library"},
		{plain, "GET", "/audiobookshelf/library/0070/item/6679"},
		{plain, "HEAD", "/audiobookshelf/library/0070"},
		{plain, "GET", "/audiobookshelf/settings"},
		{plain, "GET", "/audiobookshelf/settings/users/1dc0"},
		{plain, "GET", "/audiobookshelf/account"},
		{plain, "GET", "/audiobookshelf/account/stats"},
		{plain, "GET", "/status"},
		{plain, "GET", "/Status"},
		{plain, "GET", "/audiobookshelf/status"},
		{plain, "POST", "/login"},
		{plain, "POST", "/audiobookshelf/login"},
		{plain, "POST", "/audiobookshelf/internal-api/login"},
		{plain, "POST", "/auth/refresh"},
		{plain, "GET", "/audiobookshelf/internal-api/refresh"},
		{plain, "POST", "/audiobookshelf/internal-api/refresh"},
		{plain, "GET", "/auth/openid"},
		{plain, "GET", "/auth/openid/callback"},
		{plain, "GET", "/auth/openid/mobile-redirect"},
		{plain, "GET", "/audiobookshelf/share/a-book"},
		{plain, "GET", "/public/share/a-book"},
		{plain, "GET", "/public/share/a-book/cover"},
		{plain, "GET", "/public/share/a-book/track/1"},
		{plain, "GET", "/public/share/a-book/download"},
		{plain, "PATCH", "/public/share/a-book/progress"},
		{plain, "GET", "/feed/a-feed"},
		{plain, "GET", "/feed/a-feed/cover"},
		{plain, "GET", "/feed/a-feed/cover.jpg"},
		{plain, "GET", "/feed/a-feed/item/6679/episode.mp3"},
		{plain, "GET", "/ping"},
		{plain, "GET", "/healthcheck"},
		{plain, "OPTIONS", "/api/items/6679/ebook"},
		{based, "GET", "/books"},
		{based, "GET", "/books/login"},
		{based, "GET", "/books/status"},
		{based, "POST", "/books/internal-api/login"},
		{based, "POST", "/login"},
	} {
		rule, listed := c.kind.Rule(request(c.method, c.path))
		if !listed || rule.Pass != plugins.Open {
			t.Errorf("%s %s: listed %v as %q; want listed as open", c.method, c.path, listed, rule.Pass)
		}
	}
}

// What an app in use asks for with no key is a bypass and never open: the book it is playing, pictures, the live connection, signing out, and a
// button of the web app, which is one only when the request says it is.
func TestBypassPathsAreFound(t *testing.T) {
	t.Parallel()

	plain := audiobookshelf.New(audiobookshelf.Options{Server: must(url.Parse("http://audiobookshelf:80"))})
	based := audiobookshelf.New(audiobookshelf.Options{Server: must(url.Parse("http://audiobookshelf:80/books"))})

	for _, c := range []struct {
		kind         *audiobookshelf.Audiobookshelf
		method, path string
		headers      []string
		bypass       bool
	}{
		{plain, "GET", "/public/session/8131/track/1", nil, true},
		{plain, "GET", "/audiobookshelf/public/session/8131/track/1", nil, true},
		{plain, "GET", "/PUBLIC/SESSION/8131/TRACK/1", nil, true},
		{plain, "HEAD", "/public/session/8131/track/1", nil, true},
		{plain, "GET", "/hls/75c7/output.m3u8", nil, true},
		{plain, "GET", "/audiobookshelf/hls/75c7/output-0.ts", nil, true},
		{plain, "GET", "/api/items/9424/cover", nil, true},
		{plain, "GET", "/audiobookshelf/api/items/9424/cover", nil, true},
		{plain, "GET", "/api/authors/ac3e/image", nil, true},
		{plain, "GET", "/socket.io/", nil, true},
		{plain, "POST", "/socket.io/", nil, true},
		{plain, "GET", "/audiobookshelf/socket.io/", nil, true},
		{plain, "POST", "/logout", nil, true},
		{plain, "POST", "/audiobookshelf/internal-api/logout", nil, true},
		{plain, "POST", "/audiobookshelf/library/0070/item/6679", []string{"Next-Action", "40aa"}, true},
		{plain, "POST", "/audiobookshelf/library", []string{"Next-Action", "40aa"}, true},
		{plain, "POST", "/audiobookshelf/account", []string{"Next-Action", "40aa"}, true},
		{plain, "POST", "/audiobookshelf/settings/users", []string{"Next-Action", "40aa"}, true},
		{based, "GET", "/books/api/items/9424/cover", nil, true},
		{based, "GET", "/books/socket.io/", nil, true},
		{plain, "POST", "/audiobookshelf/library/0070/item/6679", nil, false},
		{plain, "POST", "/audiobookshelf/account", nil, false},
		{plain, "POST", "/audiobookshelf/login", []string{"Next-Action", "40aa"}, false},
		{plain, "POST", "/public/session/8131/track/1", nil, false},
		{plain, "POST", "/api/items/9424/cover", nil, false},
		{plain, "PATCH", "/api/items/9424/cover", nil, false},
		{plain, "DELETE", "/api/items/9424/cover", nil, false},
		{plain, "DELETE", "/socket.io/", nil, false},
		{plain, "GET", "/SOCKET.IO/", nil, false},
		{plain, "GET", "/socket.io", nil, false},
		{plain, "GET", "/socket.io/more", nil, false},
		{plain, "GET", "/socket.io//", nil, false},
		{plain, "GET", "/api/items/9424/cover/", nil, false},
		{plain, "GET", "/hls/75c7/more/output-0.ts", nil, false},
		{plain, "GET", "/hls/75c7", nil, false},
		{plain, "GET", "/public/session/8131/track", nil, false},
		{plain, "GET", "/public/session/8131", nil, false},
	} {
		rule, listed := c.kind.Rule(request(c.method, c.path, c.headers...))
		if (listed && rule.Pass == plugins.Bypass) != c.bypass {
			t.Errorf("%s %s: listed %v as %q; want bypass %v", c.method, c.path, listed, rule.Pass, c.bypass)
		}
	}
}

// Strict, the paths a setup can do without are not listed, so they need a key. What nobody can sign in without stays as it was.
func TestStrictLeavesOutWhatASetupCanDoWithout(t *testing.T) {
	t.Parallel()

	at := must(url.Parse("http://audiobookshelf:80"))
	loose, strict := audiobookshelf.New(audiobookshelf.Options{Server: at}), audiobookshelf.New(audiobookshelf.Options{Server: at, Strict: true})

	for _, c := range []struct {
		method, path string
		optional     bool
	}{
		{"GET", "/auth/openid", true},
		{"GET", "/auth/openid/callback", true},
		{"GET", "/auth/openid/mobile-redirect", true},
		{"GET", "/audiobookshelf/share/a-book", true},
		{"GET", "/public/share/a-book", true},
		{"GET", "/public/share/a-book/track/1", true},
		{"PATCH", "/public/share/a-book/progress", true},
		{"GET", "/feed/a-feed", true},
		{"GET", "/feed/a-feed/cover", true},
		{"GET", "/feed/a-feed/item/6679/episode.mp3", true},
		{"GET", "/ping", true},
		{"GET", "/healthcheck", true},
		{"OPTIONS", "/api/items/6679/ebook", true},
		{"GET", "/", false},
		{"GET", "/audiobookshelf/login", false},
		{"GET", "/audiobookshelf/_next/static/chunks/0abc.js", false},
		{"GET", "/audiobookshelf/library/0070", false},
		{"GET", "/status", false},
		{"POST", "/login", false},
		{"POST", "/audiobookshelf/internal-api/login", false},
		{"POST", "/auth/refresh", false},
		{"GET", "/audiobookshelf/internal-api/refresh", false},
		{"GET", "/api/items/9424/cover", false},
		{"GET", "/public/session/8131/track/1", false},
		{"GET", "/hls/75c7/output-0.ts", false},
		{"GET", "/socket.io/", false},
	} {
		if _, listed := loose.Rule(request(c.method, c.path)); !listed {
			t.Errorf("not strict: %s %s is not listed", c.method, c.path)
		}
		if _, listed := strict.Rule(request(c.method, c.path)); listed == c.optional {
			t.Errorf("strict: %s %s listed %v, want %v", c.method, c.path, listed, !c.optional)
		}
	}

	for _, r := range strict.Rules() {
		if r.Optional {
			t.Errorf("strict still holds the optional %s", r.Path)
		}
	}
}

// Nothing is listed that should need a key: the rest of the API, the web app's own way to the API, setting the server up, an open path asked for
// with another method, and an open path written any way but the plain one.
func TestNothingElseIsListed(t *testing.T) {
	t.Parallel()

	plain := audiobookshelf.New(audiobookshelf.Options{Server: must(url.Parse("http://audiobookshelf:80"))})
	based := audiobookshelf.New(audiobookshelf.Options{Server: must(url.Parse("http://audiobookshelf:80/books"))})

	for _, c := range []struct {
		kind         *audiobookshelf.Audiobookshelf
		method, path string
	}{
		{plain, "GET", "/api/me"},
		{plain, "GET", "/api/items/9424"},
		{plain, "GET", "/api/items/9424/download"},
		{plain, "GET", "/api/items/9424/file/536551"},
		{plain, "GET", "/api/items/9424/ebook"},
		{plain, "GET", "/api/libraries"},
		{plain, "GET", "/api/users"},
		{plain, "POST", "/api/authorize"},
		{plain, "POST", "/api/items/9424/play"},
		{plain, "GET", "/audiobookshelf/api/libraries"},
		{plain, "GET", "/audiobookshelf/internal-api/items/9424/download"},
		{plain, "GET", "/audiobookshelf/internal-api/items/9424/file/1/media"},
		{plain, "GET", "/audiobookshelf/internal-api/backups/1/download"},
		{plain, "POST", "/audiobookshelf/internal-api/items/upload"},
		{plain, "POST", "/audiobookshelf/internal-api/set-theme"},
		{plain, "GET", "/audiobookshelf/internal-api/login"},
		{plain, "GET", "/audiobookshelf/internal-api/logout"},
		{plain, "POST", "/init"},
		{plain, "GET", "/auth/openid/config"},
		{plain, "GET", "/auth/refresh"},
		{plain, "GET", "/logout"},
		{plain, "POST", "/status"},
		{plain, "POST", "/ping"},
		{plain, "DELETE", "/audiobookshelf/library/0070"},
		{plain, "PATCH", "/audiobookshelf/library/0070"},
		{plain, "POST", "/audiobookshelf/share/a-book"},
		{plain, "POST", "/public/share/a-book/progress"},
		{plain, "GET", "/public/share"},
		{plain, "GET", "/public/share/a-book/track"},
		{plain, "GET", "/public/anything/else"},
		{plain, "GET", "/feed"},
		{plain, "GET", "/feed/a-feed/item"},
		{plain, "GET", "/audiobookshelf/item/6679"},
		{plain, "GET", "/audiobookshelf/config"},
		{plain, "GET", "/audiobookshelf/nothing/here"},
		{plain, "GET", "/audiobookshelf/_next/static"},
		{plain, "GET", "/audiobookshelf/_next/image"},
		{plain, "GET", "/audiobookshelf/_next/data/x.json"},
		{plain, "", "/audiobookshelf/login"},
		{plain, "GET", ""},
		{plain, "GET", "/audiobookshelf/"},
		{plain, "GET", "/audiobookshelf/login/"},
		{plain, "GET", "/AUDIOBOOKSHELF/login"},
		{plain, "GET", "/audiobookshelf/audiobookshelf/login"},
		{plain, "GET", "/audiobookshelfx/login"},
		{plain, "GET", "/audiobookshelflogin"},
		{plain, "GET", "/books/login"},
		{plain, "GET", "/audiobookshelf/library/../api/me"},
		{plain, "GET", "/audiobookshelf/library/./../api/me"},
		{plain, "GET", "/audiobookshelf/library/%2e%2e/api/me"},
		{plain, "GET", "/audiobookshelf/library/..%2fapi/me"},
		{plain, "GET", "/audiobookshelf/library//0070"},
		{plain, "GET", "//login"},
		{plain, "GET", `/audiobookshelf/library\..\api\me`},
		{plain, "GET", "/audiobookshelf/library/0070;/../../api/me"},
		{plain, "GET", "/%6cogin"},
		{plain, "GET", "/statusx"},
		{plain, "GET", "/status/more"},
		{plain, "GET", "/api/items/9424/cover/../../../me"},
		{plain, "GET", "/api//items/9424/cover"},
		{plain, "GET", "/api/items/9424/cover.json"},
		{plain, "GET", "/public/session/8131/track/1/.."},
		{based, "GET", "/audiobookshelf/login"},
		{based, "GET", "/books/books/login"},
		{based, "GET", "/bookslogin"},
		{based, "GET", "/BOOKS/login"},
	} {
		if rule, listed := c.kind.Rule(request(c.method, c.path)); listed {
			t.Errorf("%s %q is listed as %q, want it to need a key like any other path", c.method, c.path, rule.Pass)
		}
	}
}

// A rule is opened or closed by its name: opened, one --strict would close stays, and closed, one is left out whatever it is.
func TestARuleIsOpenedOrClosedByName(t *testing.T) {
	t.Parallel()

	at := must(url.Parse("http://audiobookshelf:80"))
	kind := audiobookshelf.New(audiobookshelf.Options{Server: at, Strict: true, Open: []string{"ping", "feed"}, Close: []string{"pictures", "buttons", "live", "sign-out"}})

	for _, c := range []struct {
		method, path string
		headers      []string
		listed       bool
	}{
		{"GET", "/ping", nil, true},
		{"GET", "/healthcheck", nil, true},
		{"GET", "/feed/a-feed", nil, true},
		{"GET", "/feed/a-feed/item/6679/episode.mp3", nil, true},
		{"GET", "/public/share/a-book", nil, false},
		{"GET", "/auth/openid", nil, false},
		{"OPTIONS", "/api/items/6679/ebook", nil, false},
		{"POST", "/login", nil, true},
		{"GET", "/audiobookshelf/library/0070", nil, true},
		{"POST", "/auth/refresh", nil, true},
		{"GET", "/status", nil, true},
		{"GET", "/public/session/8131/track/1", nil, true},
		{"GET", "/hls/75c7/output-0.ts", nil, true},
		{"GET", "/api/items/9424/cover", nil, false},
		{"GET", "/api/authors/ac3e/image", nil, false},
		{"POST", "/audiobookshelf/library/0070", []string{"Next-Action", "40aa"}, false},
		{"GET", "/socket.io/", nil, false},
		{"POST", "/logout", nil, false},
		{"POST", "/audiobookshelf/internal-api/logout", nil, false},
	} {
		if _, listed := kind.Rule(request(c.method, c.path, c.headers...)); listed != c.listed {
			t.Errorf("%s %s: listed %v, want %v", c.method, c.path, listed, c.listed)
		}
	}
}

// No template is listed twice, each has a reason, and none is both open and not.
func TestThePathsListIsSound(t *testing.T) {
	t.Parallel()

	name := regexp.MustCompile(`^[a-z]+(-[a-z]+)*$`)
	seen, whys, names := map[string]bool{}, map[string]string{}, map[string]string{}
	for _, p := range audiobookshelf.New(audiobookshelf.Options{}).Rules() {
		at := strings.Join(p.Methods, ",") + " " + strings.ToLower(p.Path)
		if seen[at] {
			t.Errorf("%s is listed twice", at)
		}
		seen[at] = true

		if p.Why == "" || !strings.HasSuffix(p.Why, ".") {
			t.Errorf("%s has no reason that reads as a sentence: %q", at, p.Why)
		}

		// one name for each reason, written the way a setting takes it
		if !name.MatchString(p.Name) {
			t.Errorf("%s is named %q, want lower case words joined by dashes", at, p.Name)
		}
		if why, named := whys[p.Name]; named && why != p.Why {
			t.Errorf("the name %q is given to two reasons", p.Name)
		}
		if other, said := names[p.Why]; said && other != p.Name {
			t.Errorf("one reason goes by two names, %q and %q", other, p.Name)
		}
		whys[p.Name], names[p.Why] = p.Why, p.Name
		if len(p.Methods) == 0 {
			t.Errorf("%s is listed for every method: say which", at)
		}
	}
}
