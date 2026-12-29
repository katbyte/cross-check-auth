// Package embytest is a stand-in for an Emby server that judges keys the way a real one was measured to: which places it reads a key from, which
// wins when a request carries two, and what its doors answer a viewer, an administrator and a stranger. The tests of everything above the Emby
// plug-in ask it in a real server's place.
package embytest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Server is the stand-in. Its keys and sessions are whatever a test gives it.
type Server struct {
	*httptest.Server

	mu       sync.Mutex
	keys     map[string]holder
	sessions []session
	asked    []Asked
	answer   *canned
}

// holder is whose key a key is. An API key belongs to nobody and is an administrator's.
type holder struct {
	user  string
	admin bool
}

type session struct {
	UserName string `json:",omitempty"`
	DeviceID string `json:"DeviceId"`
}

// canned is an answer given to every request whatever it asks, for a server that is broken or is not Emby.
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

	s := &Server{keys: map[string]holder{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)

	// an API key's own session, which Emby shows to everyone and which names nobody
	s.sessions = append(s.sessions, session{DeviceID: "the-server-itself"})

	return s
}

// key mints a key no other holder has.
func (s *Server) key(h holder) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := fmt.Sprintf("%032x", len(s.keys)+0xabc0)
	s.keys[key] = h

	return key
}

// Viewer signs an ordinary user in on a device and gives back their key.
func (s *Server) Viewer(user, device string) string {
	key := s.key(holder{user: user})
	s.Active(user, device)

	return key
}

// Admin signs an administrator in on a device and gives back their key.
func (s *Server) Admin(user, device string) string {
	key := s.key(holder{user: user, admin: true})
	s.Active(user, device)

	return key
}

// Dormant gives a key to a user Emby holds no session for, as after a restart.
func (s *Server) Dormant(user string) string {
	return s.key(holder{user: user})
}

// APIKey mints an API key: an administrator's, and nobody's.
func (s *Server) APIKey() string {
	return s.key(holder{admin: true})
}

// Active gives a user a session on a device.
func (s *Server) Active(user, device string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sessions = append(s.sessions, session{UserName: user, DeviceID: device})
}

// Revoke takes a key away, as signing out does.
func (s *Server) Revoke(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.keys, key)
}

// Answer has the stand-in give one answer to every request, whatever it asks: a server that is broken, or is not Emby. A status of 0 puts it
// back to judging keys.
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

// refusal is what Emby says of a key it does not know.
const refusal = "Access token is invalid or expired."

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.asked = append(s.asked, Asked{Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone()})

	if s.answer != nil {
		w.WriteHeader(s.answer.status)
		_, _ = w.Write([]byte(s.answer.body))

		return
	}

	who, known := s.keys[presented(r)]
	if !known {
		http.Error(w, refusal, http.StatusUnauthorized)

		return
	}

	switch r.URL.Path {
	case "/Sessions":
		// a viewer is shown their own sessions and those that name nobody; an administrator everyone's
		shown := []session{}
		for _, each := range s.sessions {
			if who.admin || each.UserName == "" || each.UserName == who.user {
				shown = append(shown, each)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(shown)
	case "/Users/Query":
		if !who.admin {
			http.Error(w, "User "+who.user+" does not have access to ManageServer feature.", http.StatusForbidden)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Items":[],"TotalRecordCount":0}`))
	default:
		http.NotFound(w, r)
	}
}

// presented is the key Emby takes a request to carry. Measured on 4.10 and 4.11: the X-Emby-Token header comes before the sign-in headers, a
// header before the address, and X-Emby-Token in the address before api_key. A place given twice is read as both values run together, which is
// no key. The address's names are read in any case, and ApiKey is not one of them.
func presented(r *http.Request) string {
	for _, name := range []string{"X-Emby-Token", "X-Mediabrowser-Token"} {
		if values := r.Header.Values(name); len(values) > 0 {
			return strings.Join(values, ",")
		}
	}

	for _, name := range []string{"X-Emby-Authorization", "Authorization"} {
		if values := r.Header.Values(name); len(values) > 0 {
			return token(strings.Join(values, ","))
		}
	}

	query := map[string][]string{}
	for name, values := range r.URL.Query() {
		query[strings.ToLower(name)] = append(query[strings.ToLower(name)], values...)
	}

	for _, name := range []string{"x-emby-token", "api_key"} {
		if values := query[name]; len(values) > 0 {
			return strings.Join(values, ",")
		}
	}

	return ""
}

// token is the Token of a sign-in header, which Emby reads only under the Emby or MediaBrowser scheme.
func token(value string) string {
	scheme, rest, found := strings.Cut(value, " ")
	if !found || (!strings.EqualFold(scheme, "Emby") && !strings.EqualFold(scheme, "MediaBrowser")) {
		return ""
	}

	for part := range strings.SplitSeq(rest, ",") {
		name, text, _ := strings.Cut(strings.TrimSpace(part), "=")
		if strings.EqualFold(name, "Token") {
			return strings.Trim(text, `"`)
		}
	}

	return ""
}
