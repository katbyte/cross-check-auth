package emby_test

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/katbyte/cross-check-auth/lib/plugins"
	"github.com/katbyte/cross-check-auth/lib/plugins/emby"
	"github.com/katbyte/cross-check-auth/lib/plugins/emby/embytest"
)

// junk is a key shaped like a real one that no server gave out.
const junk = "0123456789abcdef0123456789abcdef"

// of is the Emby plug-in pointed at the stand-in.
func of(t *testing.T, s *embytest.Server) *emby.Emby {
	t.Helper()

	server, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}

	return emby.New(emby.Options{Server: server})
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

// A key is found in every place Emby reads one from, and nowhere else: the two token headers, the Token of the two sign-in headers, and api_key
// and X-Emby-Token in the address, their names in any case and percent-encoded or not. What the door is sent holds each key and nothing else.
func TestKeysAreFoundWhereEmbyReadsThem(t *testing.T) {
	t.Parallel()

	kind := emby.New(emby.Options{})

	for name, c := range map[string]struct {
		r      *plugins.Request
		found  []string
		header http.Header
		params []plugins.Param
	}{
		"nothing":                     {r: request("GET", "/Items")},
		"the token header":            {r: request("GET", "/Items", "X-Emby-Token", "k1"), found: []string{"header X-Emby-Token"}, header: http.Header{"X-Emby-Token": {"k1"}}},
		"the token header, lower":     {r: request("GET", "/Items", "x-emby-token", "k1"), found: []string{"header X-Emby-Token"}, header: http.Header{"X-Emby-Token": {"k1"}}},
		"the old token header":        {r: request("GET", "/Items", "X-MediaBrowser-Token", "k1"), found: []string{"header X-Mediabrowser-Token"}, header: http.Header{"X-Mediabrowser-Token": {"k1"}}},
		"the sign-in header":          {r: request("GET", "/Items", "Authorization", `Emby UserId="u", Client="Emby for Android", Device="Sam's phone, the new one", DeviceId="d1", Version="3.4", Token="k1"`), found: []string{"header Authorization"}, header: http.Header{"Authorization": {`Emby Token="k1"`}}},
		"Emby's own sign-in header":   {r: request("GET", "/Items", "X-Emby-Authorization", `MediaBrowser Client="a", Token="k1"`), found: []string{"header X-Emby-Authorization"}, header: http.Header{"X-Emby-Authorization": {`MediaBrowser Token="k1"`}}},
		"a sign-in header, no quotes": {r: request("GET", "/Items", "Authorization", `Emby Client=a,token=k1,Device=b`), found: []string{"header Authorization"}, header: http.Header{"Authorization": {`Emby Token="k1"`}}},
		"a sign-in header, no scheme": {r: request("GET", "/Items", "Authorization", `Token="k1"`), found: []string{"header Authorization"}, header: http.Header{"Authorization": {`Token="k1"`}}},
		"a sign-in header, no token":  {r: request("GET", "/Items", "Authorization", `Emby Client="a", Device="b", DeviceId="d1"`)},
		"another service's header":    {r: request("GET", "/Items", "Authorization", "Basic dXNlcjpwYXNz")},
		"a bearer token":              {r: request("GET", "/Items", "Authorization", "Bearer k1")},
		"api_key in the address":      {r: request("GET", "/Items?Limit=1&api_key=k1"), found: []string{"address api_key"}, params: []plugins.Param{{Name: "api_key", Value: "k1"}}},
		"api_key in capitals":         {r: request("GET", "/Items?API_KEY=k1"), found: []string{"address api_key"}, params: []plugins.Param{{Name: "api_key", Value: "k1"}}},
		"api_key percent-encoded":     {r: request("GET", "/Items?%61pi_key=k%31"), found: []string{"address api_key"}, params: []plugins.Param{{Name: "api_key", Value: "k1"}}},
		"the token in the address":    {r: request("GET", "/Items?X-Emby-Token=k1"), found: []string{"address x-emby-token"}, params: []plugins.Param{{Name: "x-emby-token", Value: "k1"}}},
		"Jellyfin's ApiKey":           {r: request("GET", "/Items?ApiKey=k1")},
		"an empty key":                {r: request("GET", "/Items?api_key=", "X-Emby-Token", "")},
		"a cookie":                    {r: request("GET", "/Items", "Cookie", "api_key=k1")},
		"two at once":                 {r: request("GET", "/Items?api_key=k2", "X-Emby-Token", "k1"), found: []string{"header X-Emby-Token", "address api_key"}, header: http.Header{"X-Emby-Token": {"k1"}}, params: []plugins.Param{{Name: "api_key", Value: "k2"}}},
		"one place twice":             {r: request("GET", "/Items?api_key=k1&api_key=k2"), found: []string{"address api_key", "address api_key"}, params: []plugins.Param{{Name: "api_key", Value: "k1"}, {Name: "api_key", Value: "k2"}}},
	} {
		keys := kind.Keys(c.r)

		if !slices.Equal(keys.Found, c.found) {
			t.Errorf("%s: found in %q, want %q", name, keys.Found, c.found)
		}
		if keys.None() != (len(c.found) == 0) {
			t.Errorf("%s: None() = %v with %d found", name, keys.None(), len(c.found))
		}
		if len(keys.Header) != len(c.header) {
			t.Errorf("%s: the door is sent the headers %v, want %v", name, keys.Header, c.header)
		}
		for header, want := range c.header {
			if got := keys.Header[header]; !slices.Equal(got, want) {
				t.Errorf("%s: the door is sent %s: %q, want %q", name, header, got, want)
			}
		}
		if !slices.Equal(keys.Params, c.params) {
			t.Errorf("%s: the door is sent the parameters %v, want %v", name, keys.Params, c.params)
		}
		if keys.Malformed {
			t.Errorf("%s: a plain key is called malformed", name)
		}
	}
}

// The device a request says it is from is read from wherever an Emby app says it, and is never a key.
func TestTheDeviceIsReadFromWhereAnAppSaysIt(t *testing.T) {
	t.Parallel()

	kind := emby.New(emby.Options{})

	for name, c := range map[string]struct {
		r    *plugins.Request
		want string
	}{
		"not said":           {request("GET", "/Items?api_key=k1"), ""},
		"the sign-in header": {request("GET", "/Items", "Authorization", `Emby Client="a", DeviceId="d1", Token="k1"`), "d1"},
		"its own header":     {request("GET", "/Items", "X-Emby-Device-Id", "d2", "X-Emby-Token", "k1"), "d2"},
		"the address":        {request("GET", "/Items?X-Emby-Device-Id=d3&api_key=k1"), "d3"},
		"the address, lower": {request("GET", "/Items?x-emby-device-id=d3&api_key=k1"), "d3"},
		"with no key at all": {request("GET", "/Items?X-Emby-Device-Id=d3"), "d3"},
	} {
		if keys := kind.Keys(c.r); keys.Device != c.want {
			t.Errorf("%s: the device is %q, want %q", name, keys.Device, c.want)
		}
	}
}

// A key no server would give out is marked, wherever it is, so it can be refused without the server being asked.
func TestAMalformedKeyIsMarked(t *testing.T) {
	t.Parallel()

	kind := emby.New(emby.Options{})

	for name, r := range map[string]*plugins.Request{
		"a space in the address":     request("GET", "/Items?api_key=two+words"),
		"far too long":               request("GET", "/Items?api_key="+strings.Repeat("a", 500)),
		"a quote in the header":      request("GET", "/Items", "X-Emby-Token", `k"1`),
		"a newline, percent-encoded": request("GET", "/Items?api_key=k1%0d%0aX-Injected:%20yes"),
		"beside a good one":          request("GET", "/Items?api_key=k1", "X-Emby-Token", "bad key"),
	} {
		if keys := kind.Keys(r); !keys.Malformed {
			t.Errorf("%s: not marked malformed", name)
		}
	}
}

// The door accepts every key Emby gave out and refuses every other, and says whose a key is only when it can be sure: a viewer's, or an
// administrator's on a device Emby holds a session for. An API key is nobody's.
func TestAskAcceptsTheKeysEmbyGaveOut(t *testing.T) {
	t.Parallel()

	s := embytest.New(t)
	alice := s.Viewer("alice", "alices-phone")
	wendy := s.Admin("wendy", "wendys-laptop")
	apiKey := s.APIKey()
	dormant := s.Dormant("carol")
	kind := of(t, s)

	for name, c := range map[string]struct {
		r        *plugins.Request
		accepted bool
		user     string
	}{
		"a viewer's key in the address":                          {request("GET", "/Items?api_key="+alice), true, "alice"},
		"a viewer's key in the header":                           {request("GET", "/Items", "X-Emby-Token", alice), true, "alice"},
		"a viewer's key in the sign-in header":                   {request("GET", "/Items", "Authorization", `Emby Client="a", DeviceId="alices-phone", Token="`+alice+`"`), true, "alice"},
		"a viewer who names another's device":                    {request("GET", "/Items?X-Emby-Device-Id=wendys-laptop&api_key="+alice), true, "alice"},
		"a viewer Emby holds no session for":                     {request("GET", "/Items?api_key="+dormant), true, ""},
		"an administrator on their device":                       {request("GET", "/Items", "Authorization", `Emby DeviceId="wendys-laptop", Token="`+wendy+`"`), true, "wendy"},
		"an administrator who names no device":                   {request("GET", "/Items?api_key="+wendy), true, ""},
		"an API key":                                             {request("GET", "/Items?api_key="+apiKey), true, ""},
		"a made-up key":                                          {request("GET", "/Items?api_key="+junk), false, ""},
		"a made-up key in the header, a real one in the address": {request("GET", "/Items?api_key="+alice, "X-Emby-Token", junk), false, ""},
		"a real key in the header, a made-up one in the address": {request("GET", "/Items?api_key="+junk, "X-Emby-Token", alice), true, "alice"},
		"a real key twice in the address":                        {request("GET", "/Items?api_key="+alice+"&api_key="+alice), false, ""},
		"a real key under a scheme Emby does not read":           {request("GET", "/Items", "Authorization", `Bogus Token="`+alice+`"`), false, ""},
	} {
		answer, err := kind.Ask(t.Context(), kind.Keys(c.r))
		if err != nil || answer.Accepted != c.accepted || answer.User != c.user {
			t.Errorf("%s: accepted %v as %q (%v), want %v as %q", name, answer.Accepted, answer.User, err, c.accepted, c.user)
		}
	}

	if answer, err := kind.Ask(t.Context(), kind.MadeUp()); err != nil || answer.Accepted {
		t.Errorf("the made-up keys were accepted (%v, %v): the gate would never trust the door", answer, err)
	}
}

// An administrator's key is not named after the one person who happens to have been active: after a restart Emby shows an administrator a single
// person's sessions, just as it shows a viewer their own.
func TestAnAdministratorIsNotNamedAfterTheOnlyPersonActive(t *testing.T) {
	t.Parallel()

	s := embytest.New(t)
	alice := s.Viewer("alice", "alices-phone")
	apiKey := s.APIKey()
	kind := of(t, s)

	if answer, err := kind.Ask(t.Context(), kind.Keys(request("GET", "/Items?api_key="+apiKey))); err != nil || !answer.Accepted || answer.User != "" {
		t.Errorf("an API key, with alice alone active, is accepted %v as %q (%v): want accepted and nobody", answer.Accepted, answer.User, err)
	}

	if answer, err := kind.Ask(t.Context(), kind.Keys(request("GET", "/Items?api_key="+alice))); err != nil || answer.User != "alice" {
		t.Errorf("alice's own key names %q (%v), want alice", answer.User, err)
	}
}

// The door is sent the key and nothing else of the viewer's: Emby rewrites its record of a device from whatever a request with its key says, so
// the app's name, the device's and its id never go.
func TestTheDoorIsSentTheKeyAlone(t *testing.T) {
	t.Parallel()

	s := embytest.New(t)
	alice := s.Viewer("alice", "alices-phone")
	kind := of(t, s)

	r := request("GET", "/Videos/6/stream.mkv?X-Emby-Client=Emby+Web&X-Emby-Device-Name=Firefox&X-Emby-Device-Id=alices-phone&MediaSourceId=abc&api_key="+alice,
		"Authorization", `Emby UserId="u1", Client="Emby for Android", Device="Pixel", DeviceId="alices-phone", Version="3.4.20", Token="`+alice+`"`,
		"X-Emby-Client", "Emby for Android", "X-Emby-Device-Name", "Pixel", "X-Emby-Device-Id", "alices-phone", "Cookie", "session=abc", "User-Agent", "Emby/3.4.20")

	if answer, err := kind.Ask(t.Context(), kind.Keys(r)); err != nil || !answer.Accepted {
		t.Fatalf("alice's key was not accepted: %v, %v", answer, err)
	}

	for _, asked := range s.Asked() {
		for _, said := range []string{"Pixel", "Emby for Android", "Emby Web", "Firefox", "alices-phone", "3.4.20", "u1", "MediaSourceId", "session=abc"} {
			if strings.Contains(asked.Query, said) || strings.Contains(strings.Join(slices.Concat(asked.Header["Authorization"], asked.Header["Cookie"], asked.Header["X-Emby-Client"], asked.Header["X-Emby-Device-Name"], asked.Header["X-Emby-Device-Id"], asked.Header["User-Agent"]), " "), said) {
				t.Errorf("the door's %s was sent %q of the viewer's request", asked.Path, said)
			}
		}

		if got := asked.Header.Get("Authorization"); got != `Emby Token="`+alice+`"` {
			t.Errorf("the door's %s was sent Authorization: %q, want the key alone", asked.Path, strings.ReplaceAll(got, alice, "KEY"))
		}
	}
}

// A server that cannot be asked is an error and never an answer, whatever it is that went wrong: nothing listening, a server in trouble, a web
// page where the list of sessions should be, or an address that sends requests on elsewhere. The error never holds the key.
func TestAServerThatCannotBeAskedIsAnError(t *testing.T) {
	t.Parallel()

	for name, breakIt := range map[string]func(s *embytest.Server){
		"nothing listening": func(s *embytest.Server) { s.Close() },
		"a server in trouble": func(s *embytest.Server) {
			s.Answer(http.StatusInternalServerError, "Object reference not set to an instance of an object.")
		},
		"a server starting up":         func(s *embytest.Server) { s.Answer(http.StatusServiceUnavailable, "") },
		"not found":                    func(s *embytest.Server) { s.Answer(http.StatusNotFound, "") },
		"a web page":                   func(s *embytest.Server) { s.Answer(http.StatusOK, "<html><body>Sign in</body></html>") },
		"something that is not a list": func(s *embytest.Server) { s.Answer(http.StatusOK, `{"ok":true}`) },
	} {
		s := embytest.New(t)
		key := s.Viewer("alice", "alices-phone")
		kind := of(t, s)
		breakIt(s)

		for _, r := range []*plugins.Request{request("GET", "/Items?api_key="+key), request("GET", "/Items?X-Emby-Token="+key), request("GET", "/Items", "X-Emby-Token", key)} {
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
	elsewhere := embytest.New(t)
	key := elsewhere.Viewer("alice", "alices-phone")
	s := embytest.New(t)
	kind := emby.New(emby.Options{Server: must(url.Parse(s.URL)), Base: redirecting{to: elsewhere.URL}})

	if answer, err := kind.Ask(t.Context(), kind.Keys(request("GET", "/Items?api_key="+key))); err == nil || answer.Accepted {
		t.Errorf("a redirect was followed: accepted %v, %v", answer.Accepted, err)
	}
	if n := len(elsewhere.Asked()); n != 0 {
		t.Errorf("the key was carried to where a redirect pointed, %d times", n)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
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

	s := embytest.New(t)
	key := s.Viewer("alice", "alices-phone")
	kind := of(t, s)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if answer, err := kind.Ask(ctx, kind.Keys(request("GET", "/Items?api_key="+key))); err == nil || answer.Accepted {
		t.Errorf("accepted %v with no error after the question was given up on", answer.Accepted)
	}
}

// Every open path is found however Emby is known to be asked for it by an app: in any case, and under /emby or /mediabrowser.
func TestOpenPathsAreFound(t *testing.T) {
	t.Parallel()

	kind := emby.New(emby.Options{})

	for _, c := range []struct {
		method, path string
	}{
		{"GET", "/"},
		{"GET", "/emby"},
		{"GET", "/web/index.html"},
		{"GET", "/favicon.ico"},
		{"GET", "/emby/web/modules/emby-apiclient/connectionmanager.js"},
		{"GET", "/emby/system/info/public"},
		{"GET", "/System/Ping"},
		{"GET", "/emby/users/public"},
		{"GET", "/emby/Branding/Configuration"},
		{"GET", "/emby/Branding/Css.css"},
		{"POST", "/emby/Users/AuthenticateByName"},
		{"POST", "/Users/authenticatebyname"},
		{"POST", "/Users/ForgotPassword"},
		{"POST", "/Users/ForgotPassword/Pin"},
		{"GET", "/Connect/Exchange"},
		{"OPTIONS", "/emby/Items/6/PlaybackInfo"},
	} {
		rule, listed := kind.Rule(request(c.method, c.path))
		if !listed || rule.Pass != plugins.Open {
			t.Errorf("%s %s: listed %v as %q; want listed as open", c.method, c.path, listed, rule.Pass)
		}
	}
}

// The paths an app in use asks for bare are listed as a bypass, for fetching only.
func TestBypassPathsAreFound(t *testing.T) {
	t.Parallel()

	kind := emby.New(emby.Options{})

	for _, c := range []struct {
		method, path string
		bypass       bool
	}{
		{"GET", "/emby/videos/42/hls1/main/900.ts", true},
		{"HEAD", "/Videos/6/hls1/main/0.ts", true},
		{"GET", "/emby/Items/6/Images/Primary", true},
		{"GET", "/emby/Items/6/Images/Chapter/3", true},
		{"GET", "/emby/Items/6/Images/Backdrop/0", true},
		{"GET", "/emby/Items/6/Images/Chapter/3/more", false},
		{"GET", "/web/ConfigurationPage", true},
		{"GET", "/emby/web/configurationpage", true},
		{"POST", "/web/ConfigurationPage", false},
		{"GET", "/web/ConfigurationPages", false},
		{"GET", "/emby/web/configurationpages", false},
		{"POST", "/emby/videos/6/hls1/main/900.ts", false},
		{"GET", "/emby/videos/6/hls1/main/900.ts/more", false},
		{"GET", "/emby/videos/6/hls1/main", false},
		{"DELETE", "/emby/Items/6/Images/Primary", false},
		{"GET", "/emby/videos/6/hls1/main/../../../../Items", false},
	} {
		rule, listed := kind.Rule(request(c.method, c.path))
		if listed != c.bypass || rule.Pass.Bypass() != c.bypass {
			t.Errorf("%s %s: listed %v as %q; want bypass %v and never open", c.method, c.path, listed, rule.Pass, c.bypass)
		}
	}
}

// A player's paths are passed for what is playing and the rest of the bypasses for the address alone. The item is the one an app asks to play
// or the one a piece of the stream or a subtitle file belongs to, read as Emby reads a path, and nothing written any other way names one.
func TestWhatARequestPlays(t *testing.T) {
	t.Parallel()

	kind := emby.New(emby.Options{})

	for _, c := range []struct {
		method, path string
		pass         plugins.Pass
	}{
		{"GET", "/emby/videos/42/hls1/main/900.ts", plugins.BypassPlaying},
		{"GET", "/emby/videos/42/hls1/subs/3.vtt", plugins.BypassPlaying},
		{"GET", "/emby/videos/6/mediasource_6/Subtitles/2/Stream.vtt", plugins.BypassPlaying},
		{"GET", "/emby/Items/6/Images/Primary", plugins.BypassIP},
		{"GET", "/emby/Items/6/Images/Chapter/3", plugins.BypassIP},
		{"GET", "/web/ConfigurationPage", plugins.BypassIP},
	} {
		if rule, _ := kind.Rule(request(c.method, c.path)); rule.Pass != c.pass {
			t.Errorf("%s %s is listed as %q, want %q", c.method, c.path, rule.Pass, c.pass)
		}
	}

	for _, c := range []struct{ method, path, want string }{
		{"POST", "/emby/Items/42/PlaybackInfo", "42"},
		{"GET", "/Items/42/PlaybackInfo", "42"},
		{"post", "/EMBY/ITEMS/42/PLAYBACKINFO", "42"},
		{"POST", "/mediabrowser/Items/42/PlaybackInfo", "42"},
		{"GET", "/emby/videos/42/hls1/main/900.ts", "42"},
		{"HEAD", "/Videos/42/mediasource_42/Subtitles/2/Stream.srt", "42"},
		{"DELETE", "/emby/Items/42/PlaybackInfo", ""},
		{"POST", "/emby/Items/42/PlaybackInfo/more", ""},
		{"POST", "/emby/Items/42", ""},
		{"POST", "/emby/Items/41/../42/PlaybackInfo", ""},
		{"POST", "/emby/Items/4%32/PlaybackInfo", ""},
		{"POST", "/emby/videos/42/hls1/main/900.ts", ""},
		{"GET", "/emby/Items/42/Images/Primary", ""},
		{"GET", "/emby/Items", ""},
		{"GET", "/web/index.html", ""},
	} {
		if got := kind.Playing(request(c.method, c.path)); got != c.want {
			t.Errorf("Playing(%s %s) = %q, want %q", c.method, c.path, got, c.want)
		}
	}

	// with its rule closed a path is nobody's to play, and the ask to play still is
	closed := emby.New(emby.Options{Close: []string{"player"}})
	if got := closed.Playing(request("GET", "/emby/videos/42/hls1/main/900.ts")); got != "" {
		t.Errorf("with the player rule closed a piece of the stream plays %q, want nothing", got)
	}
	if got := closed.Playing(request("POST", "/emby/Items/42/PlaybackInfo")); got != "42" {
		t.Errorf("with the player rule closed the ask to play gives %q, want 42", got)
	}
}

// Strict, the paths a setup can do without are not listed, so they need a key. What nobody can sign in or play without stays as it was.
func TestStrictLeavesOutWhatASetupCanDoWithout(t *testing.T) {
	t.Parallel()

	loose, strict := emby.New(emby.Options{}), emby.New(emby.Options{Strict: true})

	for _, c := range []struct {
		method, path string
		optional     bool
	}{
		{"POST", "/emby/Users/ForgotPassword", true},
		{"POST", "/Users/ForgotPassword/Pin", true},
		{"GET", "/emby/Connect/Exchange", true},
		{"GET", "/emby/System/Ping", true},
		{"OPTIONS", "/emby/Items/6/PlaybackInfo", true},
		{"POST", "/emby/Users/AuthenticateByName", false},
		{"GET", "/web/index.html", false},
		{"GET", "/favicon.ico", false},
		{"GET", "/emby/System/Info/Public", false},
		{"GET", "/emby/Users/Public", false},
		{"GET", "/emby/Branding/Css.css", false},
		{"GET", "/emby/videos/42/hls1/main/900.ts", false},
		{"GET", "/emby/videos/6/mediasource_6/Subtitles/2/Stream.vtt", false},
		{"GET", "/emby/Items/6/Images/Chapter/3", false},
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
// any way but the plain one, since Emby reads a dozen spellings of a path as the same place and some of them lead out of it.
func TestNothingElseIsListed(t *testing.T) {
	t.Parallel()

	kind := emby.New(emby.Options{})

	for _, c := range []struct{ method, path string }{
		{"GET", "/Items"},
		{"GET", "/Sessions"},
		{"GET", "/Users/Query"},
		{"GET", "/Videos/6/stream.mkv"},
		{"GET", "/Videos/6/mediasource_6/Subtitles/2/0/Stream.srt"},
		{"GET", "/Items/6/mediasource_6/Subtitles/2/Stream.srt"},
		{"GET", "/Items/6/mediasource_6/Subtitles/2/0/Stream.vtt"},
		{"GET", "/Videos/6/mediasource_6/Subtitles/2/Stream.srt/more"},
		{"GET", "/Videos/6/mediasource_6/Subtitles/2/Stream"},
		{"POST", "/Videos/6/mediasource_6/Subtitles/2/Stream.srt"},
		{"GET", "/Videos/6/mediasource_6/../mediasource_6/Subtitles/2/Stream.srt"},
		{"GET", "/Items/6/Images/Primary/0/more"},
		{"GET", "/favicon.ico/more"},
		{"GET", "/web/ConfigurationPages"},
		{"GET", "/EMBY/WEB/CONFIGURATIONPAGES"},
		{"POST", "/favicon.ico"},
		{"GET", "/Users/AuthenticateByName"},
		{"DELETE", "/web/index.html"},
		{"POST", "/web/index.html"},
		{"POST", "/System/Info/Public"},
		{"GET", "/System/Info"},
		{"GET", "/System/Info/Public/more"},
		{"GET", "/Users/Public/6"},
		{"", "/web/index.html"},
		{"GET", ""},
		{"GET", "/web"},
		{"GET", "/web/"},
		{"GET", "/web/../Items"},
		{"GET", "/web/./../Items"},
		{"GET", "/web/%2e%2e/Items"},
		{"GET", "/web/..%2fItems"},
		{"GET", "/web//index.html"},
		{"GET", "//web/index.html"},
		{"GET", "/emby/emby/web/index.html"},
		{"GET", "/emby/mediabrowser/web/index.html"},
		{"GET", `/web\..\Items`},
		{"GET", "/web/index.html;/../../Items"},
		{"GET", "/%77eb/index.html"},
		{"GET", "/embyweb/index.html"},
		{"GET", "/embyfoo"},
	} {
		if rule, listed := kind.Rule(request(c.method, c.path)); listed {
			t.Errorf("%s %q is listed as %q, want it to need a key like any other path", c.method, c.path, rule.Pass)
		}
	}
}

// A rule is opened or closed by its name: opened, one --strict would close stays, and closed, one is left out whatever it is.
func TestARuleIsOpenedOrClosedByName(t *testing.T) {
	t.Parallel()

	at := must(url.Parse("http://emby:8096"))
	kind := emby.New(emby.Options{Server: at, Strict: true, Open: []string{"ping"}, Close: []string{"pictures", "before-sign-in"}})

	for _, c := range []struct {
		method, path string
		listed       bool
	}{
		{"GET", "/emby/System/Ping", true},
		{"POST", "/emby/Users/ForgotPassword", false},
		{"GET", "/emby/Connect/Exchange", false},
		{"POST", "/emby/Users/AuthenticateByName", true},
		{"GET", "/web/index.html", true},
		{"GET", "/emby/Videos/1/hls1/main/0.ts", true},
		{"GET", "/emby/Items/1/Images/Primary", false},
		{"GET", "/emby/Items/1/Images/Chapter/3", false},
		{"GET", "/emby/System/Info/Public", false},
		{"GET", "/emby/Branding/Css", false},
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
	for _, p := range emby.New(emby.Options{}).Rules() {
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
