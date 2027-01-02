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

	"github.com/katbyte/cross-check-auth/lib/gate"
	"github.com/katbyte/cross-check-auth/lib/plugins"
	"github.com/katbyte/cross-check-auth/lib/plugins/emby/embytest"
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
	write(t, alone(t), ".cross-check-auth", "NOT_A_SETTING=1\n")

	printed, err := run(t, "version")
	if err != nil || !strings.HasPrefix(printed, "cross-check-auth "+version.Version) {
		t.Errorf("version printed %q (%v)", printed, err)
	}

	if _, err := run(t, "paths", "--kind", "emby"); err == nil || !strings.Contains(err.Error(), "NOT_A_SETTING") {
		t.Errorf("a command that reads its settings ran beside a settings file that is wrong: %v", err)
	}
}

// The paths command lists every path of a kind with its reason, the ones an app in use asks for bare apart from the ones that need no key,
// and asks no server anything.
//
//nolint:paralleltest // alone sets the process's environment
func TestPathsListsEveryPathWithItsReason(t *testing.T) {
	alone(t)

	for name, kind := range everyKind() {
		printed, err := run(t, "paths", "--kind", name)
		if err != nil {
			t.Fatal(err)
		}

		bypass, rest, found := strings.Cut(printed, "Paths that carry no key by their nature.")
		playing, address, _ := strings.Cut(bypass, "Paths an app asks for with no key while it is in use.")
		open, optional, also := strings.Cut(rest, "Paths a setup can do without.")
		if !found || !also {
			t.Fatalf("the lists are not all there:\n%s", printed)
		}

		for _, p := range kind.Rules() {
			part := open
			switch {
			case p.Pass == plugins.BypassPlaying:
				part = playing
			case p.Pass == plugins.BypassIP:
				part = address
			case p.Optional:
				part = optional
			}

			if !strings.Contains(part, "  "+p.Path+"\n") || !strings.Contains(part, "\n  "+p.Name+": "+p.Why+"\n") {
				t.Errorf("%s is not in its list with its name and reason:\n%s", p.Path, printed)
			}

			if len(p.Except) > 0 && !strings.Contains(part, "  but not "+strings.Join(p.Except, ", ")+"\n") {
				t.Errorf("%s is listed without what it leaves out:\n%s", p.Path, printed)
			}
		}

		// strict, it lists what is passed then: nothing a setup can do without
		strict, err := run(t, "paths", "--kind", name, "--strict")
		if err != nil {
			t.Fatal(err)
		}

		if strings.Contains(strict, "Paths a setup can do without.") {
			t.Errorf("--strict still lists what it closes:\n%s", strict)
		}

		for _, p := range kind.Rules() {
			if listed := strings.Contains(strict, "  "+p.Path+"\n"); listed == p.Optional {
				t.Errorf("--strict: %s listed %v, optional %v:\n%s", p.Path, listed, p.Optional, strict)
			}
		}
	}

	if _, err := run(t, "paths"); err == nil || !strings.Contains(err.Error(), "--kind") {
		t.Errorf("with no kind named: %v, want to be told to name one", err)
	}
}

// everyKind is each plug-in the program has, by the name --kind takes.
func everyKind() map[string]plugins.Plugin {
	every := map[string]plugins.Plugin{}
	for name, plug := range plugged {
		every[name] = plug(plugins.Options{})
	}

	return every
}

// The docs list every path the program does, with its reason, so a reader copying a route from them misses none.
func TestTheDocsListEveryPath(t *testing.T) {
	t.Parallel()

	for name, kind := range everyKind() {
		docs, err := os.ReadFile(filepath.Join("..", "lib", "plugins", name, "README.md")) //nolint:gosec // G304: the page of a plug-in the program has
		if err != nil {
			t.Fatal(err)
		}

		for _, p := range kind.Rules() {
			if !strings.Contains(string(docs), "`"+p.Path+"`") {
				t.Errorf("lib/plugins/%s/README.md does not list %s", name, p.Path)
			}
			if !strings.Contains(string(docs), "**"+p.Why+"** Rule `"+p.Name+"`.") {
				t.Errorf("lib/plugins/%s/README.md does not give the reason for %s and its rule's name: %s, %s", name, p.Path, p.Why, p.Name)
			}

			for _, e := range p.Except {
				if !strings.Contains(string(docs), "`"+e+"`") {
					t.Errorf("lib/plugins/%s/README.md does not say %s leaves out %s", name, p.Path, e)
				}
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

	// a subtitle from a point in the film on: Emby answers it without a key, and it is on no list
	const subtitle = "/Videos/6/mediasource_6/Subtitles/2/0/Stream.srt"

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

// Strict, the same program refuses what a setup can do without and still lets a viewer sign in. Without it those are passed.
//
//nolint:paralleltest // alone sets the process's environment
func TestServeStrictClosesWhatASetupCanDoWithout(t *testing.T) {
	alone(t)

	for _, strict := range []bool{false, true} {
		s := embytest.New(t)

		var more []string
		if strict {
			more = []string{"--strict"}
		}

		at, _ := serving(t, s, more...)

		want := http.StatusOK
		if strict {
			want = http.StatusUnauthorized
		}

		for _, c := range []struct{ method, path string }{
			{"POST", "/emby/Users/ForgotPassword"},
			{"POST", "/emby/Users/ForgotPassword/Pin"},
			{"GET", "/emby/Connect/Exchange"},
			{"GET", "/emby/System/Ping"},
			{"OPTIONS", "/emby/Items"},
		} {
			if got := asked(t, at, c.method, c.path); got.status != want {
				t.Errorf("strict %v: %s %s with no key: %d, want %d", strict, c.method, c.path, got.status, want)
			}
		}

		for _, c := range []struct{ method, path string }{
			{"POST", "/emby/Users/AuthenticateByName"},
			{"GET", "/web/index.html"},
			{"GET", "/emby/System/Info/Public"},
		} {
			if got := asked(t, at, c.method, c.path); got.status != http.StatusOK {
				t.Errorf("strict %v: %s %s with no key: %d, want 200 either way", strict, c.method, c.path, got.status)
			}
		}
	}
}

// A rule is opened and closed by name: strict, one that was opened is still passed, and one that was closed needs a key though strict would
// have kept it. The log names the rule a request came under, and the start says what was closed that an app needs.
//
//nolint:paralleltest // alone sets the process's environment
func TestServeOpensAndClosesARuleByName(t *testing.T) {
	alone(t)

	s := embytest.New(t)
	at, printed := serving(t, s, "--strict", "--open", "ping, Connect", "--close", "before-sign-in")

	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/emby/System/Ping", http.StatusOK},
		{"GET", "/emby/Connect/Exchange", http.StatusOK},
		{"POST", "/emby/Users/ForgotPassword", http.StatusUnauthorized},
		{"OPTIONS", "/emby/Items", http.StatusUnauthorized},
		{"GET", "/emby/System/Info/Public", http.StatusUnauthorized},
		{"GET", "/emby/Users/Public", http.StatusUnauthorized},
		{"POST", "/emby/Users/AuthenticateByName", http.StatusOK},
		{"GET", "/web/index.html", http.StatusOK},
	} {
		if got := asked(t, at, c.method, c.path); got.status != c.want {
			t.Errorf("%s %s with no key: %d, want %d", c.method, c.path, got.status, c.want)
		}
	}

	lines := strings.Split(strings.TrimSpace(printed.String()), "\n")
	if len(lines) != 8 || !strings.Contains(lines[0], "rule=ping") || !strings.Contains(lines[1], "rule=connect") || strings.Contains(lines[2], "rule=") || strings.Contains(lines[4], "rule=") || !strings.Contains(lines[6], "rule=sign-in") || !strings.Contains(lines[7], "rule=web-app") {
		t.Errorf("the decisions on standard output:\n%s", printed.String())
	}
}

// The paths command lists what is passed once rules are opened and closed by name, and refuses a name the kind does not have.
//
//nolint:paralleltest // alone sets the process's environment
func TestPathsGoesByTheRulesOpenedAndClosed(t *testing.T) {
	alone(t)

	printed, err := run(t, "paths", "--kind", "audiobookshelf", "--strict", "--open", "ping", "--close", "sign-out,pages")
	if err != nil {
		t.Fatal(err)
	}

	for part, want := range map[string]bool{"  ping: ": true, "  /healthcheck\n": true, "since --open names them": true, "  feed: ": false, "  share: ": false, "  sign-out: ": false, "  /logout\n": false, "  pages: ": false, "  /login\n": true, "  buttons: ": true, "  sign-in: ": true, "  player: ": true, "unless --strict is set": false} {
		if strings.Contains(printed, part) != want {
			t.Errorf("listed %q: %v, want %v:\n%s", part, !want, want, printed)
		}
	}

	for _, args := range [][]string{{"--open", "pign"}, {"--close", "shares"}, {"--open", "live"}, {"--open", "feed", "--close", "feed"}} {
		if _, err := run(t, append([]string{"paths", "--kind", "audiobookshelf"}, args...)...); err == nil {
			t.Errorf("paths %v: accepted", args)
		}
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

// The health command passes while the program is up and fails when nothing answers. It asks where --listen says, on this machine when that
// names every address, and reads the setting from the environment as the image's health check leaves it to.
func TestHealthAsksTheRunningProgram(t *testing.T) {
	alone(t)

	at, _ := serving(t, embytest.New(t))

	_, port, err := net.SplitHostPort(at)
	if err != nil {
		t.Fatal(err)
	}

	for _, listen := range []string{at, ":" + port, "0.0.0.0:" + port} {
		if _, err := run(t, "health", "--listen", listen); err != nil {
			t.Errorf("--listen %s with the program up: %v", listen, err)
		}
	}

	if _, err := run(t, "health", "--listen", free(t)); err == nil {
		t.Error("nothing was listening, and the health check passed")
	}

	t.Setenv(envName("listen"), at)
	if _, err := run(t, "health"); err != nil {
		t.Errorf("with the address in the environment: %v", err)
	}
}
