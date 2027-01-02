// Package plugins is what the gate needs to know of a kind of server, and all it knows: where a request carries its key, the door of the server
// that key is tried on, and the paths the server treats in a way of its own. Each kind of server is a plug-in: a folder beside this file.
package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/katbyte/go-kt/httpc"
)

// Options are what every plug-in is made with.
type Options struct {
	// Server is the server's own address.
	Server *url.URL
	// Timeout is how long the server has to answer a door; 0 is five seconds.
	Timeout time.Duration
	// Log is where each exchange with the server is traced, keys blanked. Nil logs nothing.
	Log httpc.Logger
	// Base sends the requests in a test; nil is the usual transport.
	Base http.RoundTripper
	// Strict leaves out the rules marked Optional, so only what no setup can do without is passed with no key.
	Strict bool
	// Open names optional rules that stay when strict, and Close names rules left out whatever else is set, so their paths need a key.
	Open, Close []string
}

// Plugin is one kind of server.
type Plugin interface {
	// Name is the kind as --kind takes it.
	Name() string
	// Keys finds what a request signs in with.
	Keys(r *Request) Keys
	// MadeUp is keys no server gave out. The gate tries them first, since a door that takes them checks nothing.
	MadeUp() Keys
	// Ask tries keys on the server's door. An error is a server that could not be asked, never a refusal.
	Ask(ctx context.Context, keys Keys) (Answer, error)
	// Rule is the rule a request comes under, if it comes under one.
	Rule(r *Request) (Rule, bool)
	// Playing is the item a request plays: the one it asks the server to play, or the one a BypassPlaying path belongs to. "" is neither.
	Playing(r *Request) string
	// Rules is every rule, for the paths command and the docs.
	Rules() []Rule
}

// Request is the request a proxy asks about, as the viewer sent it.
type Request struct {
	Method string
	// Path is the address up to its "?", as sent: nothing decoded or tidied.
	Path string
	// Query is what follows the "?", as sent.
	Query  string
	Header http.Header
}

// Param is one name=value of an address, decoded.
type Param struct{ Name, Value string }

// Params is the address's parameters in the order sent. One that cannot be decoded is left out: no server reads it either.
func (r *Request) Params() []Param {
	var out []Param
	for piece := range strings.SplitSeq(r.Query, "&") {
		name, value, _ := strings.Cut(piece, "=")

		name, err := url.QueryUnescape(name)
		if err != nil || name == "" {
			continue
		}

		value, err = url.QueryUnescape(value)
		if err != nil {
			continue
		}

		out = append(out, Param{name, value})
	}

	return out
}

// Keys is what a request signs in with: where each key was found, and the same keys laid out to be tried on the server's door.
type Keys struct {
	// Found names each place a key was found, "header X-Emby-Token" or "address api_key", for the log. It never holds a key.
	Found []string
	// Header and Params are what the door is sent: the headers and address parameters that carried a key, holding the key and nothing else.
	Header http.Header
	Params []Param
	// Device is the device the request says it is from, "" when it does not say.
	Device string
	// Malformed is a key no server gives out, too long or holding what a key never holds. It is refused without asking.
	Malformed bool
}

// None reports whether the request carried no key at all.
func (k Keys) None() bool { return len(k.Found) == 0 }

// Hash stands for these keys in memory, so no key is ever held there.
func (k Keys) Hash() [sha256.Size]byte {
	h := sha256.New()
	write := func(s string) {
		_ = binary.Write(h, binary.BigEndian, uint32(len(s))) //nolint:gosec // G115: a header is far shorter than four gigabytes
		_, _ = h.Write([]byte(s))
	}

	names := make([]string, 0, len(k.Header))
	for name := range k.Header {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		write("header " + name)
		for _, value := range k.Header[name] {
			write(value)
		}
	}

	for _, p := range k.Params {
		write("address " + p.Name)
		write(p.Value)
	}
	write("device " + k.Device)

	return [sha256.Size]byte(h.Sum(nil))
}

// Answer is what the server's door said of a request's keys.
type Answer struct {
	// Accepted is whether the server took them.
	Accepted bool
	// User is who they sign in as, "" when the server does not say: an API key belongs to nobody.
	User string
}

// MaxKey is the longest a key may be. Real ones are a few dozen characters.
const MaxKey = 128

// WellFormed reports whether a key could be one a server gave out: not too long, and plain printable characters with none that would end a header
// value early. Anything else is refused without troubling the server.
func WellFormed(key string) bool {
	if key == "" || len(key) > MaxKey {
		return false
	}

	for i := range len(key) {
		if c := key[i]; c <= ' ' || c > '~' || c == '"' || c == ',' || c == '\\' {
			return false
		}
	}

	return true
}
