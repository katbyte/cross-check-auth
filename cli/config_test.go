package cli

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/katbyte/go-kt/settings"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const testUse = "cross-check-auth"

// alone cuts a test that runs the program whole off from the settings of whoever runs it: an empty home, which it gives back, and none of the
// program's variables set. It changes the process's environment, so such a test cannot run beside another.
func alone(t *testing.T) (home string) {
	t.Helper()

	home = t.TempDir()
	t.Setenv("HOME", home)

	root := &cobra.Command{Use: testUse}
	configureFlags(root, settingsFrom)
	root.PersistentFlags().VisitAll(func(fl *pflag.Flag) { t.Setenv(envName(fl.Name), "") })

	return home
}

// load reads a command line as the program does and fills the rest of the settings from the environment given and the settings file in home.
// Reading the settings is go-kt's and tested there; what is tested here is that every setting of this program is read that way.
func load(t *testing.T, home string, env map[string]string, args ...string) (*FlagData, error) {
	t.Helper()

	from := settingsFrom
	from.Home = home
	from.Getenv = func(name string) (string, bool) {
		value, set := env[name]

		return value, set
	}

	root := &cobra.Command{Use: testUse}
	f, fill := configureFlags(root, from)
	if err := root.ParseFlags(args); err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}

	return f, fill()
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// With nothing set the proxy is answered where the README says, a key is remembered as long as it says, and nothing is passed that should
// not be: it does not watch, and it refuses when the server cannot be asked.
func TestDefaults(t *testing.T) {
	t.Parallel()

	f, err := load(t, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if f.Listen != ":8099" || f.Remember != 5*time.Minute || f.RememberRefused != 30*time.Second || f.RememberName != 90*time.Minute || f.BypassFor != 90*time.Minute || f.BypassGrace != 10*time.Minute || f.State != "" || f.Timeout != 5*time.Second || f.Tries != 10 {
		t.Errorf("defaults = %s, remembering %s, %s and %s, bypassing for %s, waiting %s, %d tries; want :8099, 5m, 30s, 90m, 90m, 5s and 10", f.Listen, f.Remember, f.RememberRefused, f.RememberName, f.BypassFor, f.Timeout, f.Tries)
	}

	if f.Watch || f.Strict || f.PassWhenUnreachable || f.Plain.Allow || len(f.Plain.For) != 0 || len(f.TrustedProxies) != 0 || f.Kind != "" || f.Server != "" {
		t.Errorf("something is passed, allowed, trusted or named with nothing given: %+v", f)
	}
}

// Every setting is read from a flag, from the environment, which is how a container is given it, and from the settings file in the home folder.
// A flag beats the environment, and the environment the file.
func TestEverySettingIsReadFromAFlagTheEnvironmentAndTheHomeFile(t *testing.T) {
	t.Parallel()

	given := map[string]string{"kind": "emby", "server": "http://emby:8096", "listen": "127.0.0.1:9000", "watch": "true", "strict": "true", "open": "ping,connect", "close": "pictures", "pass-when-unreachable": "true", "remember": "10m", "remember-refused": "1m", "remember-name": "2h", "bypass-for": "3m", "bypass-grace": "1m", "state": "/var/lib/cross-check-auth/state.json", "timeout": "3s", "tries": "25", "trusted-proxies": "10.0.0.0/8,192.0.2.7", "allow-http": "true", "allow-http-for": "emby:8096"}
	want := FlagData{Kind: "emby", Server: "http://emby:8096", Listen: "127.0.0.1:9000", Watch: true, Strict: true, Open: []string{"ping", "connect"}, Close: []string{"pictures"}, PassWhenUnreachable: true, Remember: 10 * time.Minute, RememberRefused: time.Minute, RememberName: 2 * time.Hour, BypassFor: 3 * time.Minute, BypassGrace: time.Minute, State: "/var/lib/cross-check-auth/state.json", Timeout: 3 * time.Second, Tries: 25, TrustedProxies: []string{"10.0.0.0/8", "192.0.2.7"}, Plain: settings.PlainHTTP{Server: "the server", Secret: "each user's key", Allow: true, For: []string{"emby:8096"}}} //nolint:gosec // G101: words for the help, not a credential

	// a setting added to the program and not here would go untested; --config and --log are go-kt's own, and tested there
	root := &cobra.Command{Use: testUse}
	configureFlags(root, settingsFrom)
	root.PersistentFlags().VisitAll(func(fl *pflag.Flag) {
		if _, ok := given[fl.Name]; !ok && fl.Name != settings.ConfigFlag && fl.Name != settings.LogFlag {
			t.Errorf("--%s is not among the settings read here", fl.Name)
		}
	})

	args, lines := make([]string, 0, len(given)), make([]string, 0, len(given))
	env := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		args = append(args, "--"+name+"="+given[name])
		env[envName(name)] = given[name]
		lines = append(lines, strings.TrimPrefix(envName(name), settingsFrom.Prefix+"_")+"="+given[name])
	}

	home := t.TempDir()
	write(t, home, ".cross-check-auth", strings.Join(lines, "\n")+"\n")

	for way, from := range map[string]struct {
		home string
		env  map[string]string
		args []string
	}{
		"flags":           {t.TempDir(), nil, args},
		"the environment": {t.TempDir(), env, nil},
		"the home file":   {home, nil, nil},
	} {
		if got, err := load(t, from.home, from.env, from.args...); err != nil || !reflect.DeepEqual(*got, want) {
			t.Errorf("from %s = %+v (%v), want %+v", way, got, err, want)
		}
	}

	f, err := load(t, home, map[string]string{"CROSS_CHECK_AUTH_SERVER": "from-env", "CROSS_CHECK_AUTH_LISTEN": ":1"}, "--server", "from-flag")
	if err != nil || f.Server != "from-flag" || f.Listen != ":1" || f.Kind != "emby" {
		t.Errorf("with all three = %+v (%v), want the flag over the environment, and the environment over the file", f, err)
	}
}

// A setting left out or that cannot be right is said before anything is served, naming the flag and the variable, and never repeating a
// server address that may hold a password.
func TestSettingsThatCannotBeRightAreRefused(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		args []string
		want []string
	}{
		"no kind":                        {[]string{"--server", "http://127.0.0.1:8096"}, []string{"--kind", "CROSS_CHECK_AUTH_KIND", "emby"}},
		"a kind there is not":            {[]string{"--kind", "plex", "--server", "http://127.0.0.1:8096"}, []string{"--kind", "emby", `"plex"`}},
		"no server":                      {[]string{"--kind", "emby"}, []string{"--server", "CROSS_CHECK_AUTH_SERVER"}},
		"a server with no scheme":        {[]string{"--kind", "emby", "--server", "emby:8096"}, []string{"--server", "http://"}},
		"a server with a password":       {[]string{"--kind", "emby", "--server", "http://admin:hunter2@127.0.0.1:8096"}, []string{"--server", "no name or password"}},
		"a server with a query":          {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096/?api_key=hunter2"}, []string{"--server", "nothing after"}},
		"plain http over the network":    {[]string{"--kind", "emby", "--server", "http://emby:8096"}, []string{"plain http", "--allow-http-for emby:8096", "CROSS_CHECK_AUTH_ALLOW_HTTP_FOR", "--allow-http"}},
		"plain http allowed for another": {[]string{"--kind", "emby", "--server", "http://emby:8096", "--allow-http-for", "jellyfin:8096"}, []string{"plain http", "--allow-http-for emby:8096"}},
		"both ways of allowing it":       {[]string{"--kind", "emby", "--server", "http://emby:8096", "--allow-http", "--allow-http-for", "emby:8096"}, []string{"--allow-http", "narrows nothing"}},
		"a bypass shorter than nothing":  {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--bypass-for", "-1m"}, []string{"--bypass-for", "CROSS_CHECK_AUTH_BYPASS_FOR"}},
		"a grace shorter than nothing":   {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--bypass-grace", "-1m"}, []string{"--bypass-grace", "CROSS_CHECK_AUTH_BYPASS_GRACE"}},
		"no time to answer":              {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--timeout", "0s"}, []string{"--timeout", "CROSS_CHECK_AUTH_TIMEOUT"}},
		"nothing remembered":             {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--remember", "0s", "--remember-refused", "-1s"}, []string{"--remember ", "--remember-refused", "CROSS_CHECK_AUTH_REMEMBER_REFUSED"}},
		"no tries":                       {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--tries", "0"}, []string{"--tries", "-1"}},
		"a rule there is not, opened":    {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--open", "pign"}, []string{"--open", "CROSS_CHECK_AUTH_OPEN", `"pign"`, "emby has no", "ping", "forgot-password"}},
		"a rule there is not, closed":    {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--close", "ping,shares"}, []string{"--close", "CROSS_CHECK_AUTH_CLOSE", `"shares"`, "pictures"}},
		"another kind's rule":            {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--open", "quick-connect"}, []string{"--open", `"quick-connect"`, "emby has no"}},
		"a rule opened and closed":       {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--open", "ping", "--close", "Ping"}, []string{"--open", "--close", `"ping"`, "one or the other"}},
		"a bypass opened":                {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--open", "pictures"}, []string{"--open", `"pictures"`, "signed-in address"}},
		"a path where a name goes":       {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--close", "/System/Ping"}, []string{"--close", `"/system/ping"`, "name of a rule"}},
		"a proxy that is no address":     {[]string{"--kind", "emby", "--server", "http://127.0.0.1:8096", "--trusted-proxies", "10.0.0.0/8,the-proxy"}, []string{"--trusted-proxies", `"the-proxy"`}},
	} {
		f, err := load(t, t.TempDir(), nil, c.args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		_, err = f.options()
		if err == nil {
			t.Errorf("%s: accepted", name)

			continue
		}

		for _, part := range c.want {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: the refusal lacks %q: %s", name, part, err)
			}
		}
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: the refusal repeats a password: %s", name, err)
		}
	}
}

// Settings that can be right are taken: a server on this machine over plain http, one over https, one on the network once plain http is
// allowed for it, and proxies given as addresses or ranges.
func TestSettingsThatCanBeRightAreTaken(t *testing.T) {
	t.Parallel()

	for name, args := range map[string][]string{
		"this machine":               {"--kind", "emby", "--server", "http://127.0.0.1:8096"},
		"the kind in capitals":       {"--kind", "Emby", "--server", "http://localhost:8096"},
		"https":                      {"--kind", "emby", "--server", "https://emby.example.net"},
		"under a path":               {"--kind", "emby", "--server", "https://media.example.net/emby"},
		"plain http, allowed":        {"--kind", "emby", "--server", "http://emby:8096", "--allow-http"},
		"plain http, allowed for it": {"--kind", "emby", "--server", "http://emby:8096", "--allow-http-for", "emby:8096"},
		"no limit on tries":          {"--kind", "emby", "--server", "http://127.0.0.1:8096", "--tries", "-1"},
		"never a bypass":             {"--kind", "emby", "--server", "http://127.0.0.1:8096", "--bypass-for", "0"},
	} {
		f, err := load(t, t.TempDir(), nil, args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if _, err := f.options(); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}

	f, err := load(t, t.TempDir(), nil, "--kind", "emby", "--server", "http://127.0.0.1:8096", "--trusted-proxies", "10.0.0.0/8, 192.0.2.7,2001:db8::1")
	if err != nil {
		t.Fatal(err)
	}

	o, err := f.options()
	if err != nil {
		t.Fatal(err)
	}

	got := make([]string, len(o.Trusted))
	for i, prefix := range o.Trusted {
		got[i] = prefix.String()
	}
	if want := []string{"10.0.0.0/8", "192.0.2.7/32", "2001:db8::1/128"}; !slices.Equal(got, want) {
		t.Errorf("trusted proxies = %v, want %v", got, want)
	}
}
