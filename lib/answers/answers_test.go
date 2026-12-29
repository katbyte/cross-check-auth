package answers_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/katbyte/cross-check-auth/lib/answers"
	"github.com/katbyte/cross-check-auth/lib/plugins"
)

// server is a made-up server: it accepts the keys it is given, counts how often it is asked, and can be taken down.
type server struct {
	mu    sync.Mutex
	users map[string]string
	down  error
	asked int
}

func (s *server) ask(_ context.Context, keys plugins.Keys) (plugins.Answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.asked++
	if s.down != nil {
		return plugins.Answer{}, s.down
	}

	user, accepted := s.users[keys.Header.Get("Key")]

	return plugins.Answer{Accepted: accepted, User: user}, nil
}

func (s *server) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.asked
}

func (s *server) set(down error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.down = down
}

func (s *server) revoke(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.users, key)
}

// key is a request's keys holding one key.
func key(k string) plugins.Keys {
	return plugins.Keys{Found: []string{"header Key"}, Header: http.Header{"Key": {k}}}
}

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

// book is a Book over a made-up server that knows alice's key, and the clock it runs by.
func book(o answers.Options) (*answers.Book, *server, *clock) {
	s := &server{users: map[string]string{"alices": "alice", "nobodys": ""}}
	c := &clock{now: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)}

	o.Ask, o.Now = s.ask, c.Now

	return answers.New(o), s, c
}

const home = "203.0.113.9"

// An accepted key is asked about once and then answered from memory, with the name the server gave, until its time is up. That time is how long
// a key that was taken away keeps working.
func TestAnAcceptedKeyIsRememberedForAWhile(t *testing.T) {
	t.Parallel()

	b, s, c := book(answers.Options{Remember: 5 * time.Minute})

	first := b.Of(t.Context(), home, key("alices"))
	if first.What != answers.Accepted || first.User != "alice" || !first.Asked {
		t.Fatalf("first = %+v, want accepted as alice, asked", first)
	}

	s.revoke("alices")
	c.pass(4*time.Minute + 59*time.Second)

	again := b.Of(t.Context(), home, key("alices"))
	if again.What != answers.Accepted || again.User != "alice" || again.Asked || s.count() != 1 {
		t.Errorf("within the time = %+v after %d questions, want accepted as alice from memory after 1", again, s.count())
	}

	if said, known := b.Recall(key("alices")); !known || said.What != answers.Accepted || said.User != "alice" {
		t.Errorf("Recall = %+v (%v), want accepted as alice", said, known)
	}

	c.pass(2 * time.Second)

	if _, known := b.Recall(key("alices")); known {
		t.Error("Recall still knows the key once its time is up")
	}
	if after := b.Of(t.Context(), home, key("alices")); after.What != answers.Refused || !after.Asked || s.count() != 2 {
		t.Errorf("once its time is up = %+v after %d questions, want the server asked again and its refusal", after, s.count())
	}
}

// A refused key is remembered too, for a shorter time, so the same made-up key sent over and over is one question.
func TestARefusedKeyIsRememberedForAShorterWhile(t *testing.T) {
	t.Parallel()

	b, s, c := book(answers.Options{RememberRefused: 30 * time.Second})

	for range 50 {
		if said := b.Of(t.Context(), home, key("made-up")); said.What != answers.Refused {
			t.Fatalf("a made-up key = %+v, want refused", said)
		}
	}
	if s.count() != 1 {
		t.Errorf("the server was asked %d times about one made-up key, want once", s.count())
	}

	c.pass(31 * time.Second)
	b.Of(t.Context(), home, key("made-up"))

	if s.count() != 2 {
		t.Errorf("the server was asked %d times once the refusal's time was up, want twice", s.count())
	}
}

// An address that keeps sending keys the server refuses stops having them tried: the next key it has not sent before is refused without the
// server being asked. A key already accepted still passes from there, another address is not held to it, and it ends after a minute.
func TestMadeUpKeysDoNotBecomeAFlood(t *testing.T) {
	t.Parallel()

	b, s, c := book(answers.Options{Tries: 3})

	if said := b.Of(t.Context(), home, key("alices")); said.What != answers.Accepted {
		t.Fatalf("alice's key = %+v", said)
	}

	for i := range 3 {
		if said := b.Of(t.Context(), home, key(fmt.Sprint("made-up-", i))); said.What != answers.Refused {
			t.Fatalf("made-up key %d = %+v, want refused", i, said)
		}
	}

	asked := s.count()
	for i := 3; i < 100; i++ {
		if said := b.Of(t.Context(), home, key(fmt.Sprint("made-up-", i))); said.What != answers.TooMany || said.Asked {
			t.Fatalf("made-up key %d = %+v, want too many, unasked", i, said)
		}
	}
	if s.count() != asked {
		t.Errorf("the server was asked %d more times after the limit", s.count()-asked)
	}

	if said := b.Of(t.Context(), home, key("alices")); said.What != answers.Accepted {
		t.Errorf("alice's key from the same address = %+v, want accepted from memory", said)
	}
	if said := b.Of(t.Context(), "198.51.100.7", key("nobodys")); said.What != answers.Accepted || !said.Asked {
		t.Errorf("a key from another address = %+v, want the server asked", said)
	}

	c.pass(61 * time.Second)

	if said := b.Of(t.Context(), home, key("made-up-again")); said.What != answers.Refused || !said.Asked {
		t.Errorf("a minute later = %+v, want the server asked again", said)
	}
}

// With a negative limit every unknown key is tried.
func TestTheLimitCanBeTurnedOff(t *testing.T) {
	t.Parallel()

	b, s, _ := book(answers.Options{Tries: -1})

	for i := range 40 {
		if said := b.Of(t.Context(), home, key(fmt.Sprint("made-up-", i))); said.What != answers.Refused {
			t.Fatalf("made-up key %d = %+v, want refused", i, said)
		}
	}
	if s.count() != 40 {
		t.Errorf("the server was asked %d times, want 40", s.count())
	}
}

// A server that could not be asked is not an answer and is not remembered as one. The server is left alone for a moment, so that one restarting
// is not met by every request that was waiting, and then asked again.
func TestAServerThatCannotBeAskedIsNotRemembered(t *testing.T) {
	t.Parallel()

	b, s, c := book(answers.Options{})
	down := errors.New("connection refused")
	s.set(down)

	first := b.Of(t.Context(), home, key("alices"))
	if first.What != answers.Unreachable || !first.Asked || !errors.Is(first.Err, down) {
		t.Fatalf("with the server down = %+v, want unreachable and why", first)
	}

	for range 20 {
		if said := b.Of(t.Context(), home, key("alices")); said.What != answers.Unreachable || said.Asked {
			t.Fatalf("a moment later = %+v, want unreachable without asking", said)
		}
	}
	if s.count() != 1 {
		t.Errorf("the server was asked %d times in the moment after it failed, want once", s.count())
	}

	s.set(nil)
	c.pass(3 * time.Second)

	if said := b.Of(t.Context(), home, key("alices")); said.What != answers.Accepted || said.User != "alice" || !said.Asked {
		t.Errorf("once it is back = %+v, want accepted as alice", said)
	}

	// and being unreachable never counted against the address
	b2, s2, c2 := book(answers.Options{Tries: 2})
	s2.set(down)
	for range 5 {
		b2.Of(t.Context(), home, key("alices"))
		c2.pass(3 * time.Second)
	}
	s2.set(nil)

	if said := b2.Of(t.Context(), home, key("alices")); said.What != answers.Accepted {
		t.Errorf("after five failed questions = %+v, want accepted: a server being down is not the address's doing", said)
	}
}

// Requests that arrive together with the same key share one question, and all get its answer.
func TestRequestsTogetherShareOneQuestion(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var asked atomic.Int32
		release := make(chan struct{})

		b := answers.New(answers.Options{Ask: func(context.Context, plugins.Keys) (plugins.Answer, error) {
			asked.Add(1)
			<-release

			return plugins.Answer{Accepted: true, User: "alice"}, nil
		}})

		said := make([]answers.Said, 25)
		var wg sync.WaitGroup
		for i := range said {
			wg.Go(func() { said[i] = b.Of(t.Context(), home, key("alices")) })
		}

		synctest.Wait()
		if n := asked.Load(); n != 1 {
			t.Errorf("%d questions for 25 requests with one key, want 1", n)
		}

		close(release)
		wg.Wait()

		for i, each := range said {
			if each.What != answers.Accepted || each.User != "alice" {
				t.Errorf("request %d = %+v, want accepted as alice", i, each)
			}
		}
	})
}

// A request that gives up while it waits on another's question gets no answer, and costs the others nothing: the question goes on, and its
// answer is remembered.
func TestARequestThatLeavesDoesNotLoseTheAnswer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var asked atomic.Int32

		b := answers.New(answers.Options{Ask: func(ctx context.Context, _ plugins.Keys) (plugins.Answer, error) {
			asked.Add(1)
			<-release

			return plugins.Answer{Accepted: ctx.Err() == nil, User: "alice"}, nil
		}})

		// the one that asks leaves too, and the question must still be put with a context that has not ended
		leaving, leave := context.WithCancel(t.Context())

		var first, second answers.Said
		var wg sync.WaitGroup
		wg.Go(func() { first = b.Of(leaving, home, key("alices")) })
		synctest.Wait()
		wg.Go(func() { second = b.Of(leaving, home, key("alices")) })
		synctest.Wait()

		leave()
		synctest.Wait()

		if second.What != answers.Unreachable {
			t.Errorf("the request that left while waiting = %+v, want no answer", second)
		}

		close(release)
		wg.Wait()

		if first.What != answers.Accepted {
			t.Errorf("the question = %+v, want it answered though its request had left", first)
		}
		if said, known := b.Recall(key("alices")); !known || said.What != answers.Accepted || asked.Load() != 1 {
			t.Errorf("afterwards Recall = %+v (%v) after %d questions, want the answer remembered from 1", said, known, asked.Load())
		}
	})
}
