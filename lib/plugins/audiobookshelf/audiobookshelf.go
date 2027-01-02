// Package audiobookshelf is the Audiobookshelf plug-in: where an Audiobookshelf app puts its key, the door of the server a key is tried on, and the
// paths Audiobookshelf treats in a way of its own. All of it was measured against a real server, 3.0.1, and none of it taken from the documentation.
package audiobookshelf

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/katbyte/cross-check-auth/lib/plugins"
	"github.com/katbyte/go-kt/httpc"
)

// Name is the plug-in as --kind takes it.
const Name = "audiobookshelf"

// The places Audiobookshelf reads a key from. An app sends it as a bearer token or as token in the address. The web app keeps it in a cookie, which
// the pages and /internal-api read and the rest of the server does not.
const (
	headerKey    = "Authorization"
	scheme       = "Bearer"
	paramKey     = "token"
	headerCookie = "Cookie"
	cookieKey    = "access_token"
	headerAction = "Next-Action"
	maxAnswer    = 16 << 20
)

// maxKey is the longest a key may be. Audiobookshelf's are signed tokens of a few hundred characters, longer for a long user name.
const maxKey = 4096

// door is the path a key is tried on. Audiobookshelf answers it with the user a key belongs to, and refuses a key it does not know.
const door = "/api/me"

// defaultBase is what Audiobookshelf puts in front of every path unless it is set up otherwise. It reads a path with or without it.
const defaultBase = "/audiobookshelf"

// live is the path of an app's live connection.
const live = "/socket.io/"

// early is how long before a key's own end the web app stops using it, in seconds.
const early = 5

// Options are what the Audiobookshelf plug-in is made with: the same as every plug-in.
type Options = plugins.Options

// Audiobookshelf is the Audiobookshelf plug-in for one server.
type Audiobookshelf struct {
	server *url.URL
	client *httpc.Client
	table  *plugins.Table
	// base is what the server puts in front of every path
	base string
}

// New makes the Audiobookshelf plug-in for the server at o.Server. Nothing is sent until the first key is tried.
func New(o Options) *Audiobookshelf {
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	// one try: a listener is waiting on the answer, and the gate has its own rule for a server that does not give one
	client := httpc.New(httpc.Options{Name: Name, Log: o.Log, Retry: httpc.Retry{Tries: 1}, HeaderWait: timeout, Base: o.Base})
	client.Timeout = timeout
	client.CheckRedirect = httpc.RefuseRedirects("the server's address should be the Audiobookshelf server itself, not something that sends requests on elsewhere")

	base := defaultBase
	if o.Server != nil {
		if named := strings.TrimRight(o.Server.Path, "/"); named != "" {
			base = named
		}
	}

	return &Audiobookshelf{server: o.Server, client: client, table: plugins.NewTable(plugins.Kept(rules, o)...), base: base}
}

func (*Audiobookshelf) Name() string { return Name }

// Keys finds every key a request carries, in each place Audiobookshelf reads one from. They are all kept, and every one has to be accepted: which
// place counts depends on the path, and the gate does not guess.
func (*Audiobookshelf) Keys(r *plugins.Request) plugins.Keys {
	keys := plugins.Keys{Header: http.Header{}}

	add := func(place, key string) {
		keys.Found = append(keys.Found, place)
		if !wellFormed(key) {
			keys.Malformed = true
		}
	}

	// Audiobookshelf reads the first Authorization header and no other
	if token := bearer(r.Header.Get(headerKey)); token != "" {
		add("header "+headerKey, token)
		keys.Header.Set(headerKey, scheme+" "+token)
	}

	// the name exactly. Given twice it is no key to Audiobookshelf, so an empty one beside a real one is kept and makes the pair malformed
	var tokens []string
	for _, p := range r.Params() {
		if p.Name == paramKey {
			tokens = append(tokens, p.Value)
		}
	}

	if slices.ContainsFunc(tokens, func(token string) bool { return token != "" }) {
		for _, token := range tokens {
			add("address "+paramKey, token)
			keys.Params = append(keys.Params, plugins.Param{Name: paramKey, Value: token})
		}
	}

	// a browser goes on sending the web app's cookie for hours after the key in it has run out, so one past its own end is no key at all
	for _, token := range cookies(r.Header, cookieKey) {
		if token == "" || ended(token, time.Now()) {
			continue
		}

		add("cookie "+cookieKey, token)
		keys.Header.Add(headerCookie, cookieKey+"="+token)
	}

	return keys
}

// bearer reads an Authorization header as Audiobookshelf does: the first two words, the first of them Bearer in any case. Any other scheme, a
// browser's own sign-in among them, holds no key.
func bearer(value string) string {
	words := strings.Fields(value)
	if len(words) < 2 || !strings.EqualFold(words[0], scheme) {
		return ""
	}

	return words[1]
}

// cookies is every value a request's Cookie headers give a name. A browser sends one; two is somebody's doing, so both are kept.
func cookies(h http.Header, name string) []string {
	var out []string
	for _, line := range h.Values(headerCookie) {
		for pair := range strings.SplitSeq(line, ";") {
			if n, value, found := strings.Cut(strings.TrimSpace(pair), "="); found && n == name {
				out = append(out, strings.Trim(value, `"`))
			}
		}
	}

	return out
}

// ended reports whether a key says of itself that its time is up, as the web app reads it: the middle part of a signed token holds when it ends. A
// key that cannot be read this way is not called ended, and is left for Audiobookshelf to judge.
func ended(token string, now time.Time) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}

	var said struct {
		Ends *float64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &said); err != nil || said.Ends == nil {
		return false
	}

	return *said.Ends-early <= float64(now.Unix())
}

// wellFormed reports whether a key could be one Audiobookshelf gave out: not too long, and only the characters a signed token is written in.
// Anything else is refused without troubling the server.
func wellFormed(key string) bool {
	if key == "" || len(key) > maxKey {
		return false
	}

	for i := range len(key) {
		c := key[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' && c != '.' {
			return false
		}
	}

	return true
}

// MadeUp is a key Audiobookshelf never gave out, shaped like one of its own and signed with nothing, in the header Audiobookshelf reads first.
func (*Audiobookshelf) MadeUp() plugins.Keys {
	part := func(v any) string {
		text, _ := json.Marshal(v) //nolint:errchkjson // a map of text and numbers always marshals

		return base64.RawURLEncoding.EncodeToString(text)
	}

	nowSeconds := time.Now().Unix()
	token := part(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." + part(map[string]any{"userId": rand.Text(), "username": rand.Text(), "type": "access", "iat": nowSeconds, "exp": nowSeconds + 3600}) + "." + base64.RawURLEncoding.EncodeToString([]byte(rand.Text() + rand.Text())[:32])

	return plugins.Keys{Found: []string{"header " + headerKey}, Header: http.Header{headerKey: {scheme + " " + token}}}
}

// Ask tries keys on the door. A header and the address go together, as an app sent them, so Audiobookshelf says which counts. Each cookie goes by
// itself as a bearer token, which is how the web app's own pages use it. Every one has to be accepted. A 200 is a key Audiobookshelf knows and a
// 401 or 403 one it does not. Anything else, a web page where the user should be included, is a server that could not be asked.
func (a *Audiobookshelf) Ask(ctx context.Context, keys plugins.Keys) (plugins.Answer, error) {
	var tries []plugins.Keys
	if len(keys.Header[headerKey]) > 0 || len(keys.Params) > 0 {
		tries = append(tries, plugins.Keys{Header: http.Header{headerKey: keys.Header[headerKey]}, Params: keys.Params})
	}
	for _, cookie := range keys.Header[headerCookie] {
		tries = append(tries, plugins.Keys{Header: http.Header{headerKey: {scheme + " " + strings.TrimPrefix(cookie, cookieKey+"=")}}})
	}

	var users []string
	for _, try := range tries {
		user, accepted, err := a.try(ctx, try)
		if err != nil || !accepted {
			return plugins.Answer{}, err
		}

		users = append(users, user)
	}

	if len(users) == 0 {
		return plugins.Answer{}, nil
	}

	// two keys of two people name nobody
	user := users[0]
	if slices.ContainsFunc(users, func(other string) bool { return other != user }) {
		user = ""
	}

	return plugins.Answer{Accepted: true, User: user}, nil
}

// try asks the door about one key, or a header and address that came together, and gives back whose it is.
func (a *Audiobookshelf) try(ctx context.Context, keys plugins.Keys) (user string, accepted bool, err error) {
	at := a.server.JoinPath(door)

	query := url.Values{}
	for _, p := range keys.Params {
		query.Add(p.Name, p.Value)
	}
	at.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), http.NoBody)
	if err != nil {
		return "", false, fmt.Errorf("asking the Audiobookshelf server: %w", httpc.RedactError(err))
	}

	if sent := keys.Header[headerKey]; len(sent) > 0 {
		req.Header[headerKey] = sent
	}
	req.Header.Set("Accept", "application/json")

	resp, body, err := a.client.Fetch(req, maxAnswer) //nolint:bodyclose // Fetch hands the response back with its body read and closed
	if err != nil {
		return "", false, fmt.Errorf("asking the Audiobookshelf server: %w", httpc.RedactError(err))
	}

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", false, nil
	default:
		return "", false, fmt.Errorf("the Audiobookshelf server answered %d %s where it accepts or refuses a key", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	var me struct {
		Username string `json:"username"`
	}
	if err := json.Unmarshal(body, &me); err != nil {
		return "", false, fmt.Errorf("the Audiobookshelf server's answer was not a user, so it may not be an Audiobookshelf server at that address: %w", err)
	}

	return me.Username, true, nil
}

// Rule is the rule a request comes under. Audiobookshelf reads a path in any case, and under its base path or without it, so that is taken off
// first; any other way of writing a path is left unlisted.
func (a *Audiobookshelf) Rule(r *plugins.Request) (plugins.Rule, bool) {
	// the base path is read as written and no other way
	path := r.Path
	if rest, found := strings.CutPrefix(path, a.base); found && (rest == "" || strings.HasPrefix(rest, "/")) {
		path = rest
	}
	if path == "" {
		path = "/"
	}

	// the live connection is the one path asked for with a closing slash, and is read as written
	if path == live {
		return a.table.Match(r.Method, live)
	}

	if !plugins.Plain(r.Path) {
		return plugins.Rule{}, false
	}

	rule, listed := a.table.Match(r.Method, strings.ToLower(path))

	// only a button of the web app sends to a page, and it says so in a header
	if listed && rule.Reason == whyAction && r.Header.Get(headerAction) == "" {
		return plugins.Rule{}, false
	}

	return rule, listed
}

func (a *Audiobookshelf) Rules() []plugins.Rule { return a.table.Rules() }

// Playing is always "": no path of Audiobookshelf's is passed for what is playing. Its player's paths hold a session's id, which the server
// gives out in an answer the gate never sees.
func (*Audiobookshelf) Playing(*plugins.Request) string { return "" }
