package gate_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/katbyte/cross-check-auth/lib/gate"
	"github.com/katbyte/cross-check-auth/lib/plugins/emby"
	"github.com/katbyte/cross-check-auth/lib/plugins/emby/embytest"
	"github.com/katbyte/go-kt/clog"
	"github.com/sirupsen/logrus"
)

// junk is a key shaped like a real one that no server gave out.
const junk = "0123456789abcdef0123456789abcdef"

// The paths the tests ask about: one Emby answers without a key, one of the ordinary API, and two that need no key.
const (
	subtitle = "/Videos/6/mediasource_6/Subtitles/2/Stream.srt"
	// the same subtitle from a point in the film on, which Emby also answers without a key and no player has been seen to ask for without one
	subtitleFrom = "/Videos/6/mediasource_6/Subtitles/2/0/Stream.srt"
	items        = "/emby/Items"
	signIn       = "/emby/Users/AuthenticateByName"
	webApp       = "/web/index.html"
	segment      = "/emby/videos/6/hls1/main/900.ts"
	picture      = "/emby/Items/6/Images/Primary"
)

// The addresses requests come from.
const (
	home     = "203.0.113.9"
	stranger = "198.51.100.7"
)

// clock is a clock a test moves by hand.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *clock) pass(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

// stood is a gate in front of a stand-in Emby, with what it logs.
type stood struct {
	t         *testing.T
	made      *gate.Gate
	gate      http.Handler
	emby      *embytest.Server
	clock     *clock
	decisions *safe
	log       *safe
}

// safe is a buffer a handler and a test may both use.
type safe struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *safe) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.buf.Write(p)
}

func (s *safe) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.buf.String()
}

// stand makes a gate with these options in front of a new stand-in Emby.
func stand(t *testing.T, o gate.Options) *stood {
	t.Helper()

	return (&stood{t: t, emby: embytest.New(t), clock: &clock{now: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)}}).again(o)
}

// again is the gate started afresh with these options: the same Emby and the same clock, and nothing in memory but what it reads back.
func (s *stood) again(o gate.Options) *stood {
	s.t.Helper()

	fresh := &stood{t: s.t, emby: s.emby, clock: s.clock, decisions: &safe{}, log: &safe{}}

	server, err := url.Parse(s.emby.URL)
	if err != nil {
		s.t.Fatal(err)
	}

	decisions := clog.NewWithOutput(fresh.decisions)
	decisions.SetLevel(logrus.InfoLevel)

	o.Kind, o.Decisions, o.Log, o.Now = emby.New(emby.Options{Server: server}), decisions, clog.NewWithOutput(fresh.log), s.clock.Now
	fresh.made = gate.New(o)
	fresh.gate = fresh.made.Handler()

	return fresh
}

// stop is the gate told to stop, which is when it writes its state file.
func (s *stood) stop() {
	ctx, cancel := context.WithCancel(s.t.Context())
	cancel()

	s.made.Keep(ctx)
}

// answer is what the gate answered a proxy.
type answer struct {
	status int
	header http.Header
	body   string
}

// answered reads what the gate wrote.
func answered(w *httptest.ResponseRecorder) answer {
	return answer{status: w.Code, header: w.Header(), body: w.Body.String()}
}

// ask is a proxy's question about a viewer's request from an address, as Traefik puts it, with the viewer's headers as name, value pairs.
func (s *stood) ask(from, method, address string, headers ...string) answer {
	s.t.Helper()

	r := httptest.NewRequestWithContext(s.t.Context(), http.MethodGet, "/", http.NoBody)
	r.Header.Set("X-Forwarded-Method", method)
	r.Header.Set("X-Forwarded-Uri", address)
	r.Header.Set("X-Forwarded-For", from)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}

	w := httptest.NewRecorder()
	s.gate.ServeHTTP(w, r)

	return answered(w)
}

// last is the last decision logged.
func (s *stood) last() string {
	lines := strings.Split(strings.TrimSpace(s.decisions.String()), "\n")

	return lines[len(lines)-1]
}

// want fails the test unless an answer has this status and names this user, known this way.
func want(t *testing.T, what string, got answer, status int, user, from string) {
	t.Helper()

	if got.status != status || got.header.Get(gate.UserHeader) != user || got.header.Get(gate.UserFromHeader) != from {
		t.Errorf("%s: %d as %q from %q, want %d as %q from %q", what, got.status, got.header.Get(gate.UserHeader), got.header.Get(gate.UserFromHeader), status, user, from)
	}
}

// A request passes when the server accepts its key, wherever the key is, and is refused when it carries none or one the server does not
// accept: on a path Emby itself would have answered without checking, and on any other.
func TestARequestPassesOnlyWithAKeyTheServerAccepts(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{})
	alice := s.emby.Viewer("alice", "alices-phone")
	apiKey := s.emby.APIKey()

	for _, path := range []string{subtitle, items} {
		want(t, path+" with no key", s.ask(stranger, "GET", path), http.StatusUnauthorized, "", "")
		want(t, path+" with a made-up key", s.ask(stranger, "GET", path+"?api_key="+junk), http.StatusUnauthorized, "", "")
		want(t, path+" with a made-up key in a header", s.ask(stranger, "GET", path, "X-Emby-Token", junk), http.StatusUnauthorized, "", "")
		want(t, path+" with a made-up header and a real address", s.ask(stranger, "GET", path+"?api_key="+alice, "X-Emby-Token", junk), http.StatusUnauthorized, "", "")
		want(t, path+" with a key in the address", s.ask(home, "GET", path+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
		want(t, path+" with a key in a header", s.ask(home, "GET", path, "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)
		want(t, path+" with a key in the sign-in header", s.ask(home, "GET", path, "Authorization", `Emby Client="Emby Web", DeviceId="alices-phone", Token="`+alice+`"`), http.StatusOK, "alice", gate.FromKey)
		want(t, path+" with an API key", s.ask("192.0.2.1", "GET", path+"?api_key="+apiKey), http.StatusOK, "", "")
	}

	want(t, "a malformed key", s.ask(stranger, "GET", items+"?api_key=two+words"), http.StatusUnauthorized, "", "")
	if asked := s.emby.Asked(); strings.Contains(asked[len(asked)-1].Query, "two") {
		t.Error("the server was asked about a malformed key")
	}

	if body := s.ask(stranger, "GET", items).body; body != "no key\n" {
		t.Errorf("a refusal says %q, want why", body)
	}
}

// A path that carries no key by its nature passes without one, and the server is not asked. Written any way but the plain one it is a path like
// any other, and needs a key.
func TestAnOpenPathNeedsNoKey(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{})

	want(t, "signing in", s.ask(stranger, "POST", signIn), http.StatusOK, "", "")
	want(t, "the web app", s.ask(stranger, "GET", webApp), http.StatusOK, "", "")
	want(t, "the web app, with a made-up key", s.ask(stranger, "GET", webApp+"?api_key="+junk), http.StatusOK, "", "")
	want(t, "a browser's question before a request", s.ask(stranger, "OPTIONS", items), http.StatusOK, "", "")

	if n := len(s.emby.Asked()); n != 0 {
		t.Errorf("the server was asked %d times about paths that need no key", n)
	}

	for _, path := range []string{"/web/../Items", "/web/%2e%2e/Items", "/web//../Items", "//web/index.html", "/emby/emby/web/index.html", `/web\..\Items`, "/web/index.html;x", "/web/"} {
		want(t, path, s.ask(stranger, "GET", path), http.StatusUnauthorized, "", "")
	}
	want(t, "the sign-in path, read and not posted", s.ask(stranger, "GET", signIn), http.StatusUnauthorized, "", "")
}

// Watching passes everything, with the same decision logged as would have been made: nothing is refused, and nothing that would have been is
// missing from the log.
func TestWatchingPassesEverythingAndSaysWhatItWouldRefuse(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{Watch: true})
	alice := s.emby.Viewer("alice", "alices-phone")

	for what, c := range map[string]struct {
		address, says, why, key string
	}{
		"no key":        {subtitle, `msg="would refuse"`, `why="no key"`, "key=nowhere"},
		"a made-up key": {subtitle + "?api_key=" + junk, `msg="would refuse"`, `why="key refused"`, `key="address api_key"`},
		"a real key":    {subtitle + "?api_key=" + alice, "msg=pass", `why="key accepted"`, `key="address api_key"`},
	} {
		if got := s.ask(stranger, "GET", c.address); got.status != http.StatusOK {
			t.Errorf("%s: %d while watching, want 200", what, got.status)
		}

		for _, part := range []string{c.says, c.why, c.key, "client=" + stranger, "method=GET", "path=" + subtitle} {
			if !strings.Contains(s.last(), part) {
				t.Errorf("%s: the log lacks %s: %s", what, part, s.last())
			}
		}
	}
}

// A key is never logged, whether it was accepted, refused, malformed or in a place the server could not be asked about, and neither is the
// rest of what follows an address's "?".
func TestAKeyIsNeverLogged(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{})
	alice := s.emby.Viewer("alice", "alices-phone")

	const malformed = "malformed key with spaces"

	s.ask(home, "GET", items+"?api_key="+alice+"&SearchTerm=private")
	s.ask(home, "GET", items, "X-Emby-Token", alice)
	s.ask(home, "GET", items, "Authorization", `Emby DeviceId="alices-phone", Token="`+alice+`"`)
	s.ask(home, "GET", items+"?api_key="+junk)
	s.ask(home, "GET", items+"?api_key="+url.QueryEscape(malformed))
	s.ask(home, "GET", webApp+"?api_key="+alice)

	s.emby.Answer(http.StatusInternalServerError, "")
	s.clock.pass(time.Hour)
	s.ask(home, "GET", items+"?api_key="+alice)
	s.ask(home, "GET", items+"?x-emby-token="+alice)

	for name, text := range map[string]string{"decisions": s.decisions.String(), "log": s.log.String()} {
		for _, secret := range []string{alice, junk, malformed, "private", "SearchTerm"} {
			if strings.Contains(text, secret) {
				t.Errorf("the %s hold %q:\n%s", name, secret, strings.ReplaceAll(text, alice, "ALICES-KEY"))
			}
		}
	}

	if n := strings.Count(s.decisions.String(), "\n"); n != 8 {
		t.Errorf("%d decisions logged for 8 requests", n)
	}
}

// Nearly every request is answered from memory: a key is asked about once, and the log says which requests the server was asked for.
func TestAKeyIsAskedAboutOnce(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{Remember: 5 * time.Minute})
	alice := s.emby.Viewer("alice", "alices-phone")

	s.ask(home, "GET", items+"?api_key="+alice)
	if !strings.Contains(s.last(), "asked=true") {
		t.Errorf("the first request's log line does not say the server was asked: %s", s.last())
	}
	asked := len(s.emby.Asked())

	for range 200 {
		want(t, "again", s.ask(home, "GET", subtitle+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
	}
	if n := len(s.emby.Asked()); n != asked {
		t.Errorf("the server was asked %d more times for 200 more requests with the same key", n-asked)
	}
	if !strings.Contains(s.last(), "asked=false") {
		t.Errorf("a request answered from memory is logged as asked: %s", s.last())
	}

	// a key taken away keeps working until its time is up, and no longer
	s.emby.Revoke(alice)
	s.clock.pass(4 * time.Minute)
	want(t, "taken away, within the time", s.ask(home, "GET", items+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
	s.clock.pass(2 * time.Minute)
	want(t, "taken away, past the time", s.ask(stranger, "GET", items+"?api_key="+alice), http.StatusUnauthorized, "", "")
}

// An address that sends too many keys the server refuses is turned away without the server being asked, with a status that says so.
func TestTooManyRefusedKeysFromOneAddress(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{Tries: 3})

	for i := range 3 {
		want(t, "a made-up key", s.ask(stranger, "GET", items+"?api_key=made-up-"+strconv.Itoa(i)), http.StatusUnauthorized, "", "")
	}
	asked := len(s.emby.Asked())

	for i := range 50 {
		want(t, "one too many", s.ask(stranger, "GET", items+"?api_key=more-made-up-"+strconv.Itoa(i)), http.StatusTooManyRequests, "", "")
	}
	if n := len(s.emby.Asked()); n != asked {
		t.Errorf("the server was asked %d more times after the limit", n-asked)
	}
	if !strings.Contains(s.last(), `why="too many refused keys from this address"`) {
		t.Errorf("the log does not say why: %s", s.last())
	}
}

// When the server cannot be asked a request is refused, with a status that does not tell an app its key is bad, unless the setting says to
// pass. A key already in memory still passes either way.
func TestAServerThatCannotBeAsked(t *testing.T) {
	t.Parallel()

	for _, pass := range []bool{false, true} {
		s := stand(t, gate.Options{PassUnreachable: pass})
		alice := s.emby.Viewer("alice", "alices-phone")
		bob := s.emby.Viewer("bob", "bobs-tablet")

		want(t, "alice, while the server answers", s.ask(home, "GET", items+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)

		s.emby.Answer(http.StatusBadGateway, "")

		status := http.StatusServiceUnavailable
		if pass {
			status = http.StatusOK
		}
		want(t, "bob, whose key was never judged", s.ask(stranger, "GET", items+"?api_key="+bob), status, "", "")
		want(t, "alice, from memory", s.ask(home, "GET", items+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
		want(t, "no key at all", s.ask(stranger, "GET", items), http.StatusUnauthorized, "", "")

		if !strings.Contains(s.log.String(), "could not be asked") {
			t.Errorf("nothing in the log says the server could not be asked: %s", s.log.String())
		}

		// and it recovers once the server does
		s.emby.Answer(0, "")
		s.clock.pass(5 * time.Second)
		want(t, "bob, once the server is back", s.ask(stranger, "GET", items+"?api_key="+bob), http.StatusOK, "bob", gate.FromKey)
	}
}

// A door that takes a made-up key checks nothing, so nothing it says is believed: pointed at the wrong server, the gate refuses every key
// rather than pass every request. The setting that passes when the server is unreachable does not pass this.
func TestADoorThatChecksNothingIsNotBelieved(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{PassUnreachable: true})
	alice := s.emby.Viewer("alice", "alices-phone")
	s.emby.Answer(http.StatusOK, "[]")

	want(t, "a made-up key", s.ask(stranger, "GET", items+"?api_key="+junk), http.StatusServiceUnavailable, "", "")
	want(t, "a real key", s.ask(home, "GET", items+"?api_key="+alice), http.StatusServiceUnavailable, "", "")
	want(t, "signing in", s.ask(stranger, "POST", signIn), http.StatusOK, "", "")

	if !strings.Contains(s.log.String(), "accepted a made-up key") || !strings.Contains(s.last(), "why=\"open path\"") {
		t.Errorf("the log does not say the door took a made-up key: %s", s.log.String())
	}
	if n := strings.Count(s.log.String(), "accepted a made-up key"); n != 1 {
		t.Errorf("it is said %d times in a minute, want once", n)
	}

	// put right, it is believed again within a minute or so
	s.emby.Answer(0, "")
	s.clock.pass(61 * time.Second)
	want(t, "a real key, once the door checks", s.ask(home, "GET", items+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
	want(t, "a made-up key, once the door checks", s.ask(stranger, "GET", items+"?api_key="+junk), http.StatusUnauthorized, "", "")
}

// A request that names nobody is put down to whoever was last confirmed at its address, marked as from memory, for as long as the setting
// says. The name is for the log alone: it never passes a request that would have been refused.
func TestARequestWithNoKeyIsNamedFromMemory(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{RememberName: time.Hour})
	alice := s.emby.Viewer("alice", "alices-phone")
	bob := s.emby.Viewer("bob", "bobs-tablet")

	want(t, "before anyone signed in", s.ask(home, "GET", webApp), http.StatusOK, "", "")
	want(t, "alice", s.ask(home, "GET", items+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
	want(t, "the web app, from alice's address", s.ask(home, "GET", webApp), http.StatusOK, "alice", gate.FromMemory)
	want(t, "the web app, from another address", s.ask(stranger, "GET", webApp), http.StatusOK, "", "")

	// a refusal says the address is a known one, and not whose: the answer goes back to whoever asked
	want(t, "no key, from alice's address", s.ask(home, "GET", items), http.StatusUnauthorized, "", gate.FromMemory)
	if !strings.Contains(s.last(), "msg=refuse") || !strings.Contains(s.last(), "user=alice") || !strings.Contains(s.last(), "user_from=memory") {
		t.Errorf("the refusal is not put down to alice from memory: %s", s.last())
	}
	want(t, "no key, from another address", s.ask(stranger, "GET", items, gate.UserHeader, "alice", gate.UserFromHeader, gate.FromMemory), http.StatusUnauthorized, "", "")

	want(t, "an open path with alice's key", s.ask(stranger, "GET", webApp+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)

	want(t, "bob, from the same address", s.ask(home, "GET", items+"?api_key="+bob), http.StatusOK, "bob", gate.FromKey)
	want(t, "the web app, after bob", s.ask(home, "GET", webApp), http.StatusOK, "bob", gate.FromMemory)

	s.clock.pass(61 * time.Minute)
	want(t, "an hour on", s.ask(home, "GET", webApp), http.StatusOK, "", "")
}

// An app in use asks for a few paths with no key, between requests that carry it. Those are passed for ten minutes after a key was accepted
// from the same address, said to be a bypass, and for nobody else. A bypass does not earn the address more time, and a key that is sent is
// still judged.
func TestAnAppInUseIsPassedWithoutItsKey(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{Bypass: 10 * time.Minute})
	alice := s.emby.Viewer("alice", "alices-tv")

	want(t, "before anyone signed in", s.ask(home, "GET", picture), http.StatusUnauthorized, "", "")
	want(t, "alice", s.ask(home, "POST", "/emby/Sessions/Playing/Progress", "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)

	want(t, "a picture, from alice's address", s.ask(home, "GET", picture), http.StatusOK, "alice", gate.FromMemory)
	for _, part := range []string{"msg=bypassed", `why="user ip"`, "listed=bypass-ip", "rule=pictures", "key=nowhere", "user=alice", "user_from=memory", "client=" + home} {
		if !strings.Contains(s.last(), part) {
			t.Errorf("the log of a bypass lacks %s: %s", part, s.last())
		}
	}

	want(t, "the same from another address", s.ask(stranger, "GET", picture), http.StatusUnauthorized, "", "")
	want(t, "the same sent as a change", s.ask(home, "POST", picture), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "the same with a made-up key", s.ask(home, "GET", picture+"?api_key="+junk), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "the same with her key", s.ask(stranger, "GET", picture+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
	want(t, "an ordinary path, from alice's address", s.ask(home, "GET", items), http.StatusUnauthorized, "", gate.FromMemory)

	// nine minutes of nothing but bypasses do not move the ten along
	s.clock.pass(9 * time.Minute)
	want(t, "nine minutes on", s.ask(home, "GET", picture), http.StatusOK, "alice", gate.FromMemory)
	s.clock.pass(2 * time.Minute)
	want(t, "eleven minutes on", s.ask(home, "GET", picture), http.StatusUnauthorized, "", gate.FromMemory)

	never := stand(t, gate.Options{})
	bob := never.emby.Viewer("bob", "bobs-tv")
	want(t, "bob", never.ask(home, "GET", items+"?api_key="+bob), http.StatusOK, "bob", gate.FromKey)
	want(t, "with no bypass set", never.ask(home, "GET", picture), http.StatusUnauthorized, "", gate.FromMemory)
}

// A player asks for the pieces of a stream and for a subtitle file with no key. Those are passed only for an item the same address asked to
// play with a key Emby accepts: not for another item, not at another address, not once the address has gone the bypass time without a key,
// and not a day after it was asked for. Emby sends a subtitle file to anyone, so this is what keeps it from someone who shares a viewer's
// address.
func TestAPlayerIsPassedOnlyWhatItsAddressAskedToPlay(t *testing.T) {
	t.Parallel()

	const (
		play      = "/emby/Items/6/PlaybackInfo"
		another   = "/emby/videos/7/hls1/main/900.ts"
		elsewhere = "192.0.2.44"
	)

	s := stand(t, gate.Options{Bypass: 10 * time.Minute})
	alice, bob := s.emby.Viewer("alice", "alices-tv"), s.emby.Viewer("bob", "bobs-tv")

	// signed in is not enough: nothing has been asked for yet
	want(t, "alice", s.ask(home, "POST", "/emby/Sessions/Playing/Progress", "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)
	want(t, "a piece of the stream, before she asked to play it", s.ask(home, "GET", segment), http.StatusUnauthorized, "", gate.FromMemory)
	for _, part := range []string{"msg=refuse", `why="not playing"`, "listed=bypass-playing", "rule=player", "key=nowhere"} {
		if !strings.Contains(s.last(), part) {
			t.Errorf("the log of a piece nobody asked to play lacks %s: %s", part, s.last())
		}
	}

	want(t, "alice asks to play it", s.ask(home, "POST", play, "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)
	want(t, "a piece of the stream", s.ask(home, "GET", segment), http.StatusOK, "alice", gate.FromMemory)
	for _, part := range []string{"msg=bypassed", `why="user playing"`, "listed=bypass-playing", "rule=player", "key=nowhere", "user=alice", "user_from=memory", "client=" + home} {
		if !strings.Contains(s.last(), part) {
			t.Errorf("the log of a piece of what is playing lacks %s: %s", part, s.last())
		}
	}

	want(t, "its subtitle file", s.ask(home, "GET", subtitle), http.StatusOK, "alice", gate.FromMemory)
	if !strings.Contains(s.last(), "msg=bypassed") || !strings.Contains(s.last(), "rule=subtitles") {
		t.Errorf("the subtitle file is not logged as a bypass under its rule: %s", s.last())
	}

	want(t, "a piece of another film", s.ask(home, "GET", another), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "its subtitle file from a point on, which no player asks for bare", s.ask(home, "GET", subtitleFrom), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "the piece sent as a change", s.ask(home, "POST", segment), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "the piece with a made-up key", s.ask(home, "GET", segment+"?api_key="+junk), http.StatusUnauthorized, "", gate.FromMemory)

	// what one address plays is not another's, signed in or not
	want(t, "the piece, from an address nobody signed in from", s.ask(elsewhere, "GET", segment), http.StatusUnauthorized, "", "")
	if !strings.Contains(s.last(), `why="no key"`) {
		t.Errorf("a stranger's piece is not refused for having no key: %s", s.last())
	}
	want(t, "bob, elsewhere", s.ask(stranger, "GET", items+"?api_key="+bob), http.StatusOK, "bob", gate.FromKey)
	want(t, "the piece, from bob's address", s.ask(stranger, "GET", segment), http.StatusUnauthorized, "", gate.FromMemory)

	// asking with a key Emby refuses plays nothing, and a piece fetched with a good key does
	want(t, "asking to play with a made-up key", s.ask(home, "POST", "/emby/Items/7/PlaybackInfo?api_key="+junk), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "a piece of that film", s.ask(home, "GET", another), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "the piece with her key", s.ask(home, "GET", another+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
	want(t, "the next piece, bare", s.ask(home, "GET", another), http.StatusOK, "alice", gate.FromMemory)

	// nine minutes of nothing but bypasses do not move the ten along. A film left paused past them goes on once her app shows its key again
	s.clock.pass(9 * time.Minute)
	want(t, "nine minutes on", s.ask(home, "GET", segment), http.StatusOK, "alice", gate.FromMemory)
	s.clock.pass(2 * time.Minute)
	want(t, "eleven minutes on", s.ask(home, "GET", segment), http.StatusUnauthorized, "", gate.FromMemory)
	if !strings.Contains(s.last(), `why="no key"`) {
		t.Errorf("a piece from an address past its bypass time is not refused for having no key: %s", s.last())
	}
	want(t, "alice, back", s.ask(home, "POST", "/emby/Sessions/Playing/Progress", "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)
	want(t, "the piece, now she is back", s.ask(home, "GET", segment), http.StatusOK, "alice", gate.FromMemory)

	// a day after she asked to play it, it is no longer what she is playing, until she asks again
	s.clock.pass(24 * time.Hour)
	want(t, "alice, a day on", s.ask(home, "POST", "/emby/Sessions/Playing/Progress", "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)
	want(t, "the piece, a day on", s.ask(home, "GET", segment), http.StatusUnauthorized, "", gate.FromMemory)
	if !strings.Contains(s.last(), `why="not playing"`) {
		t.Errorf("a piece of a film asked for a day ago is not refused as not playing: %s", s.last())
	}
	want(t, "alice asks to play it again", s.ask(home, "POST", play, "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)
	want(t, "the piece, asked for again", s.ask(home, "GET", segment), http.StatusOK, "alice", gate.FromMemory)

	// an address is kept as playing 64 items, and the one asked for longest ago goes first
	for i := range 64 {
		s.clock.pass(time.Second)
		want(t, "asking to play one more", s.ask(home, "POST", "/emby/Items/"+strconv.Itoa(100+i)+"/PlaybackInfo", "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)
	}
	want(t, "the first film, 64 films on", s.ask(home, "GET", segment), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "the second of the 64", s.ask(home, "GET", "/emby/videos/101/hls1/main/0.ts"), http.StatusOK, "alice", gate.FromMemory)
	want(t, "the last of the 64", s.ask(home, "GET", "/emby/videos/163/hls1/main/0.ts"), http.StatusOK, "alice", gate.FromMemory)

	never := stand(t, gate.Options{})
	carol := never.emby.Viewer("carol", "carols-tv")
	want(t, "carol asks to play it", never.ask(home, "POST", play, "X-Emby-Token", carol), http.StatusOK, "carol", gate.FromKey)
	want(t, "with no bypass set", never.ask(home, "GET", segment), http.StatusUnauthorized, "", gate.FromMemory)
}

// A gate that has just started with nobody remembered passes the bypass paths without a key from anyone for a while, so an app already
// mid-stream is not cut off. Nothing else is passed, and the grace ends.
func TestJustStartedTheBypassPathsNeedNoKey(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{Bypass: 10 * time.Minute, Grace: 10 * time.Minute})

	want(t, "a piece of the stream, just after starting", s.ask(stranger, "GET", segment), http.StatusOK, "", "")
	for _, part := range []string{"msg=bypassed", `why="just started"`, "listed=bypass", "key=nowhere"} {
		if !strings.Contains(s.last(), part) {
			t.Errorf("the log of a pass in the grace lacks %s: %s", part, s.last())
		}
	}

	want(t, "an ordinary path", s.ask(stranger, "GET", items), http.StatusUnauthorized, "", "")
	want(t, "the piece with a made-up key", s.ask(stranger, "GET", segment+"?api_key="+junk), http.StatusUnauthorized, "", "")

	s.clock.pass(11 * time.Minute)
	want(t, "eleven minutes on", s.ask(stranger, "GET", segment), http.StatusUnauthorized, "", "")

	want(t, "with no grace", stand(t, gate.Options{Bypass: 10 * time.Minute}).ask(stranger, "GET", segment), http.StatusUnauthorized, "", "")
	want(t, "with no bypass", stand(t, gate.Options{Grace: 10 * time.Minute}).ask(stranger, "GET", segment), http.StatusUnauthorized, "", "")
}

// A film already on when the gate starts goes on after the grace: what a player fetched bare in the grace is taken as what its address is
// playing, once a key has been accepted from that address. Nothing else is, and an address that showed no key gets nothing.
func TestAFilmAlreadyOnAtTheStartGoesOn(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{Bypass: 30 * time.Minute, Grace: 10 * time.Minute})
	alice := s.emby.Viewer("alice", "alices-tv")

	want(t, "a piece of the stream, just after starting", s.ask(home, "GET", segment), http.StatusOK, "", "")
	want(t, "the same from a stranger", s.ask(stranger, "GET", segment), http.StatusOK, "", "")
	want(t, "alice's app, reporting in", s.ask(home, "POST", "/emby/Sessions/Playing/Progress", "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)

	s.clock.pass(11 * time.Minute)
	want(t, "the next piece, after the grace", s.ask(home, "GET", segment), http.StatusOK, "alice", gate.FromMemory)
	if !strings.Contains(s.last(), `why="user playing"`) {
		t.Errorf("the film that was on is not passed as what is playing: %s", s.last())
	}
	want(t, "a piece of another film", s.ask(home, "GET", "/emby/videos/7/hls1/main/900.ts"), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "the stranger, after the grace", s.ask(stranger, "GET", segment), http.StatusUnauthorized, "", "")
}

// With a state file a restart does not forget who is signed in where, so there is no grace: the known address is still passed and a stranger
// still is not. What is remembered ages out as it would have, the file holds no key, and only its owner can read it. Reading it at the start
// and writing it at the stop are each said, with who is remembered and for how much longer.
func TestAStateFileKeepsWhoIsSignedInAcrossARestart(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "state.json")
	o := gate.Options{Bypass: 10 * time.Minute, Grace: 10 * time.Minute, RememberName: time.Hour, State: file}

	// a first start has nothing to read, so it has its grace
	first := stand(t, o)
	if said := first.decisions.String(); !strings.Contains(said, `msg="no state file yet"`) || !strings.Contains(said, "file="+file) {
		t.Errorf("a first start does not say there is no state file yet: %s", said)
	}
	want(t, "a stranger, on a first start", first.ask(stranger, "GET", segment), http.StatusOK, "", "")

	alice := first.emby.Viewer("alice", "alices-tv")
	want(t, "alice asks to play a film", first.ask(home, "POST", "/emby/Items/6/PlaybackInfo", "X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)
	first.stop()
	said(t, "stopping", first, `msg="state written"`, "file="+file, "remembered=1", "msg=remembered", "client="+home, "user=alice", "for=1h0m0s", "playing=1")

	raw, err := os.ReadFile(file) //nolint:gosec // G304: the file this test had the gate write
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), home) || !strings.Contains(string(raw), "alice") || !strings.Contains(string(raw), `"playing":{"6":`) || strings.Contains(string(raw), alice) {
		t.Errorf("the state file should name alice at her address with the film she is playing, and hold no key: %s", raw)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the state file is %v (%v), want it readable by its owner alone", info.Mode().Perm(), err)
	}

	first.clock.pass(3 * time.Minute)
	second := first.again(o)
	said(t, "starting again", second, `msg="state read"`, "file="+file, "remembered=1", "aged_out=0", "msg=remembered", "client="+home, "user=alice", "for=57m0s", "playing=1")
	want(t, "alice's film, after a restart", second.ask(home, "GET", segment), http.StatusOK, "alice", gate.FromMemory)
	if !strings.Contains(second.last(), `why="user playing"`) {
		t.Errorf("the pass after a restart is not put down to what she is playing: %s", second.last())
	}
	want(t, "a picture, after a restart", second.ask(home, "GET", picture), http.StatusOK, "alice", gate.FromMemory)
	if !strings.Contains(second.last(), `why="user ip"`) {
		t.Errorf("the picture after a restart is not put down to her address: %s", second.last())
	}
	want(t, "another film, after a restart", second.ask(home, "GET", "/emby/videos/7/hls1/main/900.ts"), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "a stranger, after a restart", second.ask(stranger, "GET", segment), http.StatusUnauthorized, "", "")

	// ten minutes after her key, not after the restart
	first.clock.pass(8 * time.Minute)
	want(t, "alice's address, eleven minutes after her key", second.ask(home, "GET", segment), http.StatusUnauthorized, "", gate.FromMemory)

	// a start after her hour is up says she aged out, and remembers nobody
	first.clock.pass(time.Hour)
	late := first.again(o)
	said(t, "starting an hour on", late, `msg="state read"`, "remembered=0", "aged_out=1")
	if strings.Contains(late.decisions.String(), "msg=remembered") || strings.Contains(late.decisions.String(), alice) {
		t.Errorf("an hour on someone is still named, or a key is logged: %s", late.decisions.String())
	}

	// a file that cannot be read is a warning and a start with nothing remembered
	if err := os.WriteFile(file, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	third := first.again(o)
	want(t, "a stranger, after a file that cannot be read", third.ask(stranger, "GET", segment), http.StatusOK, "", "")
	if !strings.Contains(third.log.String(), "could not be read") {
		t.Errorf("nothing was said of the state file that could not be read: %s", third.log.String())
	}

	// and one that cannot be written is said once, and stops nothing
	nowhere := first.again(gate.Options{Bypass: 10 * time.Minute, State: filepath.Join(t.TempDir(), "no", "such", "folder", "state.json")})
	want(t, "alice, with nowhere to write", nowhere.ask(home, "GET", items+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
	nowhere.stop()
	nowhere.stop()
	if got := strings.Count(nowhere.log.String(), "could not be written"); got != 1 {
		t.Errorf("a state file that cannot be written was warned of %d times, want once: %s", got, nowhere.log.String())
	}
}

// A state file written before the gate kept what each address is playing says who is signed in and no more. So for the grace a signed-in
// address is passed a player's paths as it used to be, and what it fetches is taken as what it is playing: a film on through an upgrade goes
// on. A stranger gets nothing, and with no grace neither does anyone.
func TestAStateFileFromBeforeWhatIsPlayingWasKept(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "state.json")
	o := gate.Options{Bypass: 30 * time.Minute, Grace: 10 * time.Minute, RememberName: time.Hour, State: file}

	// as 0.3 wrote it: alice's key was accepted a minute ago
	old := func(s *stood) {
		at := s.clock.Now().Add(-time.Minute)

		raw := `{"addresses":{"` + home + `":{"user":"alice","at":"` + at.Format(time.RFC3339) + `","until":"` + at.Add(time.Hour).Format(time.RFC3339) + `"}}}`
		if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	first := stand(t, gate.Options{})
	old(first)

	s := first.again(o)
	want(t, "alice's film, just after the upgrade", s.ask(home, "GET", segment), http.StatusOK, "alice", gate.FromMemory)
	if !strings.Contains(s.last(), `why="just started"`) {
		t.Errorf("the film on through an upgrade is not passed for the start: %s", s.last())
	}
	want(t, "a stranger, just after the upgrade", s.ask(stranger, "GET", segment), http.StatusUnauthorized, "", "")

	s.clock.pass(11 * time.Minute)
	want(t, "alice's film, after the grace", s.ask(home, "GET", segment), http.StatusOK, "alice", gate.FromMemory)
	if !strings.Contains(s.last(), `why="user playing"`) {
		t.Errorf("the film on through an upgrade is not kept as what is playing: %s", s.last())
	}
	want(t, "another film, after the grace", s.ask(home, "GET", "/emby/videos/7/hls1/main/900.ts"), http.StatusUnauthorized, "", gate.FromMemory)

	// the file written since says what is playing, so the next start has nothing to learn
	s.stop()
	next := s.again(o)
	want(t, "another film, just after a second start", next.ask(home, "GET", "/emby/videos/7/hls1/main/900.ts"), http.StatusUnauthorized, "", gate.FromMemory)
	want(t, "alice's film, after a second start", next.ask(home, "GET", segment), http.StatusOK, "alice", gate.FromMemory)

	old(next)
	o.Grace = 0
	want(t, "alice's film, with no grace", next.again(o).ask(home, "GET", segment), http.StatusUnauthorized, "", gate.FromMemory)
}

// said fails the test unless everything given is among what the gate wrote of its decisions.
func said(t *testing.T, when string, s *stood, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if !strings.Contains(s.decisions.String(), part) {
			t.Errorf("%s: %s is not said: %s", when, part, s.decisions.String())
		}
	}
}

// Whatever a viewer sends under the gate's own header names does not survive a pass: both headers are on every pass, empty when nobody is
// named. A name is made fit for a header.
func TestTheNameHeadersAreTheGatesAlone(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{})
	odd := s.emby.Viewer("eve\r\nX-Injected: yes", "eves-laptop")

	got := s.ask(stranger, "GET", webApp, gate.UserHeader, "admin", gate.UserFromHeader, gate.FromKey)
	if values := got.header.Values(gate.UserHeader); len(values) != 1 || values[0] != "" {
		t.Errorf("a pass that names nobody has %s: %q, want it there and empty", gate.UserHeader, values)
	}
	if values := got.header.Values(gate.UserFromHeader); len(values) != 1 || values[0] != "" {
		t.Errorf("a pass that names nobody has %s: %q, want it there and empty", gate.UserFromHeader, values)
	}

	got = s.ask(stranger, "GET", items+"?api_key="+odd)
	if name := got.header.Get(gate.UserHeader); name != "eve  X-Injected: yes" || got.header.Get("X-Injected") != "" {
		t.Errorf("a name with a line break in it became %q", name)
	}
}

// Where a request came from is the last address in X-Forwarded-For that is not a trusted proxy's: anything before it is the sender's own word.
func TestWhereARequestCameFrom(t *testing.T) {
	t.Parallel()

	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("2001:db8::/32")}

	for name, c := range map[string]struct {
		trusted   []netip.Prefix
		forwarded []string
		want      string
	}{
		"one address":                      {nil, []string{"203.0.113.9"}, "203.0.113.9"},
		"the sender's own word first":      {nil, []string{"1.2.3.4, 203.0.113.9"}, "203.0.113.9"},
		"two headers":                      {nil, []string{"1.2.3.4", "203.0.113.9"}, "203.0.113.9"},
		"behind a trusted proxy":           {trusted, []string{"1.2.3.4, 203.0.113.9, 10.1.2.3"}, "203.0.113.9"},
		"behind two":                       {trusted, []string{"203.0.113.9, 2001:db8::1, 10.1.2.3"}, "203.0.113.9"},
		"an untrusted proxy is the client": {nil, []string{"203.0.113.9, 10.1.2.3"}, "10.1.2.3"},
		"an IPv4 address written as IPv6":  {trusted, []string{"203.0.113.9, ::ffff:10.1.2.3"}, "203.0.113.9"},
		"nothing but trusted proxies":      {trusted, []string{"10.9.9.9, 10.1.2.3"}, "192.0.2.1"},
		"not an address":                   {nil, []string{"203.0.113.9, unknown"}, "192.0.2.1"},
		"no header":                        {nil, nil, "192.0.2.1"},
	} {
		s := stand(t, gate.Options{Trusted: c.trusted})

		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		r.Header.Set("X-Forwarded-Method", "GET")
		r.Header.Set("X-Forwarded-Uri", items)
		for _, line := range c.forwarded {
			r.Header.Add("X-Forwarded-For", line)
		}
		s.gate.ServeHTTP(httptest.NewRecorder(), r)

		if !strings.Contains(s.last(), "client="+c.want+" ") {
			t.Errorf("%s: want client=%s in: %s", name, c.want, s.last())
		}
	}
}

// A proxy that does not say which request it asks about gets nothing passed on a path's account: the gate's own path is not the viewer's. A
// key in a header still counts, and the log says once what the proxy should send. nginx's names for the two headers are read as well.
func TestAProxyThatDoesNotSayWhatWasAskedFor(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{})
	alice := s.emby.Viewer("alice", "alices-phone")

	silent := func(headers ...string) answer {
		// the proxy's own request is for a path that would be open if it were the viewer's
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, webApp, http.NoBody)
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}

		w := httptest.NewRecorder()
		s.gate.ServeHTTP(w, r)

		return answered(w)
	}

	want(t, "nothing said, no key", silent(), http.StatusUnauthorized, "", "")
	want(t, "only the method said", silent("X-Forwarded-Method", "GET"), http.StatusUnauthorized, "", "")
	want(t, "only the address said", silent("X-Forwarded-Uri", webApp), http.StatusUnauthorized, "", "")
	want(t, "nothing said, a key in a header", silent("X-Emby-Token", alice), http.StatusOK, "alice", gate.FromKey)

	if n := strings.Count(s.log.String(), "did not say which request"); n != 1 {
		t.Errorf("the log says what the proxy should send %d times, want once: %s", n, s.log.String())
	}

	want(t, "said nginx's way", silent("X-Original-Method", "GET", "X-Original-URI", webApp), http.StatusOK, "alice", gate.FromMemory)
	want(t, "a whole url", silent("X-Forwarded-Method", "GET", "X-Forwarded-Uri", "https://emby.example.net"+items+"?api_key="+alice), http.StatusOK, "alice", gate.FromKey)
}

// The health check answers whatever state the server is in, and is the one path of the gate's own that is not a proxy's question.
func TestTheHealthCheck(t *testing.T) {
	t.Parallel()

	s := stand(t, gate.Options{})
	s.emby.Close()

	w := httptest.NewRecorder()
	s.gate.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", http.NoBody))

	if w.Code != http.StatusOK || w.Body.String() != "ok\n" {
		t.Errorf("/healthz = %d %q, want 200 ok", w.Code, w.Body.String())
	}
	if s.decisions.String() != "" {
		t.Errorf("the health check was logged as a decision: %s", s.decisions.String())
	}
}
