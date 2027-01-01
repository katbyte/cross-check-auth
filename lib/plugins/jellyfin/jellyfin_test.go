package jellyfin_test

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/katbyte/cross-check-auth/lib/plugins"
	"github.com/katbyte/cross-check-auth/lib/plugins/jellyfin"
	"github.com/katbyte/cross-check-auth/lib/plugins/jellyfin/jellyfintest"
)

// junk is a key shaped like a real one that no server gave out.
const junk = "0123456789abcdef0123456789abcdef"

// of is the Jellyfin plug-in pointed at the stand-in.
func of(t *testing.T, s *jellyfintest.Server) *jellyfin.Jellyfin {
	t.Helper()

	return jellyfin.New(jellyfin.Options{Server: must(url.Parse(s.URL))})
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
}

// request is a viewer's request for an address, with these headers as name, value pairs.
func request(method, address string, headers ...string) *plugins.Request {
	r := &plugins.Request{Method: method, Header: http.Header{}}
	r.Path, r.Query, _ = strings.Cut(address, "?")

	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}

	return r
}

// A key is found in every place Jellyfin reads one from, the older ones included, and nowhere else: the Token of a sign-in header, read the way
// Jellyfin reads it, the two token headers, and ApiKey and api_key in the address, their names in any case. What the doors are sent holds each key
// and nothing else.
func TestKeysAreFoundWhereJellyfinReadsThem(t *testing.T) {
	t.Parallel()

	kind := jellyfin.New(jellyfin.Options{})

	for name, c := range map[string]struct {
		r      *plugins.Request
		found  []string
		header http.Header
		params []plugins.Param
	}{
		"nothing":                            {r: request("GET", "/Items")},
		"the sign-in header":                 {r: request("GET", "/Items", "Authorization", `MediaBrowser Client="Jellyfin Web", Device="Sam's laptop, the new one", DeviceId="d1", Version="12.4", Token="k1"`), found: []string{"header Authorization"}, header: http.Header{"Authorization": {`MediaBrowser Token="k1"`}}},
		"its scheme in lower case":           {r: request("GET", "/Items", "Authorization", `mediabrowser Token="k1"`), found: []string{"header Authorization"}, header: http.Header{"Authorization": {`mediabrowser Token="k1"`}}},
		"no quotes":                          {r: request("GET", "/Items", "Authorization", `MediaBrowser Client=a,Token=k1,Device=b`), found: []string{"header Authorization"}, header: http.Header{"Authorization": {`MediaBrowser Token="k1"`}}},
		"a quote left open":                  {r: request("GET", "/Items", "Authorization", `MediaBrowser Token="k1`), found: []string{"header Authorization"}, header: http.Header{"Authorization": {`MediaBrowser Token="k1"`}}},
		"percent-encoded":                    {r: request("GET", "/Items", "Authorization", `MediaBrowser Token="k%31"`), found: []string{"header Authorization"}, header: http.Header{"Authorization": {`MediaBrowser Token="k1"`}}},
		"the last of two tokens":             {r: request("GET", "/Items", "Authorization", `MediaBrowser Token="k1", Token="k2"`), found: []string{"header Authorization"}, header: http.Header{"Authorization": {`MediaBrowser Token="k2"`}}},
		"a token inside another value":       {r: request("GET", "/Items", "Authorization", `MediaBrowser Client="a, Token=k1"`)},
		"token in lower case":                {r: request("GET", "/Items", "Authorization", `MediaBrowser token="k1"`)},
		"no token":                           {r: request("GET", "/Items", "Authorization", `MediaBrowser Client="a", Device="b", DeviceId="d1"`)},
		"no scheme":                          {r: request("GET", "/Items", "Authorization", `Token="k1"`)},
		"a browser's own sign-in":            {r: request("GET", "/Items", "Authorization", "Basic dXNlcjpwYXNz")},
		"a bearer token":                     {r: request("GET", "/Items", "Authorization", "Bearer k1")},
		"ApiKey in the address":              {r: request("GET", "/Items?Limit=1&ApiKey=k1"), found: []string{"address apikey"}, params: []plugins.Param{{Name: "apikey", Value: "k1"}}},
		"ApiKey in lower case":               {r: request("GET", "/Items?apikey=k1"), found: []string{"address apikey"}, params: []plugins.Param{{Name: "apikey", Value: "k1"}}},
		"ApiKey percent-encoded":             {r: request("GET", "/Items?Api%4bey=k%31"), found: []string{"address apikey"}, params: []plugins.Param{{Name: "apikey", Value: "k1"}}},
		"the older sign-in header":           {r: request("GET", "/Items", "X-Emby-Authorization", `Emby Client="a", Token="k1"`), found: []string{"header X-Emby-Authorization"}, header: http.Header{"X-Emby-Authorization": {`Emby Token="k1"`}}},
		"the older token header":             {r: request("GET", "/Items", "X-Emby-Token", "k1"), found: []string{"header X-Emby-Token"}, header: http.Header{"X-Emby-Token": {"k1"}}},
		"the oldest token header":            {r: request("GET", "/Items", "X-MediaBrowser-Token", "k1"), found: []string{"header X-Mediabrowser-Token"}, header: http.Header{"X-Mediabrowser-Token": {"k1"}}},
		"the older api_key":                  {r: request("GET", "/Items?api_key=k1"), found: []string{"address api_key"}, params: []plugins.Param{{Name: "api_key", Value: "k1"}}},
		"Emby's X-Emby-Token in the address": {r: request("GET", "/Items?X-Emby-Token=k1")},
		"an empty key":                       {r: request("GET", "/Items?ApiKey=", "X-Emby-Token", "")},
		"a cookie":                           {r: request("GET", "/Items", "Cookie", "ApiKey=k1")},
		"two at once":                        {r: request("GET", "/Items?ApiKey=k2", "Authorization", `MediaBrowser Token="k1"`), found: []string{"header Authorization", "address apikey"}, header: http.Header{"Authorization": {`MediaBrowser Token="k1"`}}, params: []plugins.Param{{Name: "apikey", Value: "k2"}}},
		"one place twice":                    {r: request("GET", "/Items?ApiKey=k1&ApiKey=k2"), found: []string{"address apikey", "address apikey"}, params: []plugins.Param{{Name: "apikey", Value: "k1"}, {Name: "apikey", Value: "k2"}}},
	} {
		keys := kind.Keys(c.r)

		if !slices.Equal(keys.Found, c.found) {
			t.Errorf("%s: found in %q, want %q", name, keys.Found, c.found)
		}
		if keys.None() != (len(c.found) == 0) {
			t.Errorf("%s: None() = %v with %d found", name, keys.None(), len(c.found))
		}
		if len(keys.Header) != len(c.header) {
			t.Errorf("%s: the doors are sent the headers %v, want %v", name, keys.Header, c.header)
		}
		for header, want := range c.header {
			if got := keys.Header[header]; !slices.Equal(got, want) {
				t.Errorf("%s: the doors are sent %s: %q, want %q", name, header, got, want)
			}
		}
		if !slices.Equal(keys.Params, c.params) {
			t.Errorf("%s: the doors are sent the parameters %v, want %v", name, keys.Params, c.params)
		}
		if keys.Malformed {
			t.Errorf("%s: a plain key is called malformed", name)
		}
	}
}

// A key no server would give out is marked, wherever it is, so it can be refused without the server being asked.
func TestAMalformedKeyIsMarked(t *testing.T) {
	t.Parallel()

	kind := jellyfin.New(jellyfin.Options{})

	for name, r := range map[string]*plugins.Request{
		"a space in the address":     request("GET", "/Items?ApiKey=two+words"),
		"far too long":               request("GET", "/Items?ApiKey="+strings.Repeat("a", 500)),
		"a space in the header":      request("GET", "/Items", "Authorization", `MediaBrowser Token=" k1 "`),
		"a newline, percent-encoded": request("GET", "/Items?ApiKey=k1%0d%0aX-Injected:%20yes"),
		"a newline in the header":    request("GET", "/Items", "Authorization", `MediaBrowser Token="k1%0d%0aX-Injected:%20yes"`),
		"a quote, percent-encoded":   request("GET", "/Items", "Authorization", `MediaBrowser Token="k1%22, Client=%22x"`),
		"encoded twice":              request("GET", "/Items", "Authorization", `MediaBrowser Token="k%2531"`),
		"an escape that is not one":  request("GET", "/Items", "Authorization", `MediaBrowser Token="k1%zz"`),
		"beside a good one":          request("GET", "/Items?ApiKey=k1", "X-Emby-Token", "bad key"),
	} {
		if keys := kind.Keys(r); !keys.Malformed {
			t.Errorf("%s: not marked malformed", name)
		}
	}
}

// The doors accept every key Jellyfin gave out and refuse every other, and say whose a user's key is. An API key is nobody's. Which of two keys
// counts is Jellyfin's to say, and so is whether a key in one of the older places counts at all.
func TestAskAcceptsTheKeysJellyfinGaveOut(t *testing.T) {
	t.Parallel()

	s := jellyfintest.New(t)
	alice := s.User("alice")
	apiKey := s.APIKey()
	kind := of(t, s)

	for name, c := range map[string]struct {
		r        *plugins.Request
		accepted bool
		user     string
	}{
		"a user's key in the address": {request("GET", "/Items?ApiKey="+alice), true, "alice"},
		"a user's key in the header":  {request("GET", "/Items", "Authorization", `MediaBrowser Client="a", DeviceId="d1", Token="`+alice+`"`), true, "alice"},
		"an API key":                  {request("GET", "/Items?ApiKey="+apiKey), true, ""},
		"an API key in the header":    {request("GET", "/Items", "Authorization", `MediaBrowser Token="`+apiKey+`"`), true, ""},
		"a made-up key":               {request("GET", "/Items?ApiKey="+junk), false, ""},
		"a made-up key in the header, a real one in the address": {request("GET", "/Items?ApiKey="+alice, "Authorization", `MediaBrowser Token="`+junk+`"`), false, ""},
		"a real key in the header, a made-up one in the address": {request("GET", "/Items?ApiKey="+junk, "Authorization", `MediaBrowser Token="`+alice+`"`), true, "alice"},
		"a browser's own sign-in beside a real key":              {request("GET", "/Items?ApiKey="+alice, "Authorization", "Basic dXNlcjpwYXNz"), true, "alice"},
		"a real key twice in the address":                        {request("GET", "/Items?ApiKey="+alice+"&ApiKey="+alice), false, ""},
		"a real key in the older address place":                  {request("GET", "/Items?api_key="+alice), false, ""},
		"a real key in the older header":                         {request("GET", "/Items", "X-Emby-Token", alice), false, ""},
		"a real key under the older scheme":                      {request("GET", "/Items", "Authorization", `Emby Token="`+alice+`"`), false, ""},
	} {
		answer, err := kind.Ask(t.Context(), kind.Keys(c.r))
		if err != nil || answer.Accepted != c.accepted || answer.User != c.user {
			t.Errorf("%s: accepted %v as %q (%v), want %v as %q", name, answer.Accepted, answer.User, err, c.accepted, c.user)
		}
	}

	if answer, err := kind.Ask(t.Context(), kind.MadeUp()); err != nil || answer.Accepted {
		t.Errorf("the made-up keys were accepted (%v, %v): the gate would never trust the doors", answer, err)
	}
}

// A server set to read the older places has a key in one of them accepted, since it is the server that is asked.
func TestTheOlderPlacesCountWhenTheServerSaysSo(t *testing.T) {
	t.Parallel()

	s := jellyfintest.New(t)
	s.OldPlaces()
	alice := s.User("alice")
	kind := of(t, s)

	for name, c := range map[string]struct {
		r        *plugins.Request
		accepted bool
	}{
		"api_key in the address":                         {request("GET", "/Items?api_key="+alice), true},
		"the older token header":                         {request("GET", "/Items", "X-Emby-Token", alice), true},
		"the oldest token header":                        {request("GET", "/Items", "X-MediaBrowser-Token", alice), true},
		"the older sign-in header":                       {request("GET", "/Items", "X-Emby-Authorization", `MediaBrowser Token="`+alice+`"`), true},
		"the older scheme":                               {request("GET", "/Items", "Authorization", `Emby Token="`+alice+`"`), true},
		"a made-up header over a real api_key":           {request("GET", "/Items?api_key="+alice, "X-Emby-Token", junk), false},
		"a made-up ApiKey over a real api_key":           {request("GET", "/Items?ApiKey="+junk+"&api_key="+alice), false},
		"a real header over a made-up api_key":           {request("GET", "/Items?api_key="+junk, "X-Emby-Token", alice), true},
		"a made-up sign-in header over a real token one": {request("GET", "/Items", "Authorization", `MediaBrowser Token="`+junk+`"`, "X-Emby-Token", alice), false},
	} {
		answer, err := kind.Ask(t.Context(), kind.Keys(c.r))
		if err != nil || answer.Accepted != c.accepted {
			t.Errorf("%s: accepted %v (%v), want %v", name, answer.Accepted, err, c.accepted)
		}
	}
}

// A user's key is settled by one question, and only a key that is nobody's takes the second.
func TestAUsersKeyTakesOneQuestion(t *testing.T) {
	t.Parallel()

	s := jellyfintest.New(t)
	alice := s.User("alice")
	apiKey := s.APIKey()
	kind := of(t, s)

	for name, c := range map[string]struct {
		key  string
		want []string
	}{
		"a user's key":  {alice, []string{"/Users/Me"}},
		"a made-up key": {junk, []string{"/Users/Me"}},
		"an API key":    {apiKey, []string{"/Users/Me", "/System/Info"}},
	} {
		before := len(s.Asked())
		if _, err := kind.Ask(t.Context(), kind.Keys(request("GET", "/Items?ApiKey="+c.key))); err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		asked := s.Asked()[before:]
		got := make([]string, 0, len(asked))
		for _, each := range asked {
			got = append(got, each.Path)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: the server was asked %v, want %v", name, got, c.want)
		}
	}
}

// The doors are sent the key and nothing else of the viewer's: Jellyfin rewrites its record of a device from whatever a request with its key
// says, so the app's name, the device's and its id never go.
func TestTheDoorsAreSentTheKeyAlone(t *testing.T) {
	t.Parallel()

	s := jellyfintest.New(t)
	alice := s.User("alice")
	kind := of(t, s)

	r := request("GET", "/Videos/6/stream.mkv?DeviceId=alices-phone&MediaSourceId=abc&PlaySessionId=xyz&ApiKey="+alice,
		"Authorization", `MediaBrowser UserId="u1", Client="Jellyfin Android", Device="Pixel", DeviceId="alices-phone", Version="2.6.2", Token="`+alice+`"`,
		"Cookie", "session=abc", "User-Agent", "Jellyfin-Android/2.6.2")

	if answer, err := kind.Ask(t.Context(), kind.Keys(r)); err != nil || !answer.Accepted {
		t.Fatalf("alice's key was not accepted: %v, %v", answer, err)
	}

	for _, asked := range s.Asked() {
		for _, said := range []string{"Pixel", "Jellyfin Android", "alices-phone", "2.6.2", "u1", "MediaSourceId", "PlaySessionId", "session=abc"} {
			if strings.Contains(asked.Query, said) || strings.Contains(strings.Join(slices.Concat(asked.Header["Authorization"], asked.Header["Cookie"], asked.Header["User-Agent"]), " "), said) {
				t.Errorf("the door %s was sent %q of the viewer's request", asked.Path, said)
			}
		}

		if got := asked.Header.Get("Authorization"); got != `MediaBrowser Token="`+alice+`"` {
			t.Errorf("the door %s was sent Authorization: %q, want the key alone", asked.Path, strings.ReplaceAll(got, alice, "KEY"))
		}
	}
}

// A server that cannot be asked is an error and never an answer, whatever it is that went wrong: nothing listening, a server in trouble, a web
// page where its answer should be, or an address that sends requests on elsewhere. The error never holds the key.
func TestAServerThatCannotBeAskedIsAnError(t *testing.T) {
	t.Parallel()

	for name, breakIt := range map[string]func(s *jellyfintest.Server){
		"nothing listening":    func(s *jellyfintest.Server) { s.Close() },
		"a server in trouble":  func(s *jellyfintest.Server) { s.Answer(http.StatusInternalServerError, "Error processing request.") },
		"a server starting up": func(s *jellyfintest.Server) { s.Answer(http.StatusServiceUnavailable, "") },
		"not found":            func(s *jellyfintest.Server) { s.Answer(http.StatusNotFound, "") },
		"a web page":           func(s *jellyfintest.Server) { s.Answer(http.StatusOK, "<html><body>Sign in</body></html>") },
	} {
		s := jellyfintest.New(t)
		key := s.User("alice")
		kind := of(t, s)
		breakIt(s)

		for _, r := range []*plugins.Request{request("GET", "/Items?ApiKey="+key), request("GET", "/Items", "Authorization", `MediaBrowser Token="`+key+`"`), request("GET", "/Items", "X-Emby-Token", key)} {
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
	elsewhere := jellyfintest.New(t)
	key := elsewhere.User("alice")
	s := jellyfintest.New(t)
	kind := jellyfin.New(jellyfin.Options{Server: must(url.Parse(s.URL)), Base: redirecting{to: elsewhere.URL}})

	if answer, err := kind.Ask(t.Context(), kind.Keys(request("GET", "/Items?ApiKey="+key))); err == nil || answer.Accepted {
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

	s := jellyfintest.New(t)
	key := s.User("alice")
	kind := of(t, s)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if answer, err := kind.Ask(ctx, kind.Keys(request("GET", "/Items?ApiKey="+key))); err == nil || answer.Accepted {
		t.Errorf("accepted %v with no error after the question was given up on", answer.Accepted)
	}
}

// Every open path is found however Jellyfin is known to be asked for it by an app: in any case, and under the base path the server is set up
// with or without it.
func TestOpenPathsAreFound(t *testing.T) {
	t.Parallel()

	plain := jellyfin.New(jellyfin.Options{Server: must(url.Parse("http://jellyfin:8096"))})
	based := jellyfin.New(jellyfin.Options{Server: must(url.Parse("http://jellyfin:8096/Media/"))})

	for _, c := range []struct {
		kind         *jellyfin.Jellyfin
		method, path string
	}{
		{plain, "GET", "/"},
		{plain, "GET", "/web/index.html"},
		{plain, "GET", "/web/main.jellyfin.bundle.js"},
		{based, "GET", "/media"},
		{based, "GET", "/MEDIA/web/index.html"},
		{plain, "GET", "/System/Info/Public"},
		{plain, "GET", "/system/ping"},
		{plain, "POST", "/System/Ping"},
		{plain, "GET", "/Users/Public"},
		{plain, "GET", "/Branding/Configuration"},
		{plain, "GET", "/Branding/Css.css"},
		{plain, "GET", "/Branding/Splashscreen"},
		{plain, "GET", "/QuickConnect/Enabled"},
		{plain, "POST", "/QuickConnect/Initiate"},
		{plain, "GET", "/QuickConnect/Connect"},
		{plain, "POST", "/Users/AuthenticateByName"},
		{plain, "POST", "/users/authenticatebyname"},
		{plain, "POST", "/Users/AuthenticateWithQuickConnect"},
		{plain, "POST", "/Users/ForgotPassword"},
		{plain, "POST", "/Users/ForgotPassword/Pin"},
		{plain, "GET", "/health"},
		{plain, "OPTIONS", "/Items/714a/PlaybackInfo"},
	} {
		rule, listed := c.kind.Rule(request(c.method, c.path))
		if !listed || rule.Pass != plugins.Open {
			t.Errorf("%s %s: listed %v as %q; want listed as open", c.method, c.path, listed, rule.Pass)
		}
	}
}

// A plug-in's settings page is a bypass, for fetching only, and the list of them is not listed at all: neither is one of the web app's files.
func TestBypassPathsAreFound(t *testing.T) {
	t.Parallel()

	plain := jellyfin.New(jellyfin.Options{Server: must(url.Parse("http://jellyfin:8096"))})
	based := jellyfin.New(jellyfin.Options{Server: must(url.Parse("http://jellyfin:8096/media"))})

	for _, c := range []struct {
		kind         *jellyfin.Jellyfin
		method, path string
		bypass       bool
	}{
		{plain, "GET", "/web/ConfigurationPage", true},
		{plain, "HEAD", "/WEB/configurationpage", true},
		{based, "GET", "/media/web/ConfigurationPage", true},
		{plain, "POST", "/web/ConfigurationPage", false},
		{plain, "GET", "/web/ConfigurationPages", false},
		{based, "GET", "/media/web/configurationpages", false},
	} {
		rule, listed := c.kind.Rule(request(c.method, c.path))
		if listed != c.bypass || (rule.Pass == plugins.Bypass) != c.bypass {
			t.Errorf("%s %s: listed %v as %q; want bypass %v and never open", c.method, c.path, listed, rule.Pass, c.bypass)
		}
	}
}

// Strict, the paths a setup can do without are not listed, so they need a key. What nobody can sign in without stays as it was.
func TestStrictLeavesOutWhatASetupCanDoWithout(t *testing.T) {
	t.Parallel()

	at := must(url.Parse("http://jellyfin:8096"))
	loose, strict := jellyfin.New(jellyfin.Options{Server: at}), jellyfin.New(jellyfin.Options{Server: at, Strict: true})

	for _, c := range []struct {
		method, path string
		optional     bool
	}{
		{"POST", "/Users/ForgotPassword", true},
		{"POST", "/Users/ForgotPassword/Pin", true},
		{"POST", "/QuickConnect/Initiate", true},
		{"GET", "/QuickConnect/Connect", true},
		{"POST", "/Users/AuthenticateWithQuickConnect", true},
		{"GET", "/System/Ping", true},
		{"POST", "/System/Ping", true},
		{"GET", "/health", true},
		{"OPTIONS", "/Items/714a/PlaybackInfo", true},
		{"POST", "/Users/AuthenticateByName", false},
		{"GET", "/web/index.html", false},
		{"GET", "/System/Info/Public", false},
		{"GET", "/Users/Public", false},
		{"GET", "/Branding/Splashscreen", false},
		{"GET", "/QuickConnect/Enabled", false},
		{"GET", "/web/ConfigurationPage", false},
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

// Nothing is listed that should need a key: the rest of the API, an open path asked for with another method, and above all an open path written
// any way but the plain one, since Jellyfin reads several spellings of a path as the same place and some of them lead out of it.
func TestNothingElseIsListed(t *testing.T) {
	t.Parallel()

	plain := jellyfin.New(jellyfin.Options{Server: must(url.Parse("http://jellyfin:8096"))})
	based := jellyfin.New(jellyfin.Options{Server: must(url.Parse("http://jellyfin:8096/media"))})

	for _, c := range []struct {
		kind         *jellyfin.Jellyfin
		method, path string
	}{
		{plain, "GET", "/Items"},
		{plain, "GET", "/Users/Me"},
		{plain, "GET", "/System/Info"},
		{plain, "GET", "/Videos/714a/master.m3u8"},
		{plain, "GET", "/Videos/714a/stream"},
		{plain, "GET", "/Videos/714a/stream.mkv"},
		{plain, "GET", "/Audio/714a/stream.mp3"},
		{plain, "GET", "/Videos/714a/714a/Subtitles/0/Stream.srt"},
		{based, "GET", "/media/Videos/714a/stream"},
		{plain, "GET", "/Items/714a/Images/Primary"},
		{plain, "GET", "/Items/714a/Download"},
		{plain, "GET", "/Users/AuthenticateByName"},
		{plain, "POST", "/QuickConnect/Authorize"},
		{plain, "DELETE", "/web/index.html"},
		{plain, "POST", "/web/index.html"},
		{plain, "POST", "/System/Info/Public"},
		{plain, "GET", "/System/Info/Public/more"},
		{plain, "", "/web/index.html"},
		{plain, "GET", ""},
		{plain, "GET", "/web"},
		{plain, "GET", "/web/"},
		{plain, "GET", "/web/../Items"},
		{plain, "GET", "/web/./../Items"},
		{plain, "GET", "/web/%2e%2e/Items"},
		{plain, "GET", "/web/..%2fItems"},
		{plain, "GET", "/web//index.html"},
		{plain, "GET", "//web/index.html"},
		{plain, "GET", `/web\..\Items`},
		{plain, "GET", "/web/index.html;/../../Items"},
		{plain, "GET", "/%77eb/index.html"},
		{plain, "GET", "/emby/web/index.html"},
		{plain, "GET", "/media/web/index.html"},
		{plain, "GET", "/healthy"},
		{based, "GET", "/media/media/web/index.html"},
		{based, "GET", "/mediaweb/index.html"},
		{based, "GET", "/mediafoo"},
	} {
		if rule, listed := c.kind.Rule(request(c.method, c.path)); listed {
			t.Errorf("%s %q is listed as %q, want it to need a key like any other path", c.method, c.path, rule.Pass)
		}
	}
}

// A rule is opened or closed by its name: opened, one --strict would close stays, and closed, one is left out whatever it is.
func TestARuleIsOpenedOrClosedByName(t *testing.T) {
	t.Parallel()

	at := must(url.Parse("http://jellyfin:8096"))
	kind := jellyfin.New(jellyfin.Options{Server: at, Strict: true, Open: []string{"quick-connect"}, Close: []string{"plugin-page", "before-sign-in"}})

	for _, c := range []struct {
		method, path string
		listed       bool
	}{
		{"POST", "/QuickConnect/Initiate", true},
		{"GET", "/QuickConnect/Connect", true},
		{"POST", "/Users/AuthenticateWithQuickConnect", true},
		{"GET", "/System/Ping", false},
		{"GET", "/health", false},
		{"POST", "/Users/ForgotPassword", false},
		{"POST", "/Users/AuthenticateByName", true},
		{"GET", "/web/index.html", true},
		{"GET", "/web/ConfigurationPage", false},
		{"GET", "/System/Info/Public", false},
		{"GET", "/QuickConnect/Enabled", false},
	} {
		if _, listed := kind.Rule(request(c.method, c.path)); listed != c.listed {
			t.Errorf("%s %s: listed %v, want %v", c.method, c.path, listed, c.listed)
		}
	}
}

// No template is listed twice, each has a reason, and none is both open and not.
func TestThePathsListIsSound(t *testing.T) {
	t.Parallel()

	name := regexp.MustCompile(`^[a-z]+(-[a-z]+)*$`)
	seen, whys, names := map[string]bool{}, map[string]string{}, map[string]string{}
	for _, p := range jellyfin.New(jellyfin.Options{}).Rules() {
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
