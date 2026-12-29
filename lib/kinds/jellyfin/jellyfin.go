// Package jellyfin is the Jellyfin kind: where a Jellyfin app puts its key, the doors of the server a key is tried on, and the paths Jellyfin
// treats in a way of its own. All of it was measured against a real server, 12.4, and none of it taken on trust from the documentation.
package jellyfin

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/katbyte/crosscheckauth/lib/kinds"
	"github.com/katbyte/go-kt/httpc"
)

// Name is the kind as --kind takes it.
const Name = "jellyfin"

// The places Jellyfin reads a key from. Authorization, a list of name="value" in which Token is the key, and ApiKey in the address are the two it
// reads as it comes. The rest are the older places, which it reads only when its own setting for them is on.
//
//nolint:gosec // G101: the names of headers and parameters, not credentials
const (
	headerSignIn    = "Authorization"
	headerOldSignIn = "X-Emby-Authorization"
	headerToken     = "X-Emby-Token"
	headerOldToken  = "X-Mediabrowser-Token"
	paramKey        = "apikey"
	paramOldKey     = "api_key"
	signInToken     = "Token"
	scheme          = "MediaBrowser"
	oldScheme       = "Emby"
	maxAnswer       = 16 << 20
)

// userDoor is the path a key is tried on first. Jellyfin answers it with the user a key belongs to, and refuses a key it does not know.
const userDoor = "/Users/Me"

// door is the path a key with no user behind it is tried on: an API key, which the user's door has no answer for. Jellyfin answers it for any key
// it knows.
const door = "/System/Info"

// Options are what the Jellyfin kind is made with.
type Options struct {
	// Server is the Jellyfin server's address.
	Server *url.URL
	// Timeout is how long the server has to answer a door; 0 is five seconds.
	Timeout time.Duration
	// Log is where each exchange with the server is traced, keys blanked. Nil logs nothing.
	Log httpc.Logger
	// Base sends the requests in a test; nil is the usual transport.
	Base http.RoundTripper
}

// Jellyfin is the Jellyfin kind for one server.
type Jellyfin struct {
	server *url.URL
	client *httpc.Client
	table  *kinds.Table
}

// New makes the Jellyfin kind for the server at o.Server. Nothing is sent until the first key is tried.
func New(o Options) *Jellyfin {
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	// one try: a viewer is waiting on the answer, and the gate has its own rule for a server that does not give one
	client := httpc.New(httpc.Options{Name: Name, Log: o.Log, Retry: httpc.Retry{Tries: 1}, HeaderWait: timeout, SecretHeaders: []string{headerOldSignIn, headerToken, headerOldToken}, Base: o.Base})
	client.Timeout = timeout
	client.CheckRedirect = httpc.RefuseRedirects("the server's address should be the Jellyfin server itself, not something that sends requests on elsewhere")

	return &Jellyfin{server: o.Server, client: client, table: kinds.NewTable(paths...)}
}

func (*Jellyfin) Name() string { return Name }

// Keys finds every key a request carries, in each place Jellyfin reads one from, the older places included. They are all kept: when a request
// carries two, or one in a place the server's settings have it ignore, Jellyfin decides what counts, so the doors are sent each in its place.
func (*Jellyfin) Keys(r *kinds.Request) kinds.Keys {
	keys := kinds.Keys{Header: http.Header{}}

	add := func(place, key string) {
		keys.Found = append(keys.Found, place)
		// a % left in a key would be read as something else the second time round
		if !kinds.WellFormed(key) || strings.Contains(key, "%") {
			keys.Malformed = true
		}
	}

	for _, name := range []string{headerSignIn, headerOldSignIn} {
		for _, value := range r.Header.Values(name) {
			under, token := signIn(value)
			if token == "" {
				continue
			}
			add("header "+name, token)
			// the key alone, under the scheme it came with: the app's name and device are left off, since Jellyfin rewrites its record of
			// a device from whatever a request with its key says
			keys.Header.Add(name, under+` Token="`+token+`"`)
		}
	}

	for _, name := range []string{headerToken, headerOldToken} {
		for _, key := range r.Header.Values(name) {
			if key == "" {
				continue
			}
			add("header "+name, key)
			keys.Header.Add(name, key)
		}
	}

	// Jellyfin reads a parameter's name in any case
	for _, p := range r.Params() {
		if name := strings.ToLower(p.Name); (name == paramKey || name == paramOldKey) && p.Value != "" {
			add("address "+name, p.Value)
			keys.Params = append(keys.Params, kinds.Param{Name: name, Value: p.Value})
		}
	}

	return keys
}

// signIn reads a sign-in header as Jellyfin does: one of its two schemes in any case, then name="value" pairs with commas between, quotes optional,
// a comma inside quotes part of the value, and the last Token the one that counts. It gives the scheme and the Token, percent-decoded as Jellyfin
// decodes it. Any other scheme, a browser's own sign-in among them, holds no key.
func signIn(value string) (under, token string) {
	under, rest, found := strings.Cut(strings.TrimSpace(value), " ")
	if !found || (!strings.EqualFold(under, scheme) && !strings.EqualFold(under, oldScheme)) {
		return "", ""
	}

	for rest != "" {
		var name, text string

		name, rest, _ = strings.Cut(rest, "=")

		if strings.HasPrefix(rest, `"`) {
			text, rest, _ = strings.Cut(rest[1:], `"`)
			_, rest, _ = strings.Cut(rest, ",")
		} else {
			text, rest, _ = strings.Cut(rest, ",")
		}

		if strings.TrimSpace(name) != signInToken {
			continue
		}

		token = text
		if decoded, err := url.QueryUnescape(text); err == nil {
			token = decoded
		}
	}

	return under, token
}

// MadeUp is a key Jellyfin never gave out, in the header Jellyfin reads first.
func (*Jellyfin) MadeUp() kinds.Keys {
	return kinds.Keys{Found: []string{"header " + headerSignIn}, Header: http.Header{headerSignIn: {scheme + ` Token="` + rand.Text() + `"`}}}
}

// Ask tries keys on the user's door, which names whose they are, and a key that door has no answer for on the door that takes any key. A 200 is a
// key Jellyfin knows and a 401 or 403 one it does not. Anything else from the second door, a web page where its answer should be included, is a
// server that could not be asked.
func (j *Jellyfin) Ask(ctx context.Context, keys kinds.Keys) (kinds.Answer, error) {
	status, body, err := j.get(ctx, userDoor, keys)
	if err != nil {
		return kinds.Answer{}, err
	}

	switch status {
	case http.StatusOK:
		var user struct{ Name string }
		if err := json.Unmarshal(body, &user); err != nil {
			return kinds.Answer{}, fmt.Errorf("the Jellyfin server's answer was not a user, so it may not be a Jellyfin server at that address: %w", err)
		}

		return kinds.Answer{Accepted: true, User: user.Name}, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return kinds.Answer{}, nil
	}

	// an API key is nobody's, and the user's door answers it that the request is a bad one
	status, body, err = j.get(ctx, door, keys)
	if err != nil {
		return kinds.Answer{}, err
	}

	switch status {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return kinds.Answer{}, nil
	default:
		return kinds.Answer{}, fmt.Errorf("the Jellyfin server answered %d %s where it accepts or refuses a key", status, http.StatusText(status))
	}

	var info map[string]any
	if err := json.Unmarshal(body, &info); err != nil {
		return kinds.Answer{}, fmt.Errorf("the Jellyfin server's answer was not what it says of itself, so it may not be a Jellyfin server at that address: %w", err)
	}

	return kinds.Answer{Accepted: true}, nil
}

// get asks the server for a path with a request's keys on it, and gives back the status and the whole of the answer.
func (j *Jellyfin) get(ctx context.Context, path string, keys kinds.Keys) (status int, body []byte, err error) {
	at := j.server.JoinPath(path) //nolint:gosec // G125: the path is userDoor or door, never anything a request said

	query := url.Values{}
	for _, p := range keys.Params {
		query.Add(p.Name, p.Value)
	}
	at.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), http.NoBody)
	if err != nil {
		return 0, nil, fmt.Errorf("asking the Jellyfin server: %w", httpc.RedactError(err))
	}
	maps.Copy(req.Header, keys.Header)
	req.Header.Set("Accept", "application/json")

	resp, body, err := j.client.Fetch(req, maxAnswer) //nolint:bodyclose // Fetch hands the response back with its body read and closed
	if err != nil {
		return 0, nil, fmt.Errorf("asking the Jellyfin server: %w", httpc.RedactError(err))
	}

	return resp.StatusCode, body, nil
}

// Path is the listed path a request is for. Jellyfin reads a path in any case, and under the base path it is set up with or without it, so that
// is taken off first; any other way of writing a path is left unlisted.
func (j *Jellyfin) Path(r *kinds.Request) (kinds.Path, bool) {
	if !kinds.Plain(r.Path) {
		return kinds.Path{}, false
	}

	path := strings.ToLower(r.Path)
	if j.server != nil {
		if base := strings.ToLower(strings.TrimRight(j.server.Path, "/")); base != "" {
			if rest, found := strings.CutPrefix(path, base); found && (rest == "" || strings.HasPrefix(rest, "/")) {
				path = rest
			}
		}
	}
	if path == "" {
		path = "/"
	}

	return j.table.Match(r.Method, path)
}

func (j *Jellyfin) Paths() []kinds.Path { return j.table.Paths() }
