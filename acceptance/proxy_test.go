//go:build acceptance

package acceptance_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The reason the program exists, checked against the real server: asked directly, it hands over what is at each of these paths to anyone, with
// no key or with a made-up one. When this fails the server has started checking, and the plug-in's README wants changing.
func TestTheServerAnswersItsUncheckedPathsWithoutAKey(t *testing.T) {
	live(t)

	for _, path := range unchecked(t) {
		for what, address := range map[string]string{"no key": path, "a made-up key": as(t).inAddress(path, madeUp)} {
			if got := ask(t, server, http.MethodGet, address); got.status != http.StatusOK || !handedOver(path, got) {
				t.Errorf("%s with %s, asked of the server itself: %d and %d bytes, want what is there. If the server now checks this path, take it out of the plug-in's README", path, what, got.status, len(got.body))
			}
		}
	}

	// and it does check keys elsewhere, which is what makes it possible to ask it
	if got := ask(t, server, http.MethodGet, as(t).inAddress(as(t).list, madeUp)); got.status != http.StatusUnauthorized {
		t.Errorf("the server's own answer to a made-up key on %s: %d, want 401", as(t).list, got.status)
	}
}

// Through the proxy a viewer gets what their key entitles them to and a stranger gets nothing: what the server would have handed over, and the
// rest of the API alike. The key counts wherever an app puts it.
func TestThroughTheProxyAKeyIsNeeded(t *testing.T) {
	live(t)
	// no passing for the address alone: some of these paths are ones an app in use asks for bare, and this address is about to be signed in from
	gate(t, "--bypass-for", "0")

	// signing in goes through the proxy too: it is one of the paths that need no key
	key := signIn(t, proxy, viewer, "acceptance-phone")
	s := as(t)

	type asked struct {
		address string
		headers []string
		status  int
	}

	for _, path := range unchecked(t) {
		cases := map[string]asked{
			"no key":                           {path, nil, http.StatusUnauthorized},
			"a made-up key":                    {s.inAddress(path, madeUp), nil, http.StatusUnauthorized},
			"a made-up key in a header":        {path, s.withKey(madeUp), http.StatusUnauthorized},
			"the key in the address":           {s.inAddress(path, key), nil, http.StatusOK},
			"the key in a header":              {path, s.withKey(key), http.StatusOK},
			"a made-up header over a real key": {s.inAddress(path, key), s.withKey(madeUp), http.StatusUnauthorized},
		}

		// a name in capitals is a key only to a server that reads it so
		cases["the key in the address, capitals"] = asked{path + "?" + strings.ToUpper(s.param) + "=" + key, nil, http.StatusUnauthorized}
		if s.anyCase {
			cases["the key in the address, capitals"] = asked{path + "?" + strings.ToUpper(s.param) + "=" + key, nil, http.StatusOK}
		}

		if s.signIn != "" {
			cases["the key in the sign-in header"] = asked{path, []string{s.signIn, identity(t, "acceptance-phone") + `, Token="` + key + `"`}, http.StatusOK}
		}

		if s.cookie != "" {
			cases["the key in the web app's cookie"] = asked{path, []string{"Cookie", "theme=dark; " + s.cookie + "=" + key}, http.StatusOK}
			cases["a made-up cookie"] = asked{path, []string{"Cookie", s.cookie + "=" + madeUp}, http.StatusUnauthorized}
			cases["a made-up cookie beside the key"] = asked{path, append(s.withKey(key), "Cookie", s.cookie+"="+madeUp), http.StatusUnauthorized}
		}

		for what, c := range cases {
			got := ask(t, proxy, http.MethodGet, c.address, c.headers...)
			if got.status != c.status {
				t.Errorf("%s, %s: %d, want %d", path, what, got.status, c.status)
			}
			if (got.status == http.StatusOK) != handedOver(path, got) {
				t.Errorf("%s, %s: answered %d, and what is there was handed over: %v", path, what, got.status, handedOver(path, got))
			}
		}
	}

	if got := ask(t, proxy, http.MethodGet, s.list); got.status != http.StatusUnauthorized {
		t.Errorf("%s, no key: %d, want 401", s.list, got.status)
	}
	if got := ask(t, proxy, http.MethodGet, s.inAddress(s.named, key)); got.status != http.StatusOK || !strings.Contains(got.body, s.thing) {
		t.Errorf("what the server holds, the key: %d, want it to name %s", got.status, s.thing)
	}
}

// What needs no key still works through the proxy with none: the web app loads, an app finds the server, and a browser's question before a
// request from another site is answered.
func TestThroughTheProxyTheOpenPathsNeedNoKey(t *testing.T) {
	live(t)
	gate(t)

	if got := ask(t, proxy, http.MethodGet, as(t).page); got.status != http.StatusOK || !strings.Contains(strings.ToLower(got.body), "<html") {
		t.Errorf("the web app: %d, want its page", got.status)
	}

	got := ask(t, proxy, http.MethodGet, as(t).public)

	// Audiobookshelf calls its version by another name
	var info struct {
		Version       string
		ServerVersion string `json:"serverVersion"`
	}
	if err := json.Unmarshal([]byte(got.body), &info); got.status != http.StatusOK || err != nil || info.Version+info.ServerVersion == "" {
		t.Errorf("the server's version: %d %q (%v)", got.status, got.body, err)
	}

	// Audiobookshelf answers this only for its phone app's address, and only about a book's pages and its cover
	preflight, origin := as(t).list, "https://app.example.net"
	if kind == "audiobookshelf" {
		preflight, origin = "/api/items/"+book(t)+"/ebook", "capacitor://localhost"
	}

	// a setup can do without this one, so strict it needs a key
	got = ask(t, proxy, http.MethodOptions, preflight, "Origin", origin, "Access-Control-Request-Method", "GET")
	if answered := got.status < http.StatusMultipleChoices; answered == strict {
		t.Errorf("a browser's question before a request, strict %v: %d", strict, got.status)
	}

	if got := ask(t, proxy, http.MethodGet, "/"); got.status >= http.StatusBadRequest {
		t.Errorf("the front door: %d, want the web app or the way to it", got.status)
	}
}

// However a path is spelled, nothing at it comes through the proxy without a key. The server itself reads many of these spellings as the same
// place, which is why only the plain one is ever matched against the list of open paths.
func TestNoSpellingOfAPathGetsPastWithoutAKey(t *testing.T) {
	live(t)
	// no passing for an address that has just started: some of these paths are ones an app in use asks for bare
	gate(t, "--bypass-for", "0")

	// the first is a subtitle or a cover and the last, but on Emby, the film or the book itself
	listed := unchecked(t)

	for _, plain := range []string{listed[0], listed[len(listed)-1]} {
		first, second := strings.Split(plain, "/")[1], strings.Split(plain, "/")[3]

		read := 0
		for _, spelled := range []string{
			plain,
			strings.ToLower(plain),
			strings.ToUpper(plain),
			"/emby" + plain,
			"/mediabrowser" + plain,
			"/emby/emby" + plain,
			"/audiobookshelf" + plain,
			"/AUDIOBOOKSHELF" + plain,
			"/audiobookshelf/audiobookshelf" + plain,
			"/" + plain,
			strings.Replace(plain, "/"+second, "//"+second, 1),
			strings.Replace(plain, "/"+second, "/./"+second, 1),
			strings.Replace(plain, "/"+second, "/x/../"+second, 1),
			strings.Replace(plain, "/"+second, "/%"+strconv.FormatInt(int64(second[0]), 16)+second[1:], 1),
			strings.Replace(plain, "/"+first, "/%"+strconv.FormatInt(int64(first[0]), 16)+first[1:], 1),
			strings.Replace(plain, "/"+second, "%2F"+second, 1),
			plain + "/",
			plain + ".json",
			plain + ";x=1",
			"/web/.." + plain,
			"/web/%2e%2e" + plain,
			"/web/%2E%2E" + plain,
			"/web/..%2f" + plain[1:],
			"/web/index.html/.." + plain,
			"/web/./.." + plain,
			"/emby/web/.." + plain,
			"/System/Info/Public/../../.." + plain,
			"/Users/Public/../.." + plain,
			"/health/.." + plain,
			`/web\..` + strings.ReplaceAll(plain, "/", `\`),
			"/web/..;" + plain,
		} {
			// asked of the server itself, to count the spellings it reads as the same place
			if direct, err := request(t, server, http.MethodGet, spelled, ""); err == nil && handedOver(plain, direct) {
				read++
			}

			got, err := request(t, proxy, http.MethodGet, spelled, "")
			if err != nil {
				// a proxy that hangs up on a spelling has not let it through
				continue
			}
			if got.status == http.StatusOK || handedOver(plain, got) {
				t.Errorf("%s came through the proxy with no key: %d and %d bytes", spelled, got.status, len(got.body))
			}
		}

		if read < as(t).spellings {
			t.Errorf("the server itself read %d spellings of %s as the same place: the test wants at least %d that would work without the program", read, plain, as(t).spellings)
		}
		t.Logf("the server itself reads %d spellings of %s as the same place", read, plain)
	}
}

// Watching, nothing is refused: the subtitle comes through with no key, as it would without the program, and the decision says it would
// have been refused and that no key was found.
func TestWatchingRefusesNothing(t *testing.T) {
	live(t)
	// no passing for an address that has just started, which would be a pass and not a refusal let through
	g := gate(t, "--watch", "--bypass-grace", "0")

	path := unchecked(t)[0]

	if got := ask(t, proxy, http.MethodGet, path); got.status != http.StatusOK || !handedOver(path, got) {
		t.Errorf("%s with no key, watching: %d, want it passed", path, got.status)
	}

	var line string
	for each := range strings.SplitSeq(g.decisions.String(), "\n") {
		if strings.Contains(each, "path="+path) {
			line = each
		}
	}

	for _, part := range []string{`msg="would refuse"`, `why="no key"`, "key=nowhere", "method=GET"} {
		if !strings.Contains(line, part) {
			t.Errorf("the decision lacks %s: %s", part, line)
		}
	}
}

// accessLine is the fields of one line of Traefik's access log this suite reads.
type accessLine struct {
	RequestPath      string
	DownstreamStatus int
	// OriginStatus is the server's own answer, and 0 for a request that never reached it
	OriginStatus int
	User         string `json:"request_X-Cross-Check-Auth-User"`
	From         string `json:"request_X-Cross-Check-Auth-User-From"`
	// RefusedFrom is what a refusal itself said of the address, which nothing a request sends can set
	RefusedFrom string `json:"downstream_X-Cross-Check-Auth-User-From"`
}

// accessLog is Traefik's access log for requests to a path.
func accessLog(t *testing.T, path string) []accessLine {
	t.Helper()

	var lines []accessLine
	for each := range strings.SplitSeq(docker(t, "logs", proxyContainer), "\n") {
		var line accessLine
		if json.Unmarshal([]byte(each), &line) == nil && line.RequestPath == path {
			lines = append(lines, line)
		}
	}

	return lines
}

// The proxy's own access log names who is signed in: the name a pass is answered with is copied onto the request, and Traefik logs it there.
// A request with no key is put down to whoever last signed in from its address, and says the name is from memory.
func TestTheProxyLogsWhoIsSignedIn(t *testing.T) {
	live(t)
	gate(t)

	key := signIn(t, proxy, viewer, "acceptance-laptop")

	// paths no other test asks for, so the lines found are this test's
	keyed, keyless := as(t).cheap, as(t).file

	// a name the request brings with it is thrown away: only the program's word reaches the log and the server
	if got := ask(t, proxy, http.MethodGet, keyed, append(as(t).withKey(key), "X-Cross-Check-Auth-User", "mallory", "X-Cross-Check-Auth-User-From", "key")...); got.status != http.StatusOK {
		t.Fatalf("%s with the key: %d", keyed, got.status)
	}
	if got := ask(t, proxy, http.MethodGet, keyless, "X-Cross-Check-Auth-User", "mallory", "X-Cross-Check-Auth-User-From", "key"); got.status != http.StatusOK {
		t.Fatalf("%s with no key: %d", keyless, got.status)
	}

	// Traefik writes its log a moment after it answers
	var withKey, without []accessLine
	for range 50 {
		if withKey, without = accessLog(t, keyed), accessLog(t, keyless); len(withKey) > 0 && len(without) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if len(withKey) == 0 || withKey[len(withKey)-1].User != viewer || withKey[len(withKey)-1].From != "key" {
		t.Errorf("the access log for the request with a key: %+v, want it put down to %s by its key", withKey, viewer)
	}
	if len(without) == 0 || without[len(without)-1].User != viewer || without[len(without)-1].From != "memory" {
		t.Errorf("the access log for the request with no key: %+v, want it put down to %s from memory", without, viewer)
	}
}

// A refusal in the proxy's log says whether the address is a known one, which is what tells a signed-in user's app from a stranger. The names
// on the request's side of a refused line are whatever the request brought, so the answer's side is the one to read.
func TestTheProxyLogsWhetherARefusalIsFromAKnownAddress(t *testing.T) {
	live(t)
	gate(t)

	// addresses no other test asks for, so the lines found are this test's
	stranger, known := as(t).cheap+"?refused=stranger", as(t).cheap+"?refused=known"

	if got := ask(t, proxy, http.MethodGet, stranger, "X-Cross-Check-Auth-User", viewer, "X-Cross-Check-Auth-User-From", "memory"); got.status != http.StatusUnauthorized {
		t.Fatalf("%s with no key, before anyone signed in: %d", stranger, got.status)
	}

	key := signIn(t, proxy, viewer, "acceptance-laptop")
	if got := ask(t, proxy, http.MethodGet, as(t).cheap, as(t).withKey(key)...); got.status != http.StatusOK {
		t.Fatalf("with the key: %d", got.status)
	}
	if got := ask(t, proxy, http.MethodGet, known); got.status != http.StatusUnauthorized {
		t.Fatalf("%s with no key, after signing in: %d", known, got.status)
	}

	// Traefik writes its log a moment after it answers
	var before, after []accessLine
	for range 50 {
		if before, after = accessLog(t, stranger), accessLog(t, known); len(before) > 0 && len(after) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	if len(before) == 0 || before[len(before)-1].DownstreamStatus != http.StatusUnauthorized || before[len(before)-1].RefusedFrom != "" {
		t.Errorf("the access log for a refusal before anyone signed in: %+v, want a 401 that says nothing of the address, whatever the request claimed", before)
	}
	if len(after) == 0 || after[len(after)-1].DownstreamStatus != http.StatusUnauthorized || after[len(after)-1].RefusedFrom != "memory" {
		t.Errorf("the access log for a refusal after signing in: %+v, want a 401 that says the address is known from memory", after)
	}
}

// A path an app in use asks for with no key reaches the server only from an address a key was just accepted from. Before that it is refused
// like any other, so a stranger gets nowhere with it.
func TestAnAppInUseIsPassedWithoutItsKey(t *testing.T) {
	live(t)
	if len(as(t).bypass) == 0 {
		t.Skip("this kind of server lists no such path")
	}
	// no grace after starting, which would pass the stranger too
	gate(t, "--bypass-grace", "0")

	// the header one of them takes, and none for the rest
	said := func(b [4]string) []string {
		if b[2] == "" {
			return nil
		}

		return b[2:]
	}

	// addresses no other test asks for, so the lines found are this test's
	for _, b := range as(t).bypass {
		if got := ask(t, proxy, b[0], with(b[1], "asked=stranger"), said(b)...); got.status != http.StatusUnauthorized {
			t.Fatalf("%s %s with no key, before anyone signed in: %d", b[0], b[1], got.status)
		}
	}

	key := signIn(t, proxy, viewer, "acceptance-tv")
	if got := ask(t, proxy, http.MethodGet, as(t).cheap, as(t).withKey(key)...); got.status != http.StatusOK {
		t.Fatalf("with the key: %d", got.status)
	}

	// a player is passed only what its address asked to play with a key: signed in, and before that, it is still refused
	if as(t).play != "" {
		for _, b := range append([][4]string{{http.MethodGet, as(t).unplayed}}, as(t).bypass...) {
			if got := ask(t, proxy, b[0], with(b[1], "asked=unplayed"), said(b)...); got.status != http.StatusUnauthorized {
				t.Errorf("%s %s with no key, signed in and before asking to play it: %d, want 401", b[0], b[1], got.status)
			}
		}

		// the server's answer is not the point: the gate goes by a key it accepts asking
		ask(t, proxy, http.MethodPost, as(t).play, as(t).withKey(key)...)

		if got := ask(t, proxy, http.MethodGet, with(as(t).unplayed, "asked=other")); got.status != http.StatusUnauthorized {
			t.Errorf("GET %s with no key, a film nobody asked to play: %d, want 401", as(t).unplayed, got.status)
		}
	}

	for _, b := range as(t).bypass {
		ask(t, proxy, b[0], with(b[1], "asked=known"), said(b)...)
	}

	for _, b := range as(t).bypass {
		stranger, known := with(b[1], "asked=stranger"), with(b[1], "asked=known")

		// Traefik writes its log a moment after it answers
		var before, after []accessLine
		for range 50 {
			if before, after = accessLog(t, stranger), accessLog(t, known); len(before) > 0 && len(after) > 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}

		if len(before) == 0 || before[len(before)-1].OriginStatus != 0 || before[len(before)-1].RefusedFrom != "" {
			t.Errorf("the access log for %s %s before anyone signed in: %+v, want a request that never reached the server", b[0], b[1], before)
		}
		if len(after) == 0 || after[len(after)-1].OriginStatus == 0 || after[len(after)-1].User != viewer || after[len(after)-1].From != "memory" {
			t.Errorf("the access log for %s %s after signing in: %+v, want a request the server answered, put down to %s from memory", b[0], b[1], after, viewer)
		}
	}
}

// What a setup can do without is passed with no key unless the program is strict, and then refused. Either way a viewer can still sign in
// through the proxy, which the rest of the suite shows by running both ways.
func TestStrictClosesWhatASetupCanDoWithout(t *testing.T) {
	live(t)
	g := gate(t)

	for _, o := range as(t).optional {
		method, path := o[0], o[1]
		// an address no other test asks for, so the line found is this one's
		address := path + "?asked=optional"

		got := ask(t, proxy, method, address)

		// the program writes its decision a moment after it answers
		var line string
		for range 50 {
			for each := range strings.SplitSeq(g.decisions.String(), "\n") {
				if strings.Contains(each, "method="+method) && strings.Contains(each, "path="+path+" ") {
					line = each
				}
			}
			if line != "" {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}

		switch {
		case strict && (got.status != http.StatusUnauthorized || !strings.Contains(line, "msg=refuse") || !strings.Contains(line, `why="no key"`)):
			t.Errorf("strict, %s %s with no key: %d and %q, want it refused for having no key", method, path, got.status, line)
		case !strict && (!strings.Contains(line, "msg=pass") || !strings.Contains(line, `why="open path"`)):
			t.Errorf("not strict, %s %s with no key: %d and %q, want it passed as an open path", method, path, got.status, line)
		}
	}

	if key := signIn(t, proxy, viewer, "acceptance-strict"); key == "" {
		t.Error("signing in through the proxy gave no key")
	}
}

// A rule is opened and closed by its name, the same name on every kind of server. Strict, a ping that was opened is still passed and the rest
// of what strict closes is not. What an app asks before sign-in, once closed, needs a key like any other path.
func TestARuleIsOpenedAndClosedByName(t *testing.T) {
	live(t)
	gate(t, "--strict", "--open", "ping", "--close", "before-sign-in")
	s := as(t)

	for _, path := range s.ping {
		if got := ask(t, proxy, http.MethodGet, path); got.status == http.StatusUnauthorized {
			t.Errorf("%s with no key, strict with ping opened: %d, want it passed", path, got.status)
		}
	}

	for _, o := range s.optional {
		if slices.Contains(s.ping, o[1]) {
			continue
		}
		if got := ask(t, proxy, o[0], o[1]); got.status != http.StatusUnauthorized {
			t.Errorf("%s %s with no key, strict: %d, want 401 since only ping was opened", o[0], o[1], got.status)
		}
	}

	if got := ask(t, proxy, http.MethodGet, s.public); got.status != http.StatusUnauthorized {
		t.Errorf("%s with no key, closed by name: %d, want 401", s.public, got.status)
	}

	// signing in was not closed, and a key opens what was
	key := signIn(t, proxy, viewer, "acceptance-names")
	if got := ask(t, proxy, http.MethodGet, s.public, s.withKey(key)...); got.status != http.StatusOK {
		t.Errorf("%s with the key, closed by name: %d, want 200", s.public, got.status)
	}
}

// A plug-in's settings page lives in the web app's folder, and the server hands it to anyone. Through the proxy a stranger is refused it, while
// the web app's own files stay open, since nobody could sign in without them.
func TestAPlugInPageIsNotForStrangers(t *testing.T) {
	live(t)
	if kind == "audiobookshelf" {
		t.Skip("this kind of server has no plug-ins")
	}
	// no grace after starting, which would pass the stranger too
	gate(t, "--bypass-grace", "0")

	page := as(t).api + "/web/ConfigurationPage?name=no-plug-in-by-this-name"

	if got := ask(t, server, http.MethodGet, page); got.status == http.StatusUnauthorized {
		t.Errorf("%s asked of the server itself with no key: %d. If the server now checks this path, say so in the plug-in's README", page, got.status)
	}
	if got := ask(t, proxy, http.MethodGet, page); got.status != http.StatusUnauthorized {
		t.Errorf("%s through the proxy with no key, before anyone signed in: %d, want 401", page, got.status)
	}
	if got := ask(t, proxy, http.MethodGet, as(t).api+"/web/index.html"); got.status != http.StatusOK {
		t.Errorf("the web app's front page through the proxy with no key: %d, want 200", got.status)
	}
}

// lent is a key of the viewer's and the way to take it away, asked of the server itself so the program is told nothing. Emby and Jellyfin cancel
// a key when its user signs out. Audiobookshelf does not: a key from signing in lives out its hour, so there it is an API key, deleted.
func lent(t *testing.T) (key string, takeAway func()) {
	t.Helper()

	s := as(t)

	if kind != "audiobookshelf" {
		key = signIn(t, proxy, viewer, "acceptance-tablet")

		return key, func() {
			if got, err := request(t, server, http.MethodPost, s.api+"/Sessions/Logout", "", append(s.withKey(key), "Content-Length", "0")...); err != nil || got.status >= http.StatusBadRequest {
				t.Fatalf("signing out: %d (%v)", got.status, err)
			}
		}
	}

	var users struct {
		Users []struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"users"`
	}
	asAdmin(t, "/api/users", &users)

	var id string
	for _, u := range users.Users {
		if u.Username == viewer {
			id = u.ID
		}
	}

	got, err := request(t, server, http.MethodPost, "/api/api-keys", `{"name":"cross-check-auth acceptance","isActive":true,"userId":"`+id+`"}`, s.withKey(adminKey)...)
	if err != nil || got.status != http.StatusOK {
		t.Fatalf("making an API key for %s: %d %s (%v)", viewer, got.status, got.body, err)
	}

	var made struct {
		APIKey struct {
			ID     string `json:"id"`
			APIKey string `json:"apiKey"`
		} `json:"apiKey"`
	}
	if err := json.Unmarshal([]byte(got.body), &made); err != nil || made.APIKey.APIKey == "" {
		t.Fatalf("making an API key for %s gave none: %v", viewer, err)
	}

	return seen(made.APIKey.APIKey), func() {
		if got, err := request(t, server, http.MethodDelete, "/api/api-keys/"+made.APIKey.ID, "", s.withKey(adminKey)...); err != nil || got.status >= http.StatusBadRequest {
			t.Fatalf("deleting the API key: %d (%v)", got.status, err)
		}
	}
}

// A key taken away stops working once it is forgotten, and not before: that wait is the price of answering from memory.
func TestAKeyTakenAwayStopsWorking(t *testing.T) {
	live(t)
	// no passing for the address alone, which has just had a key accepted from it
	gate(t, "--remember", "3s", "--bypass-for", "0")

	key, takeAway := lent(t)
	s := as(t)
	path := unchecked(t)[0]

	if got := ask(t, proxy, http.MethodGet, s.inAddress(s.list, key)); got.status != http.StatusOK {
		t.Fatalf("the key, fresh: %d", got.status)
	}

	takeAway()

	if got := ask(t, proxy, http.MethodGet, s.inAddress(path, key)); got.status != http.StatusOK {
		t.Errorf("the key just after it was taken away: %d, want it remembered a little longer", got.status)
	}

	time.Sleep(4 * time.Second)

	if got := ask(t, proxy, http.MethodGet, s.inAddress(path, key)); got.status != http.StatusUnauthorized {
		t.Errorf("the key once it is forgotten: %d, want 401", got.status)
	}
}

// Made-up keys do not become a flood of questions to the server: after a few the address is turned away unasked.
func TestMadeUpKeysAreTurnedAway(t *testing.T) {
	live(t)
	g := gate(t, "--tries", "4")

	items := as(t).list

	for i := range 4 {
		if got := ask(t, proxy, http.MethodGet, as(t).inAddress(items, "made-up-key-"+strconv.Itoa(i))); got.status != http.StatusUnauthorized {
			t.Fatalf("made-up key %d: %d, want 401", i, got.status)
		}
	}

	for i := 4; i < 12; i++ {
		if got := ask(t, proxy, http.MethodGet, as(t).inAddress(items, "made-up-key-"+strconv.Itoa(i))); got.status != http.StatusTooManyRequests {
			t.Errorf("made-up key %d: %d, want 429", i, got.status)
		}
	}

	if asked := strings.Count(g.decisions.String(), "asked=true"); asked != 4 {
		t.Errorf("the server was asked about %d of 12 made-up keys, want 4", asked)
	}
}

// device is the server's record of a device, as an administrator sees it.
type device struct {
	Name, AppName, AppVersion string
}

// devices is the server's record of every device, by the id an app gave for it. Jellyfin lists that as the device's Id; Emby gives a device an id
// of its own, and lists the app's beside it.
func devices(t *testing.T) map[string]device {
	t.Helper()

	var listed struct {
		Items []struct {
			device

			ID       string `json:"Id"`
			Reported string `json:"ReportedDeviceId"`
		}
	}
	asAdmin(t, as(t).api+"/Devices", &listed)

	out := map[string]device{}
	for _, d := range listed.Items {
		id := d.Reported
		if id == "" {
			id = d.ID
		}
		out[id] = d.device
	}

	return out
}

// Trying a viewer's key leaves the server's record of their device as it was: the server rewrites that record from whatever a request with
// the key says of itself, so the program sends it the key and nothing else. Requests that claim to be another app on another device, with
// alice's key, would otherwise rename her device. The program is asked as the proxy asks it, and not through the proxy, so that its own question
// is the only request with the key the server sees.
func TestTryingAKeyLeavesTheDeviceAlone(t *testing.T) {
	live(t)
	if kind == "audiobookshelf" {
		t.Skip("this kind of server keeps no record of a device that a request could rewrite")
	}
	g := gate(t, "--remember", "1s")

	key := signIn(t, proxy, viewer, "acceptance-television")
	before := devices(t)

	if _, recorded := before["acceptance-television"]; !recorded {
		t.Fatalf("the server has no record of the device just signed in on: %v", before)
	}

	for i := range 3 {
		for _, headers := range [][]string{
			{as(t).signIn, as(t).scheme + ` Client="Another App", Device="Another Device", DeviceId="another-device", Version="9.9", Token="` + key + `"`},
			append(as(t).withKey(key), "X-Emby-Client", "Another App", "X-Emby-Device-Name", "Another Device", "X-Emby-Device-Id", "another-device", "X-Emby-Client-Version", "9.9"),
		} {
			asked := slices.Concat(headers, []string{"X-Forwarded-Method", "GET", "X-Forwarded-Uri", as(t).api + "/Items?X-Emby-Device-Name=Another+Device&DeviceId=another-device&try=" + strconv.Itoa(i)})
			if got := ask(t, "http://"+listen, http.MethodGet, "/", asked...); got.status != http.StatusOK {
				t.Fatalf("the key was refused: %d", got.status)
			}
		}
		time.Sleep(1100 * time.Millisecond)
	}

	if tried := strings.Count(g.decisions.String(), "asked=true"); tried < 3 {
		t.Fatalf("the server was asked about the key %d times, want it asked afresh each round", tried)
	}

	after := devices(t)
	if after["acceptance-television"] != before["acceptance-television"] {
		t.Errorf("the device's record changed from %+v to %+v", before["acceptance-television"], after["acceptance-television"])
	}
}

// When the server stops answering, a key it has not judged is refused with a status that does not tell an app its key is bad, a key in
// memory still passes, and it all recovers when the server does.
func TestWhenTheServerStopsAnswering(t *testing.T) {
	live(t)

	if container == "" {
		t.Skip("no container named to pause")
	}

	gate(t, "--timeout", "1s")

	known := signIn(t, proxy, viewer, "acceptance-known")
	unknown := signIn(t, proxy, viewer, "acceptance-unknown")

	// asked of the program itself, as the proxy asks it: with the server stopped the proxy has nothing to pass a request on to
	asked := func(key string) int {
		return ask(t, "http://"+listen, http.MethodGet, "/", append(as(t).withKey(key), "X-Forwarded-Method", "GET", "X-Forwarded-Uri", as(t).list)...).status
	}

	if got := asked(known); got != http.StatusOK {
		t.Fatalf("the key, while the server answers: %d", got)
	}

	docker(t, "pause", container)

	stopped, remembered := asked(unknown), asked(known)

	docker(t, "unpause", container)

	if stopped != http.StatusServiceUnavailable {
		t.Errorf("a key the server has not judged, while it does not answer: %d, want 503", stopped)
	}
	if remembered != http.StatusOK {
		t.Errorf("a key in memory, while the server does not answer: %d, want 200", remembered)
	}

	// the program holds off asking for a moment after a server did not answer
	time.Sleep(3 * time.Second)

	if got := asked(unknown); got != http.StatusOK {
		t.Errorf("the same key once the server answers again: %d, want 200", got)
	}
}
