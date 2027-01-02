// Package gate answers the one question a proxy asks before it passes a request on: may this one through. It finds the key on the request, has
// the server itself judge it, and answers yes or no. It holds no users and no keys of its own.
package gate

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/katbyte/cross-check-auth/lib/answers"
	"github.com/katbyte/cross-check-auth/lib/plugins"
	"github.com/katbyte/go-kt/httpd"
	"github.com/sirupsen/logrus"
)

// The headers a pass is answered with, for the proxy to copy onto its log line. Both are on every pass, empty when nobody is named, so that
// nothing a viewer sends under these names survives. A refusal carries only UserFromHeader, and only when the address is a known one.
const (
	// UserHeader names who is signed in.
	UserHeader = "X-Cross-Check-Auth-User"
	// UserFromHeader says how the name is known: FromKey or FromMemory.
	UserFromHeader = "X-Cross-Check-Auth-User-From"

	// FromKey is a name the server gave for the key on this request.
	FromKey = "key"
	// FromMemory is the name last confirmed for the request's address, on a request that named nobody itself. It is a guess for the log, and a
	// reason to pass only on a bypass path: see plugins.BypassIP.
	FromMemory = "memory"
)

// DefaultRememberName is how long an address keeps the name last confirmed for it. It is no shorter than DefaultBypass: an address forgotten sooner
// would lose its bypass at a restart.
const DefaultRememberName = 90 * time.Minute

// DefaultBypass is how long after a key was accepted from an address that address may ask a bypass path without one. It is long enough for a film
// left paused: a paused app sends nothing, and on waking some ask for pictures before they next send their key. It was ten minutes, which refused
// a viewer back from an hour's pause; the apps seen doing this are listed with Emby's rules.
const DefaultBypass = 90 * time.Minute

// DefaultGrace is how long after starting with nothing remembered a bypass path is passed without a key from any address.
const DefaultGrace = 10 * time.Minute

// Why a request was passed or refused, as the log and a refusal's body say it.
const (
	whyOpen        = "open path"
	whyUserIP      = "user ip"
	whyPlaying     = "user playing"
	whyNotPlaying  = "not playing"
	whyStarted     = "just started"
	whyAccepted    = "key accepted"
	whyNoKey       = "no key"
	whyRefused     = "key refused"
	whyMalformed   = "malformed key"
	whyTooMany     = "too many refused keys from this address"
	whyUnreachable = "server unreachable"
	whyUnchecking  = "server is not checking keys"
)

// Options are what a Gate is made with.
type Options struct {
	// Kind is the kind of server in front of which the gate stands.
	Kind plugins.Plugin
	// Watch passes every request, and logs what would have been refused.
	Watch bool
	// PassUnreachable passes a request whose key cannot be judged because the server cannot be asked. Unset, it is refused.
	PassUnreachable bool
	// Remember, RememberRefused and Tries are the memory's: see answers.Options.
	Remember        time.Duration
	RememberRefused time.Duration
	Tries           int
	// RememberName is how long an address keeps the name last confirmed for it; 0 is DefaultRememberName.
	RememberName time.Duration
	// Bypass is how long after a key was accepted from an address that address may ask a bypass path without one: see plugins.BypassIP. 0 is never.
	Bypass time.Duration
	// Grace is how long after starting a bypass path is passed without a key from any address, while the gate learns again who is signed in
	// where: an app mid-stream would otherwise lose pieces until its next request with a key. It is skipped when State was read back, unless
	// State is from before it said what was playing: then a signed-in address has the grace for a player's paths. 0 is never.
	Grace time.Duration
	// State is a file that keeps who is signed in at each address, and what they are playing, across restarts: never keys. "" keeps nothing.
	State string
	// Trusted are the proxies between the viewer and the gate whose word on where a request came from is taken.
	Trusted []netip.Prefix
	// Decisions is where each decision is written, one line each. It never sees a key.
	Decisions *logrus.Logger
	// Log is where trouble is written: a server that cannot be asked, a proxy that leaves out what it should say.
	Log *logrus.Logger
	// Now is the clock, for a test; nil is time.Now.
	Now func() time.Time
}

// Gate is the handler a proxy asks.
type Gate struct {
	o    Options
	book *answers.Book

	// started is when the gate was made, and restored whether it read anyone back from the state file. unsure is whether that file was written
	// before the gate kept what each address is playing, so it has that to learn again
	started  time.Time
	restored bool
	unsure   bool

	mu    sync.Mutex
	names map[string]named
	// playing is the items each address asked to play, and when it last did: see plugins.BypassPlaying
	playing map[string]map[string]time.Time
	// unsaved is whether names changed since the state file was written, and unwritable whether writing it has failed
	unsaved    bool
	unwritable bool
	// unsaid is whether the warning about a proxy that names no address has been given
	unsaid bool

	// door is what is known of the server's door, with a lock of its own since it is held while the server is asked: see proven
	doorMu    sync.Mutex
	door      doorState
	doorAgain time.Time
}

// named is the name last confirmed for an address.
type named struct {
	user string
	// at is when a key of theirs was last accepted from the address
	at    time.Time
	until time.Time
}

type doorState int

const (
	// doorUntried is a door not yet seen to refuse a made-up key.
	doorUntried doorState = iota
	// doorChecks is a door that refused one.
	doorChecks
	// doorOpen is a door that took one: nothing it says can be believed.
	doorOpen
)

// New makes a Gate.
func New(o Options) *Gate {
	if o.RememberName <= 0 {
		o.RememberName = DefaultRememberName
	}
	if o.Now == nil {
		o.Now = time.Now
	}

	book := answers.New(answers.Options{Ask: o.Kind.Ask, Remember: o.Remember, RememberRefused: o.RememberRefused, Tries: o.Tries, Now: o.Now})

	g := &Gate{o: o, book: book, names: map[string]named{}, playing: map[string]map[string]time.Time{}, started: o.Now()}
	g.restore()

	return g
}

// Handler is the gate with a health check beside it at /healthz. Every other path is the proxy's question, whatever path the proxy asks it on.
func (g *Gate) Handler() http.Handler {
	mux := http.NewServeMux()
	httpd.Health(mux)
	mux.Handle("/", g)

	return mux
}

// decision is what the gate made of one request.
type decision struct {
	pass   bool
	why    string
	status int
	// bypassed is a pass given with no key, for the address or for what it is playing: see plugins.BypassIP and plugins.BypassPlaying
	bypassed bool
	// listed is how the request's path is listed: "open", "bypass-ip", "bypass-playing", or "" for a path not on the kind's list. rule is the
	// name of the rule it comes under
	listed string
	rule   string
	found  []string
	user   string
	from   string
	asked  bool
}

func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	req, said := original(r)
	if !said {
		g.warnUnsaid()
	}

	client := caller(r, g.o.Trusted)
	d := g.decide(r.Context(), req, client)

	// a request that named nobody itself is put down to whoever was last confirmed at its address
	if d.user == "" {
		if user := g.recallName(client); user != "" {
			d.user, d.from = user, FromMemory
		}
	}

	if d.pass || g.o.Watch {
		w.Header().Set(UserHeader, printable(d.user))
		w.Header().Set(UserFromHeader, d.from)
		w.WriteHeader(http.StatusOK)
	} else {
		// a refusal says whether someone signed in from this address lately, so a log reader can tell a known user's app from a stranger. It
		// does not say who: the answer goes back to whoever asked
		if d.from != "" {
			w.Header().Set(UserFromHeader, d.from)
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(d.status)
		_, _ = w.Write([]byte(d.why + "\n"))
	}

	g.write(req, client, r.UserAgent(), d)
}

// decide is whether a request may pass, and why.
func (g *Gate) decide(ctx context.Context, req *plugins.Request, client string) decision {
	keys := g.o.Kind.Keys(req)
	d := decision{found: keys.Found, status: http.StatusUnauthorized}

	if rule, listed := g.o.Kind.Rule(req); listed {
		d.listed, d.rule = rule.Pass.String(), rule.Name

		switch rule.Pass {
		case plugins.Open:
			d.pass, d.why = true, whyOpen

			// the server is not asked about a key on a path that needs none, but a key already known still says who this is
			if said, known := g.book.Recall(keys); known && !keys.None() && said.What == answers.Accepted {
				g.name(&d, client, said.User)
			}

			return d
		case plugins.BypassPlaying:
			// a player asks these bare. A request that does bring a key has it judged as usual
			if keys.None() {
				g.player(&d, req, client)

				return d
			}
		case plugins.BypassIP:
			// an app in use asks these bare, between requests that carry its key. A request that does bring a key has it judged as usual
			if user := g.lately(client); user != "" && keys.None() {
				d.pass, d.bypassed, d.why = true, true, whyUserIP
				d.user, d.from = user, FromMemory

				return d
			}

			// just started with nobody remembered: an app already mid-stream has had no chance to show its key yet
			if keys.None() && g.starting() {
				d.pass, d.bypassed, d.why = true, true, whyStarted

				return d
			}
		}
	}

	switch {
	case keys.None():
		d.why = whyNoKey

		return d
	case keys.Malformed:
		d.why = whyMalformed

		return d
	}

	// memory first: a key already judged needs nothing of the server, whatever state its door is in
	said, known := g.book.Recall(keys)
	if !known {
		if why, status, err := g.proven(ctx); why != "" {
			if err != nil {
				g.o.Log.Warnf("the %s server could not be asked about a key: %v", g.o.Kind.Name(), err)
			}

			d.why, d.status = why, status
			d.pass = g.o.PassUnreachable && why == whyUnreachable

			return d
		}

		said = g.book.Of(ctx, client, keys)
	}
	d.asked = said.Asked

	switch said.What {
	case answers.Accepted:
		d.pass, d.why = true, whyAccepted
		g.name(&d, client, said.User)
		g.play(client, g.o.Kind.Playing(req))
	case answers.Refused:
		d.why = whyRefused
	case answers.TooMany:
		d.why, d.status = whyTooMany, http.StatusTooManyRequests
	case answers.Unreachable:
		if said.Asked {
			g.o.Log.Warnf("the %s server could not be asked about a key: %v", g.o.Kind.Name(), said.Err)
		}

		d.why, d.status = whyUnreachable, http.StatusServiceUnavailable
		d.pass = g.o.PassUnreachable
	}

	return d
}

// How long the door is left alone after it could not be tried, and after it was found to take a made-up key.
const (
	doorRetry     = 2 * time.Second
	doorOpenRetry = time.Minute
)

// proven makes sure the server's door refuses a made-up key before any answer of its is believed: pointed at the wrong address, or at a server
// that checks nothing, the door would take every key and the gate would pass every request. why is "" for a door that checks. A door that took a
// made-up key is tried again each minute, in case it was put right.
func (g *Gate) proven(ctx context.Context) (why string, status int, err error) {
	g.doorMu.Lock()
	defer g.doorMu.Unlock()

	now := g.o.Now()
	if g.door == doorChecks {
		return "", 0, nil
	}
	if now.Before(g.doorAgain) {
		if g.door == doorOpen {
			return whyUnchecking, http.StatusServiceUnavailable, nil
		}

		return whyUnreachable, http.StatusServiceUnavailable, nil
	}

	// held under the lock, so requests that arrive together make one try between them
	answer, err := g.o.Kind.Ask(context.WithoutCancel(ctx), g.o.Kind.MadeUp())
	switch {
	case err != nil:
		g.door, g.doorAgain = doorUntried, now.Add(doorRetry)

		return whyUnreachable, http.StatusServiceUnavailable, err
	case answer.Accepted:
		g.door, g.doorAgain = doorOpen, now.Add(doorOpenRetry)
		g.o.Log.Errorf("the %s server accepted a made-up key, so nothing it says of a key can be believed and no key is being accepted: is --server the %s server itself?", g.o.Kind.Name(), g.o.Kind.Name())

		return whyUnchecking, http.StatusServiceUnavailable, nil
	}

	g.door = doorChecks

	return "", 0, nil
}

// player decides a player's request with no key: passed for an item its address asked to play with a key within the bypass time. Just after a
// start that knows nothing of what is playing it is passed as the address alone would be, and the item learned, so a film already on goes on.
func (g *Gate) player(d *decision, req *plugins.Request, client string) {
	item, user := g.o.Kind.Playing(req), g.lately(client)

	switch {
	case user != "" && g.inPlay(client, item):
		d.pass, d.bypassed, d.why = true, true, whyPlaying
		d.user, d.from = user, FromMemory
	case g.starting(), user != "" && g.catchingUp():
		g.play(client, item)
		d.pass, d.bypassed, d.why = true, true, whyStarted
	case user != "":
		d.why = whyNotPlaying
	default:
		d.why = whyNoKey
	}
}

// mostPlaying is the most items an address is kept as playing. The one asked for longest ago goes first.
const mostPlaying = 64

// playingFor is how long an item stays as playing after an address last asked for it with a key. It outlasts the bypass time on purpose: a film
// left paused longer than that goes on once its app shows a key again. Players were seen fetching pieces four hours after asking to play.
const playingFor = 24 * time.Hour

// play remembers that an address is playing an item, for playingFor.
func (g *Gate) play(client, item string) {
	if item == "" || g.o.Bypass <= 0 {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.o.Now()

	items, found := g.playing[client]
	if !found {
		if len(g.playing) >= mostNames {
			for address, items := range g.playing {
				if len(inDate(items, now)) == 0 {
					delete(g.playing, address)
				}
			}
			// still full of addresses in date: start over rather than grow without end
			if len(g.playing) >= mostNames {
				clear(g.playing)
			}
		}

		items = map[string]time.Time{}
		g.playing[client] = items
	}

	if _, known := items[item]; !known {
		if len(items) >= mostPlaying {
			oldest := ""
			for other, at := range items {
				if oldest == "" || at.Before(items[oldest]) {
					oldest = other
				}
			}
			delete(items, oldest)
		}

		g.unsaved = true
	}

	items[item] = now
}

// inPlay is whether an address asked to play an item within playingFor.
func (g *Gate) inPlay(client, item string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	at, found := g.playing[client][item]

	return found && item != "" && g.o.Now().Before(at.Add(playingFor))
}

// catchingUp is whether the gate is in its grace after reading a state file that does not say what anyone is playing.
func (g *Gate) catchingUp() bool {
	return g.o.Grace > 0 && g.unsure && g.o.Now().Before(g.started.Add(g.o.Grace))
}

// name puts a user's name on a decision and remembers it for the address.
func (g *Gate) name(d *decision, client, user string) {
	if user == "" {
		return
	}
	d.user, d.from = user, FromKey

	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.o.Now()

	if len(g.names) >= mostNames {
		for address, n := range g.names {
			if !now.Before(n.until) {
				delete(g.names, address)
			}
		}
		// still full of names in date: start over rather than grow without end
		if len(g.names) >= mostNames {
			clear(g.names)
		}
	}

	g.names[client] = named{user: user, at: now, until: now.Add(g.o.RememberName)}
	g.unsaved = true
}

// mostNames is the most addresses a name is kept for.
const mostNames = 50000

// recallName is the name last confirmed for an address, "" when there is none in date.
func (g *Gate) recallName(client string) string {
	g.mu.Lock()
	defer g.mu.Unlock()

	n, found := g.names[client]
	if !found || !g.o.Now().Before(n.until) {
		return ""
	}

	return n.user
}

// lately is whose key was accepted from an address within the bypass time, or "". Only a request with a key counts: a bypass does not earn
// the address another one.
func (g *Gate) lately(client string) string {
	if g.o.Bypass <= 0 {
		return ""
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	n, found := g.names[client]
	if !found || !g.o.Now().Before(n.at.Add(g.o.Bypass)) {
		return ""
	}

	return n.user
}

// starting is whether the gate is in its grace after starting with nothing remembered.
func (g *Gate) starting() bool {
	return g.o.Bypass > 0 && g.o.Grace > 0 && !g.restored && g.o.Now().Before(g.started.Add(g.o.Grace))
}

// warnUnsaid says, once, that the proxy is not telling the gate which request it asks about.
func (g *Gate) warnUnsaid() {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.unsaid {
		return
	}
	g.unsaid = true

	g.o.Log.Warnf("the proxy did not say which request it was asking about, so no path can be told from another and no key in an address is seen: it should send %s and %s", methodHeaders[0], addressHeaders[0])
}

// The longest a path and an app's name are written in the log.
const (
	maxPathLogged  = 512
	maxAgentLogged = 256
)

// write logs one decision. Where each key was found is logged, and never a key: the address is logged without what follows its "?".
func (g *Gate) write(req *plugins.Request, client, agent string, d decision) {
	key := "nowhere"
	if len(d.found) > 0 {
		key = strings.Join(d.found, ", ")
	}

	fields := logrus.Fields{"client": client, "method": req.Method, "path": cut(req.Path, maxPathLogged), "key": key, "why": d.why, "asked": d.asked}
	if d.listed != "" {
		fields["listed"] = d.listed
	}
	if d.rule != "" {
		fields["rule"] = d.rule
	}
	if d.user != "" {
		fields["user"], fields["user_from"] = d.user, d.from
	}
	if agent != "" {
		fields["agent"] = cut(agent, maxAgentLogged)
	}

	line := g.o.Decisions.WithFields(fields)
	switch {
	case d.bypassed:
		line.Info("bypassed")
	case d.pass:
		line.Info("pass")
	case g.o.Watch:
		line.Warn("would refuse")
	default:
		line.Warn("refuse")
	}
}

// cut is text no longer than most bytes.
func cut(text string, most int) string {
	if len(text) <= most {
		return text
	}

	return text[:most] + "..."
}

// printable is a name fit for a header: anything that would end the header early is made a space.
func printable(name string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}

		return r
	}, name)
}
