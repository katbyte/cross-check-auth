// Package jellyfintest is a stand-in for a Jellyfin server that judges keys the way a real one was measured to: which places it reads a key
// from, which wins when a request carries two, and what its doors answer a user, an API key and a stranger. The tests of the Jellyfin plug-in ask it
// in a real server's place.
package jellyfintest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// Server is the stand-in. Its keys are whatever a test gives it.
type Server struct {
	*httptest.Server

	mu     sync.Mutex
	keys   map[string]string
	old    bool
	asked  []Asked
	answer *canned
}

// canned is an answer given to every request whatever it asks, for a server that is broken or is not Jellyfin.
type canned struct {
	status int
	body   string
}

// Asked is one request the stand-in was sent.
type Asked struct {
	Path   string
	Query  string
	Header http.Header
}

// New starts a stand-in with no keys, stopped when the test ends.
func New(t *testing.T) *Server {
	t.Helper()

	s := &Server{keys: map[string]string{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)

	return s
}

// key mints a key no other holder has, for a user or for nobody.
func (s *Server) key(user string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := fmt.Sprintf("%032x", len(s.keys)+0xabc0)
	s.keys[key] = user

	return key
}

// User signs a user in and gives back their key.
func (s *Server) User(name string) string { return s.key(name) }

// APIKey mints an API key, which is nobody's.
func (s *Server) APIKey() string { return s.key("") }

// OldPlaces turns on Jellyfin's setting for the older places a key was once read from.
func (s *Server) OldPlaces() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.old = true
}

// Answer has the stand-in give one answer to every request, whatever it asks: a server that is broken, or is not Jellyfin. A status of 0 puts
// it back to judging keys.
func (s *Server) Answer(status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.answer = nil
	if status != 0 {
		s.answer = &canned{status, body}
	}
}

// Asked is every request the stand-in has been sent, oldest first.
func (s *Server) Asked() []Asked {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]Asked(nil), s.asked...)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.asked = append(s.asked, Asked{Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone()})

	if s.answer != nil {
		w.WriteHeader(s.answer.status)
		_, _ = w.Write([]byte(s.answer.body))

		return
	}

	user, known := s.keys[presented(r, s.old)]
	if !known {
		w.WriteHeader(http.StatusUnauthorized)

		return
	}

	switch r.URL.Path {
	case "/Users/Me":
		// an API key is nobody's, and Jellyfin calls a request for its user a bad one
		if user == "" {
			http.Error(w, `{"title":"Bad Request","status":400}`, http.StatusBadRequest)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"Name": user})
	case "/System/Info":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ProductName":"Jellyfin Server","Version":"12.4.0"}`))
	default:
		http.NotFound(w, r)
	}
}

// presented is the key Jellyfin takes a request to carry. Measured on 12.4: the Token of the first Authorization header comes before ApiKey in
// the address, whose name is read in any case, and ApiKey given twice is both values run together, which is no key. With the setting for the
// older places on, X-Emby-Authorization follows Authorization, then X-Emby-Token, X-MediaBrowser-Token, ApiKey and api_key.
func presented(r *http.Request, old bool) string {
	query := map[string][]string{}
	for name, values := range r.URL.Query() {
		query[strings.ToLower(name)] = append(query[strings.ToLower(name)], values...)
	}

	found := []string{token(r.Header.Get("Authorization"), old)}
	if old {
		found = append(found, token(r.Header.Get("X-Emby-Authorization"), old), r.Header.Get("X-Emby-Token"), r.Header.Get("X-Mediabrowser-Token"))
	}
	found = append(found, strings.Join(query["apikey"], ","))
	if old {
		found = append(found, strings.Join(query["api_key"], ","))
	}

	for _, key := range found {
		if key != "" {
			return key
		}
	}

	return ""
}

// token is the Token of a sign-in header: under the MediaBrowser scheme in any case, or Emby with the older places on, the name Token exactly,
// the last one given, and percent-decoded.
func token(value string, old bool) string {
	scheme, rest, found := strings.Cut(strings.TrimSpace(value), " ")
	if !found || (!strings.EqualFold(scheme, "MediaBrowser") && (!old || !strings.EqualFold(scheme, "Emby"))) {
		return ""
	}

	last := ""
	for rest != "" {
		var name, text string

		name, rest, _ = strings.Cut(rest, "=")
		if strings.HasPrefix(rest, `"`) {
			text, rest, _ = strings.Cut(rest[1:], `"`)
			_, rest, _ = strings.Cut(rest, ",")
		} else {
			text, rest, _ = strings.Cut(rest, ",")
		}

		if strings.TrimSpace(name) == "Token" {
			last, _ = url.QueryUnescape(text)
		}
	}

	return last
}
