// Package answers remembers what the server said of a key, so nearly every request is answered from memory and the server is asked only about a key
// not seen lately. It also keeps made-up keys from becoming a flood of questions to the server.
//
// Nothing here holds a key: an answer is kept under a hash of it.
package answers

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"

	"github.com/katbyte/cross-check-auth/lib/plugins"
)

// What is what became of a request's keys.
type What int

const (
	// Accepted is a key the server took.
	Accepted What = iota
	// Refused is a key the server did not take.
	Refused
	// TooMany is a key not tried, because its address has sent too many the server refused.
	TooMany
	// Unreachable is a key not judged, because the server could not be asked.
	Unreachable
)

// Said is the answer for one request's keys.
type Said struct {
	What What
	// User is who an accepted key signs in as, "" when the server does not say.
	User string
	// Asked is whether the server was asked for this request, rather than the answer coming from memory.
	Asked bool
	// Err is why the server could not be asked.
	Err error
}

// The defaults, each a setting.
const (
	DefaultRemember        = 5 * time.Minute
	DefaultRememberRefused = 30 * time.Second
	DefaultTries           = 10
)

const (
	// triesWindow is how long an address's refused keys count against it.
	triesWindow = time.Minute
	// hold is how long the server is left alone after it could not be asked, so a server that is restarting is not met by every waiting request.
	hold = 2 * time.Second
	// atOnce is the most questions put to the server at one time.
	atOnce = 8
	// most is the most answers and addresses kept. Past it the oldest go first.
	most = 50000
)

// Options are what a Book is made with.
type Options struct {
	// Ask puts keys to the server: a kind's Ask.
	Ask func(ctx context.Context, keys plugins.Keys) (plugins.Answer, error)
	// Remember is how long an accepted key is passed without asking again, so how long a key taken away keeps working; 0 is DefaultRemember.
	Remember time.Duration
	// RememberRefused is how long a refused key is refused without asking again; 0 is DefaultRememberRefused.
	RememberRefused time.Duration
	// Tries is how many refused keys one address may send in a minute before its next unknown key is refused unasked; 0 is DefaultTries, negative
	// is no limit.
	Tries int
	// Now is the clock, for a test; nil is time.Now.
	Now func() time.Time
}

// Book is the memory of answers.
type Book struct {
	o Options

	mu      sync.Mutex
	answers map[[sha256.Size]byte]answer
	asking  map[[sha256.Size]byte]*question
	refused map[string]tally
	// heldUntil is when the server may next be asked, after it could not be
	heldUntil time.Time
	heldFor   error

	slots chan struct{}
}

// answer is one remembered answer.
type answer struct {
	accepted bool
	user     string
	until    time.Time
}

// question is a question being put to the server, for others with the same keys to wait on.
type question struct {
	done chan struct{}
	said Said
}

// tally is how many refused keys an address has sent since a time.
type tally struct {
	n     int
	since time.Time
}

// New makes an empty Book.
func New(o Options) *Book {
	if o.Remember <= 0 {
		o.Remember = DefaultRemember
	}
	if o.RememberRefused <= 0 {
		o.RememberRefused = DefaultRememberRefused
	}
	if o.Tries == 0 {
		o.Tries = DefaultTries
	}
	if o.Now == nil {
		o.Now = time.Now
	}

	return &Book{o: o, answers: map[[sha256.Size]byte]answer{}, asking: map[[sha256.Size]byte]*question{}, refused: map[string]tally{}, slots: make(chan struct{}, atOnce)}
}

// Recall is the answer for keys if memory holds one, without asking the server.
func (b *Book) Recall(keys plugins.Keys) (Said, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.held(keys.Hash())
}

// held is the answer memory holds under a hash, if it is still in date. The caller holds the lock.
func (b *Book) held(hash [sha256.Size]byte) (Said, bool) {
	a, found := b.answers[hash]
	if !found || !b.o.Now().Before(a.until) {
		return Said{}, false
	}
	if !a.accepted {
		return Said{What: Refused}, true
	}

	return Said{What: Accepted, User: a.user}, true
}

// Of is the answer for the keys of a request from the address client: from memory when it holds one, and otherwise the server's. Requests that
// arrive together with the same keys share one question.
func (b *Book) Of(ctx context.Context, client string, keys plugins.Keys) Said {
	hash := keys.Hash()

	b.mu.Lock()
	if said, found := b.held(hash); found {
		b.mu.Unlock()

		return said
	}

	now := b.o.Now()
	if t := b.refused[client]; b.o.Tries > 0 && t.n >= b.o.Tries && now.Sub(t.since) < triesWindow {
		b.mu.Unlock()

		return Said{What: TooMany}
	}

	if now.Before(b.heldUntil) {
		err := b.heldFor
		b.mu.Unlock()

		return Said{What: Unreachable, Err: err}
	}

	q, waiting := b.asking[hash]
	if !waiting {
		q = &question{done: make(chan struct{})}
		b.asking[hash] = q
	}
	b.mu.Unlock()

	if waiting {
		select {
		case <-q.done:
			return q.said
		case <-ctx.Done():
			return Said{What: Unreachable, Err: ctx.Err()}
		}
	}

	// the question outlives the request that started it: others may be waiting on it, and its answer is worth remembering either way
	q.said = b.ask(context.WithoutCancel(ctx), keys)

	b.mu.Lock()
	b.note(hash, client, q.said)
	delete(b.asking, hash)
	b.mu.Unlock()

	close(q.done)

	return q.said
}

// ask puts one question to the server, once fewer than atOnce are being asked.
func (b *Book) ask(ctx context.Context, keys plugins.Keys) Said {
	b.slots <- struct{}{}
	defer func() { <-b.slots }()

	// the server may have stopped answering while this one waited its turn
	b.mu.Lock()
	held, why := b.o.Now().Before(b.heldUntil), b.heldFor
	b.mu.Unlock()

	if held {
		return Said{What: Unreachable, Err: why}
	}

	answer, err := b.o.Ask(ctx, keys)
	switch {
	case err != nil:
		return Said{What: Unreachable, Asked: true, Err: err}
	case answer.Accepted:
		return Said{What: Accepted, User: answer.User, Asked: true}
	default:
		return Said{What: Refused, Asked: true}
	}
}

// note remembers an answer just given. One that is no answer, a server that could not be asked, is not remembered: the server is left alone
// for a moment instead.
func (b *Book) note(hash [sha256.Size]byte, client string, said Said) {
	now := b.o.Now()

	switch said.What {
	case Accepted:
		b.keep(hash, answer{accepted: true, user: said.User, until: now.Add(b.o.Remember)})
	case Refused:
		b.keep(hash, answer{until: now.Add(b.o.RememberRefused)})

		t := b.refused[client]
		if now.Sub(t.since) >= triesWindow {
			t = tally{since: now}
		}
		t.n++

		if len(b.refused) >= most {
			for address, old := range b.refused {
				if now.Sub(old.since) >= triesWindow {
					delete(b.refused, address)
				}
			}
		}
		b.refused[client] = t
	case Unreachable:
		b.heldUntil, b.heldFor = now.Add(hold), said.Err
	case TooMany:
	}
}

// keep stores an answer, making room first when memory is full: answers past their time go, and if that frees nothing, a tenth of the rest.
func (b *Book) keep(hash [sha256.Size]byte, a answer) {
	if len(b.answers) >= most {
		now := b.o.Now()
		for old, kept := range b.answers {
			if !now.Before(kept.until) {
				delete(b.answers, old)
			}
		}

		drop := len(b.answers) - most*9/10
		for old := range b.answers {
			if drop <= 0 {
				break
			}
			delete(b.answers, old)
			drop--
		}
	}

	b.answers[hash] = a
}
