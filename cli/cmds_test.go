package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/katbyte/crosscheckauth/lib/gate"
	"github.com/katbyte/crosscheckauth/lib/kinds"
	"github.com/katbyte/crosscheckauth/lib/kinds/emby"
	"github.com/katbyte/crosscheckauth/lib/kinds/emby/embytest"
	"github.com/katbyte/crosscheckauth/lib/kinds/jellyfin"
	"github.com/katbyte/go-kt/version"
)

// out is where a running program prints, read while it runs.
type out struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *out) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.buf.Write(p)
}

func (o *out) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.buf.String()
}

// run executes the program with these arguments, and gives back what it printed.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()

	root := Make()

	var printed out
	root.SetOut(&printed)
	root.SetErr(io.Discard)
	root.SetArgs(args)

	err := root.ExecuteContext(t.Context())

	return printed.String(), err
}

// The version command prints the version and reads no settings, so it runs beside a settings file that is wrong.
//
//nolint:paralleltest // alone sets the process's environment
func TestVersion(t *testing.T) {
	write(t, alone(t), ".crosscheckauth", "NOT_A_SETTING=1\n")

	printed, err := run(t, "version")
	if err != nil || !strings.HasPrefix(printed, "crosscheckauth "+version.Version) {
		t.Errorf("version printed %q (%v)", printed, err)
	}

	if _, err := run(t, "paths", "--kind", "emby"); err == nil || !strings.Contains(err.Error(), "NOT_A_SETTING") {
		t.Errorf("a command that reads its settings ran beside a settings file that is wrong: %v", err)
	}
}

// The paths command lists every path of a kind with its reason, the ones the server does not check apart from the ones that need no key, and
// asks no server anything.
//
//nolint:paralleltest // alone sets the process's environment
func TestPathsListsEveryPathWithItsReason(t *testing.T) {
	alone(t)

	for name, kind := range everyKind() {
		printed, err := run(t, "paths", "--kind", name)
		if err != nil {
			t.Fatal(err)
		}

		unchecked, open, found := strings.Cut(printed, "Paths that carry no key by their nature.")
		if !found || !strings.HasPrefix(unchecked, "Paths the "+name+" server answers without checking the key.") {
			t.Fatalf("the two lists are not both there:\n%s", printed)
		}

		for _, p := range kind.Paths() {
			part := unchecked
			if p.Open {
				part = open
			}

			if !strings.Contains(part, "  "+p.Template+"\n") || !strings.Contains(part, p.Why) {
				t.Errorf("%s is not in its list with its reason:\n%s", p.Template, printed)
			}
		}
	}

	if _, err := run(t, "paths"); err == nil || !strings.Contains(err.Error(), "--kind") {
		t.Errorf("with no kind named: %v, want to be told to name one", err)
	}
}

// everyKind is each kind of server the program knows, by the name --kind takes.
func everyKind() map[string]kinds.Kind {
	return map[string]kinds.Kind{emby.Name: emby.New(emby.Options{}), jellyfin.Name: jellyfin.New(jellyfin.Options{})}
}

// The docs list every path the program does, with its reason, so a reader copying a route from them misses none.
func TestTheDocsListEveryPath(t *testing.T) {
	t.Parallel()

	if len(everyKind()) != len(kindNames) {
		t.Fatalf("the tests know %d kinds and the program %d", len(everyKind()), len(kindNames))
	}

	for name, kind := range everyKind() {
		docs, err := os.ReadFile(filepath.Join("..", "docs", name+".md")) //nolint:gosec // G304: the page of a kind the program names
		if err != nil {
			t.Fatal(err)
		}

		for _, p := range kind.Paths() {
			if !strings.Contains(string(docs), "`"+p.Template+"`") {
				t.Errorf("docs/%s.md does not list %s", name, p.Template)
			}
			if !strings.Contains(string(docs), p.Why) {
				t.Errorf("docs/%s.md does not give the reason for %s: %s", name, p.Template, p.Why)
			}
		}
	}
}

// free is an address on this machine nothing is listening on.
func free(t *testing.T) string {
	t.Helper()

	ln := listening(t, "127.0.0.1:0")
	defer func() { _ = ln.Close() }()

	return ln.Addr().String()
}

// listening is a listener on an address, for a test to hold or to give up.
func listening(t *testing.T, at string) net.Listener {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", at)
	if err != nil {
		t.Fatal(err)
	}

	return ln
}

// serving runs the serve command against a stand-in Emby until the test ends, and gives back where it listens and what it prints.
func serving(t *testing.T, s *embytest.Server, more ...string) (at string, printed *out) {
	t.Helper()

	at = free(t)
	root := Make()

	printed = &out{}
	root.SetOut(printed)
	root.SetErr(io.Discard)
	root.SetArgs(append([]string{"serve", "--kind", "emby", "--server", s.URL, "--listen", at}, more...))

	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- root.ExecuteContext(ctx) }()

	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("serve ended with %v", err)
		}
	})

	for range 200 {
		if healthy(t, at) {
			return at, printed
		}

		select {
		case err := <-done:
			t.Fatalf("serve ended before it answered: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}

	t.Fatal("serve did not answer its health check in two seconds")

	return "", nil
}

// healthy reports whether the program answers its health check.
func healthy(t *testing.T, at string) bool {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+at+"/healthz", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}

// answer is what the program answered a proxy.
type answer struct {
	status     int
	user, from string
}

// asked is a proxy's question to the running program about a viewer's request, and its answer.
func asked(t *testing.T, at, method, address string) answer {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+at+"/", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-Method", method)
	req.Header.Set("X-Forwarded-Uri", address)
	req.Header.Set("X-Forwarded-For", "203.0.113.9")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	return answer{status: resp.StatusCode, user: resp.Header.Get(gate.UserHeader), from: resp.Header.Get(gate.UserFromHeader)}
}

// The program whole: a proxy's question is answered by the server's own word on the key, a pass names who is signed in, and each decision is a
// line on standard output that holds no key.
//
//nolint:paralleltest // alone sets the process's environment
func TestServeAnswersAProxy(t *testing.T) {
	alone(t)

	s := embytest.New(t)
	alice := s.Viewer("alice", "alices-phone")
	at, printed := serving(t, s)

	const subtitle = "/Videos/6/mediasource_6/Subtitles/2/Stream.srt"

	if got := asked(t, at, "GET", subtitle); got.status != http.StatusUnauthorized {
		t.Errorf("no key: %d, want 401", got.status)
	}
	if got := asked(t, at, "GET", subtitle+"?api_key=0123456789abcdef0123456789abcdef"); got.status != http.StatusUnauthorized {
		t.Errorf("a made-up key: %d, want 401", got.status)
	}
	if got := asked(t, at, "GET", subtitle+"?api_key="+alice); got.status != http.StatusOK || got.user != "alice" || got.from != gate.FromKey {
		t.Errorf("alice's key: %d as %q, want 200 as alice", got.status, got.user)
	}
	if got := asked(t, at, "POST", "/emby/Users/AuthenticateByName"); got.status != http.StatusOK || got.user != "alice" || got.from != gate.FromMemory {
		t.Errorf("signing in: %d as %q from %q; want 200 and alice from memory", got.status, got.user, got.from)
	}

	lines := strings.Split(strings.TrimSpace(printed.String()), "\n")
	if len(lines) != 4 || !strings.Contains(lines[0], "msg=refuse") || !strings.Contains(lines[0], "key=nowhere") || !strings.Contains(lines[2], "msg=pass") || !strings.Contains(lines[2], "user=alice") || !strings.Contains(lines[3], `why="open path"`) {
		t.Errorf("the decisions on standard output:\n%s", printed.String())
	}
	if strings.Contains(printed.String(), alice) {
		t.Error("a key is on standard output")
	}
}

// Watching, the same program passes what it would have refused and says so.
//
//nolint:paralleltest // alone sets the process's environment
func TestServeWatching(t *testing.T) {
	alone(t)

	s := embytest.New(t)
	at, printed := serving(t, s, "--watch")

	if got := asked(t, at, "GET", "/emby/Items"); got.status != http.StatusOK {
		t.Errorf("no key, watching: %d, want 200", got.status)
	}
	if !strings.Contains(printed.String(), `msg="would refuse"`) {
		t.Errorf("the decision does not say it would have been refused: %s", printed.String())
	}
}

// Settings that cannot be right stop serve before it listens.
//
//nolint:paralleltest // alone sets the process's environment
func TestServeRefusesSettingsThatCannotBeRight(t *testing.T) {
	alone(t)

	if _, err := run(t, "serve", "--kind", "emby", "--server", "http://emby:8096", "--listen", "127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "plain http") {
		t.Errorf("a plain http server on the network: %v, want it refused", err)
	}

	taken := free(t)
	ln := listening(t, taken)
	defer func() { _ = ln.Close() }()

	if _, err := run(t, "serve", "--kind", "emby", "--server", "http://127.0.0.1:8096", "--listen", taken); err == nil || !strings.Contains(err.Error(), taken) {
		t.Errorf("an address already taken: %v, want it named", err)
	}
}
