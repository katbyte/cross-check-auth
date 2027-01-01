// Package audiobookshelftest is a stand-in for an Audiobookshelf server that judges keys the way a real one was measured to: which places it reads a
// key from, which wins when a request carries two, and what its door answers a user, an API key and a stranger. The tests of the Audiobookshelf
// plug-in ask it in a real server's place.
package audiobookshelftest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Server is the stand-in. Its keys are whatever a test gives it.
type Server struct {
	*httptest.Server

	mu     sync.Mutex
	keys   map[string]string
	asked  []Asked
	answer *canned
}

// canned is an answer given to every request whatever it asks, for a server that is broken or is not Audiobookshelf.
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

// Token is a key written the way Audiobookshelf writes one: three parts, the middle one saying whose it is and, unless lasts is 0, when it ends.
// No server knows it until one is told.
func Token(user string, lasts time.Duration, n int) string {
	part := func(v any) string {
		text, _ := json.Marshal(v) //nolint:errchkjson // a map of text and numbers always marshals

		return base64.RawURLEncoding.EncodeToString(text)
	}

	said := map[string]any{"userId": user, "username": user, "type": "access", "jti": n}
	if lasts != 0 {
		said["exp"] = time.Now().Add(lasts).Unix()
	}

	return part(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." + part(said) + "." + fmt.Sprintf("%043x", n+0xabc0)
}

// key mints a key no other holder has, for a user.
func (s *Server) key(user string, lasts time.Duration) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := Token(user, lasts, len(s.keys))
	s.keys[key] = user

	return key
}

// User signs a user in and gives back their key, which lasts an hour.
func (s *Server) User(name string) string { return s.key(name, time.Hour) }

// APIKey mints an API key for a user, which has no end.
func (s *Server) APIKey(name string) string { return s.key(name, 0) }

// Ended is a key of a user's whose time is up, which no server accepts.
func (*Server) Ended(name string) string { return Token(name, -time.Hour, 0xe4ded) }

// Answer has the stand-in give one answer to every request, whatever it asks: a server that is broken, or is not Audiobookshelf. A status of 0
// puts it back to judging keys.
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

	// Audiobookshelf reads a path under its base path or without it
	if path := strings.TrimPrefix(r.URL.Path, "/audiobookshelf"); path != "/api/me" {
		http.NotFound(w, r)

		return
	}

	user, known := s.keys[presented(r)]
	if !known {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"id": user, "username": user, "type": "user", "isActive": true})
}

// presented is the key Audiobookshelf takes a request for its API to carry. Measured on 3.0.1: the second word of the first Authorization header
// when the first is Bearer, in any case, comes before token in the address, whose name is read as written, and token given twice is no key. A
// cookie is not read.
func presented(r *http.Request) string {
	if words := strings.Fields(r.Header.Get("Authorization")); len(words) >= 2 && strings.EqualFold(words[0], "Bearer") {
		return words[1]
	}

	if tokens := r.URL.Query()["token"]; len(tokens) == 1 {
		return tokens[0]
	}

	return ""
}
