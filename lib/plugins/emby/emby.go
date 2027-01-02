// Package emby is the Emby plug-in: where an Emby app puts its key, the door of the server a key is tried on, and the paths Emby treats in a way of
// its own. All of it was measured against real servers, 4.10 and 4.11, and none of it taken from the documentation.
package emby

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

	"github.com/katbyte/cross-check-auth/lib/plugins"
	"github.com/katbyte/go-kt/httpc"
)

// Name is the plug-in as --kind takes it.
const Name = "emby"

// The headers Emby reads a key from. The first two hold a key and nothing else; the last two hold a list of name="value" in which Token is the key.
//
//nolint:gosec // G101: the names of headers and parameters, not credentials
const (
	headerToken      = "X-Emby-Token"
	headerOldToken   = "X-Mediabrowser-Token"
	headerSignIn     = "Authorization"
	headerEmbySignIn = "X-Emby-Authorization"
	headerDevice     = "X-Emby-Device-Id"
	paramKey         = "api_key"
	paramToken       = "x-emby-token"
	paramDevice      = "x-emby-device-id"
	signInToken      = "token"
	signInDevice     = "deviceid"
	maxAnswer        = 16 << 20
)

// door is the path a key is tried on. Emby answers it for any key it knows, a viewer's included, and refuses every other. Its answer lists the
// sessions the key may see, which for a viewer are their own: the only place Emby says whose key it is.
const door = "/Sessions"

// adminDoor is a path Emby answers for an administrator's key alone, asked for as little as it will give. It tells a viewer, whose sessions are
// all their own, from an administrator who happens to be shown one person's.
const adminDoor = "/Users/Query"

// Options are what the Emby plug-in is made with: the same as every plug-in.
type Options = plugins.Options

// Emby is the Emby plug-in for one server.
type Emby struct {
	server *url.URL
	client *httpc.Client
	table  *plugins.Table
}

// New makes the Emby plug-in for the server at o.Server. Nothing is sent until the first key is tried.
func New(o Options) *Emby {
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	// one try: a viewer is waiting on the answer, and the gate has its own rule for a server that does not give one
	client := httpc.New(httpc.Options{Name: Name, Log: o.Log, Retry: httpc.Retry{Tries: 1}, HeaderWait: timeout, SecretHeaders: []string{headerToken, headerOldToken, headerEmbySignIn}, SecretNames: []string{paramToken}, Base: o.Base})
	client.Timeout = timeout
	client.CheckRedirect = httpc.RefuseRedirects("the server's address should be the Emby server itself, not something that sends requests on elsewhere")

	return &Emby{server: o.Server, client: client, table: plugins.NewTable(plugins.Kept(rules, o)...)}
}

func (*Emby) Name() string { return Name }

// Keys finds every key a request carries, in each place Emby reads one from. They are all kept: when a request carries two, Emby decides which
// counts, so the door is sent both in the same places.
func (*Emby) Keys(r *plugins.Request) plugins.Keys {
	keys := plugins.Keys{Header: http.Header{}}

	add := func(place, key string) {
		keys.Found = append(keys.Found, place)
		if !plugins.WellFormed(key) {
			keys.Malformed = true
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

	for _, name := range []string{headerEmbySignIn, headerSignIn} {
		for _, value := range r.Header.Values(name) {
			scheme, token, device := signIn(value)
			if keys.Device == "" {
				keys.Device = device
			}
			if token == "" {
				continue
			}
			add("header "+name, token)
			// the key alone, under the scheme it came with: the app's name and device are left off, since Emby rewrites its record of a
			// device from whatever a request with its key says
			keys.Header.Add(name, strings.TrimSpace(scheme+` Token="`+token+`"`))
		}
	}

	// Emby reads a parameter's name in any case
	for _, p := range r.Params() {
		switch name := strings.ToLower(p.Name); {
		case name == paramDevice && keys.Device == "":
			keys.Device = p.Value
		case (name == paramKey || name == paramToken) && p.Value != "":
			add("address "+name, p.Value)
			keys.Params = append(keys.Params, plugins.Param{Name: name, Value: p.Value})
		}
	}

	if device := r.Header.Get(headerDevice); device != "" {
		keys.Device = device
	}

	return keys
}

// signIn reads a sign-in header: a scheme, then name="value" pairs with commas between, quotes optional. It gives the scheme, the Token and the
// DeviceId. It reads more loosely than Emby does, which is safe: whatever it finds is only ever handed to Emby to judge.
func signIn(value string) (scheme, token, device string) {
	value = strings.TrimSpace(value)

	// the scheme is a first word with no = in it
	if first, rest, found := strings.Cut(value, " "); found && !strings.Contains(first, "=") {
		scheme, value = first, rest
	}

	for value != "" {
		var name, text string

		name, value, _ = strings.Cut(value, "=")
		value = strings.TrimSpace(value)

		if strings.HasPrefix(value, `"`) {
			text, value, _ = strings.Cut(value[1:], `"`)
			_, value, _ = strings.Cut(value, ",")
		} else {
			text, value, _ = strings.Cut(value, ",")
			text = strings.TrimSpace(text)
		}

		switch strings.ToLower(strings.TrimSpace(name)) {
		case signInToken:
			token = text
		case signInDevice:
			device = text
		}
	}

	return scheme, token, device
}

// MadeUp is a key Emby never gave out, in the header Emby reads first.
func (*Emby) MadeUp() plugins.Keys {
	return plugins.Keys{Found: []string{"header " + headerToken}, Header: http.Header{headerToken: {rand.Text()}}}
}

// session is the part of one of Emby's sessions that says whose it is.
type session struct {
	UserName string
	DeviceID string `json:"DeviceId"`
}

// Ask tries keys on the door. A 200 is a key Emby knows and a 401 or 403 one it does not. Anything else, a web page where the list should be
// included, is a server that could not be asked.
func (e *Emby) Ask(ctx context.Context, keys plugins.Keys) (plugins.Answer, error) {
	status, body, err := e.get(ctx, door, nil, keys)
	if err != nil {
		return plugins.Answer{}, err
	}

	switch status {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return plugins.Answer{}, nil
	default:
		return plugins.Answer{}, fmt.Errorf("the Emby server answered %d %s where it accepts or refuses a key", status, http.StatusText(status))
	}

	var sessions []session
	if err := json.Unmarshal(body, &sessions); err != nil {
		return plugins.Answer{}, fmt.Errorf("the Emby server's answer was not a list of sessions, so it may not be an Emby server at that address: %w", err)
	}

	user, sure := whose(sessions, keys.Device)
	if user != "" && !sure && !e.viewer(ctx, keys) {
		user = ""
	}

	return plugins.Answer{Accepted: true, User: user}, nil
}

// get asks the server for a path with a request's keys on it, and gives back the status and the whole of the answer.
func (e *Emby) get(ctx context.Context, path string, query url.Values, keys plugins.Keys) (status int, body []byte, err error) {
	at := e.server.JoinPath(path) //nolint:gosec // G125: the path is door or adminDoor, never anything a request said

	if query == nil {
		query = url.Values{}
	}
	for _, p := range keys.Params {
		query.Add(p.Name, p.Value)
	}
	at.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), http.NoBody)
	if err != nil {
		return 0, nil, fmt.Errorf("asking the Emby server: %w", httpc.RedactError(err, paramToken))
	}
	maps.Copy(req.Header, keys.Header)
	req.Header.Set("Accept", "application/json")

	resp, body, err := e.client.Fetch(req, maxAnswer) //nolint:bodyclose // Fetch hands the response back with its body read and closed
	if err != nil {
		return 0, nil, fmt.Errorf("asking the Emby server: %w", httpc.RedactError(err, paramToken))
	}

	return resp.StatusCode, body, nil
}

// whose is the user a key belongs to, going by the sessions Emby showed it. A session on the device the request names says who for sure. Failing
// that, one name alone on every session is a viewer's own, or an administrator shown a server where one person has been active: the caller
// has to tell which. Several names is an administrator's view, and names nobody.
func whose(sessions []session, device string) (user string, sure bool) {
	several := false
	for _, s := range sessions {
		if s.UserName == "" {
			continue
		}
		if device != "" && s.DeviceID == device {
			return s.UserName, true
		}
		if user != "" && user != s.UserName {
			several = true
		}
		user = s.UserName
	}

	if several {
		return "", true
	}

	return user, false
}

// viewer reports whether keys are a viewer's and not an administrator's: Emby refuses a viewer the administrator's door. Anything but that
// refusal, a server that does not answer included, is not known to be a viewer, and so is not named.
func (e *Emby) viewer(ctx context.Context, keys plugins.Keys) bool {
	status, _, err := e.get(ctx, adminDoor, url.Values{"Limit": {"1"}}, keys)

	return err == nil && status == http.StatusForbidden
}

// Rule is the rule a request comes under. Emby reads a path in any case and under an optional /emby or /mediabrowser, so those are taken off
// first; any other way of writing a path is left unlisted.
func (e *Emby) Rule(r *plugins.Request) (plugins.Rule, bool) {
	path, plain := bare(r.Path)
	if !plain {
		return plugins.Rule{}, false
	}

	return e.table.Match(r.Method, path)
}

// bare is a path in lower case with the optional /emby or /mediabrowser taken off, and whether it was written plainly: see plugins.Plain.
func bare(path string) (string, bool) {
	if !plugins.Plain(path) {
		return "", false
	}

	path = strings.ToLower(path)
	for _, prefix := range []string{"/emby", "/mediabrowser"} {
		if rest, found := strings.CutPrefix(path, prefix); found && (rest == "" || strings.HasPrefix(rest, "/")) {
			path = rest

			break
		}
	}
	if path == "" {
		path = "/"
	}

	return path, true
}

// asksToPlay is the call an app makes, with its key, before it plays an item: Emby answers it with where the stream is.
var asksToPlay = plugins.NewTemplate("/Items/{Id}/PlaybackInfo")

// Playing is the item a request plays: the one it asks Emby to play, or the one a piece of a stream or a subtitle file belongs to. "" is neither.
// The gate passes a player's keyless requests only for an item its address asked for this way with a key.
func (e *Emby) Playing(r *plugins.Request) string {
	path, plain := bare(r.Path)
	if !plain {
		return ""
	}

	if method := strings.ToUpper(r.Method); method == http.MethodPost || method == http.MethodGet {
		if item := asksToPlay.Value(path, "Id"); item != "" {
			return item
		}
	}

	return e.table.Item(r.Method, path)
}

func (e *Emby) Rules() []plugins.Rule { return e.table.Rules() }
