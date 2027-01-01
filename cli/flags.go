package cli

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/katbyte/cross-check-auth/lib/answers"
	"github.com/katbyte/cross-check-auth/lib/gate"
	"github.com/katbyte/cross-check-auth/lib/plugins"
	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/go-kt/settings"
	"github.com/katbyte/pandorest/client"
	"github.com/spf13/cobra"
)

// toolName is what the program is called, in its help and its log.
const toolName = "cross-check-auth"

// defaultListen is where a proxy asks unless the settings say otherwise.
const defaultListen = ":8099"

// defaultTimeout is how long the server has to answer about a key.
const defaultTimeout = 5 * time.Second

// settingsFrom is where a setting not typed on the command line comes from: the environment, CROSS_CHECK_AUTH_SERVER for --server, and then the
// settings file in the home folder.
var settingsFrom = settings.From{Prefix: "CROSS_CHECK_AUTH", File: "." + toolName}

// envName is the environment variable a setting is also read from, for a message to name beside its flag.
func envName(flag string) string {
	return settingsFrom.EnvName(flag)
}

// FlagData is every setting the program takes. The command line fills what was typed, and the rest come from the environment and the settings
// file.
type FlagData struct {
	Kind                string
	Server              string
	Listen              string
	Watch               bool
	Strict              bool
	Open                []string
	Close               []string
	PassWhenUnreachable bool
	Remember            time.Duration
	RememberRefused     time.Duration
	RememberName        time.Duration
	BypassFor           time.Duration
	BypassGrace         time.Duration
	State               string
	Timeout             time.Duration
	Tries               int
	TrustedProxies      []string
	// Plain is how far the server may be reached over plain http
	Plain settings.PlainHTTP
}

// configureFlags gives the root command a flag for every setting, and --config. The settings are what the flags fill, and load fills the ones not
// typed on the command line from where from says: a command that reads a setting calls it first, and one that reads none, as version, still
// runs beside a settings file that is wrong.
func configureFlags(root *cobra.Command, from settings.From) (f *FlagData, load func() error) {
	pflags := root.PersistentFlags()
	f = &FlagData{Plain: settings.PlainHTTP{Server: "the server", Secret: "each user's key"}} //nolint:gosec // G101: words for the help, not a credential

	pflags.StringVar(&f.Kind, "kind", "", "the kind of server: "+strings.Join(kindNames, ", "))
	pflags.StringVar(&f.Server, "server", "", "the server's own address, e.g. http://emby:8096, where keys are tried: not the public address, which would send each question back through the proxy")
	pflags.StringVar(&f.Listen, "listen", defaultListen, "answer the proxy on this address; keep it where only the proxy can reach it")
	pflags.BoolVar(&f.Watch, "watch", false, "pass every request, and log what would have been refused: for seeing what a rule would break before it is enforced")
	pflags.BoolVar(&f.Strict, "strict", false, "pass with no key only what no setup can do without: other ways to sign in, a forgotten password, a monitor's ping and a browser's question from another site then need a key")
	pflags.StringSliceVar(&f.Open, "open", nil, "rules --strict leaves passed with no key, by the names the paths command prints, e.g. ping")
	pflags.StringSliceVar(&f.Close, "close", nil, "rules whose paths need a key whatever else is set, by the names the paths command prints, e.g. share")
	pflags.BoolVar(&f.PassWhenUnreachable, "pass-when-unreachable", false, "pass a request whose key cannot be judged because the server cannot be asked; unset, it is refused")
	pflags.DurationVar(&f.Remember, "remember", answers.DefaultRemember, "how long an accepted key is passed without asking the server again, so how long a key taken away keeps working")
	pflags.DurationVar(&f.RememberRefused, "remember-refused", answers.DefaultRememberRefused, "how long a refused key is refused without asking the server again")
	pflags.DurationVar(&f.BypassFor, "bypass-for", gate.DefaultBypass, "how long after a request with a key an address may ask the few paths an app in use asks for with no key; 0 for never")
	pflags.DurationVar(&f.BypassGrace, "bypass-grace", gate.DefaultGrace, "how long after starting those paths pass with no key from any address, while it learns again who is signed in; skipped when --state was read back; 0 for never")
	pflags.StringVar(&f.State, "state", "", "a file that keeps who is signed in at each address across restarts: addresses and names, never keys")
	pflags.DurationVar(&f.RememberName, "remember-name", gate.DefaultRememberName, "how long an address keeps the name of whoever last signed in from it, for naming a request that carries no key")
	pflags.DurationVar(&f.Timeout, "timeout", defaultTimeout, "how long the server has to answer about a key before it counts as unreachable")
	pflags.IntVar(&f.Tries, "tries", answers.DefaultTries, "how many refused keys one address may send in a minute before its next unknown key is refused without asking the server; -1 for no limit")
	pflags.StringSliceVar(&f.TrustedProxies, "trusted-proxies", nil, "addresses or ranges of other proxies between the user and the one that asks, e.g. 10.0.0.0/8: their word on where a request came from is taken")
	settings.PlainHTTPFlags(pflags, &f.Plain)
	settings.Flags(pflags, from)

	return f, func() error { return settings.Load(pflags, from) }
}

// listing is the plug-in the settings name, for listing its paths: no server is needed for that, and none is asked.
func (f *FlagData) listing() (plugins.Plugin, error) {
	if f.Kind == "" {
		return nil, fmt.Errorf("no kind of server: set --kind (%s) to %s", envName("kind"), strings.Join(kindNames, " or "))
	}
	if _, known := plugged[strings.ToLower(f.Kind)]; !known {
		return nil, fmt.Errorf("--kind (%s) takes %s, and not %q", envName("kind"), strings.Join(kindNames, " or "), f.Kind)
	}

	if err := f.named(); err != nil {
		return nil, err
	}

	return f.made(nil), nil
}

// made is the plug-in the settings name, for a server. What is sent to the server is traced to the process's log at --log trace, every key blanked.
func (f *FlagData) made(server *url.URL) plugins.Plugin {
	return plugged[strings.ToLower(f.Kind)](plugins.Options{Server: server, Timeout: f.Timeout, Log: clog.Log, Strict: f.Strict, Open: tidy(f.Open), Close: tidy(f.Close)})
}

// tidy is rule names as typed, in lower case with the space around each and any empty one taken out.
func tidy(names []string) []string {
	var out []string
	for _, name := range names {
		if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
			out = append(out, name)
		}
	}

	return out
}

// every is each rule the kind has, before any setting leaves one out.
func (f *FlagData) every() []plugins.Rule {
	return plugged[strings.ToLower(f.Kind)](plugins.Options{}).Rules()
}

// named checks the rules --open and --close name. A name the kind does not have is a mistake said now: it would otherwise leave open or closed
// something other than what was meant. So is a name given to both, and a bypass given to --open, which could only be read as opening it to everyone.
func (f *FlagData) named() error {
	every := f.every()

	var has []string
	for _, r := range every {
		if !slices.Contains(has, r.Name) {
			has = append(has, r.Name)
		}
	}

	for _, given := range []struct {
		flag  string
		names []string
	}{{"open", tidy(f.Open)}, {"close", tidy(f.Close)}} {
		for _, name := range given.names {
			if !slices.Contains(has, name) {
				return fmt.Errorf("--%s (%s) takes the name of a rule, and %s has no %q: it has %s", given.flag, envName(given.flag), strings.ToLower(f.Kind), name, strings.Join(has, ", "))
			}
		}
	}

	for _, name := range tidy(f.Open) {
		if slices.Contains(tidy(f.Close), name) {
			return fmt.Errorf("--open (%s) and --close (%s) both name %q: it can be one or the other", envName("open"), envName("close"), name)
		}
		if slices.ContainsFunc(every, func(r plugins.Rule) bool { return r.Name == name && r.Pass == plugins.Bypass }) {
			return fmt.Errorf("--open (%s) cannot name %q: it is passed with no key only from a signed-in address, and that is not widened to everyone", envName("open"), name)
		}
	}

	return nil
}

// closedThoughNeeded is the rules --close names that --strict would have kept, since an app asks for their paths with no key.
func (f *FlagData) closedThoughNeeded() []string {
	var out []string
	for _, r := range f.every() {
		if !r.Optional && slices.Contains(tidy(f.Close), r.Name) && !slices.Contains(out, r.Name) {
			out = append(out, r.Name)
		}
	}

	return out
}

// kind is the kind the settings name, pointed at the server they name. A setting left out or that cannot be right is a mistake said now, naming
// the variable to set, rather than a gate that refuses everyone.
func (f *FlagData) kind() (plugins.Plugin, error) {
	if _, err := f.listing(); err != nil {
		return nil, err
	}

	if f.Server == "" {
		return nil, fmt.Errorf("no server to try keys on: set --server (%s)", envName("server"))
	}

	// the address is never repeated in an error: it may have been given a name and password
	server, err := url.Parse(f.Server)
	if err != nil || (server.Scheme != "http" && server.Scheme != "https") || server.Host == "" {
		return nil, fmt.Errorf("--server (%s) is not an address: it starts http:// or https:// and names a host, as http://emby:8096", envName("server"))
	}
	if server.User != nil || server.RawQuery != "" || server.Fragment != "" {
		return nil, fmt.Errorf("--server (%s) is the server's address and nothing more: no name or password in it, and nothing after a ? or a #", envName("server"))
	}

	if err := f.Plain.Check(settingsFrom); err != nil {
		return nil, err
	}
	if client.OverNetwork(server) && !f.Plain.Allow && !client.PlainHTTPFor(server, f.Plain.For...) {
		return nil, fmt.Errorf("--server (%s): %w; %s", envName("server"), client.ErrPlainHTTP, f.Plain.Hint(settingsFrom, f.Server))
	}

	if f.Timeout <= 0 {
		return nil, fmt.Errorf("--timeout (%s) has to be more than nothing, not %s", envName("timeout"), f.Timeout)
	}

	return f.made(server), nil
}

// trusted is the proxies the settings say to trust, each an address or a range.
func (f *FlagData) trusted() ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, given := range f.TrustedProxies {
		given = strings.TrimSpace(given)
		if given == "" {
			continue
		}

		if prefix, err := netip.ParsePrefix(given); err == nil {
			out = append(out, prefix.Masked())

			continue
		}

		address, err := netip.ParseAddr(given)
		if err != nil {
			return nil, fmt.Errorf("--trusted-proxies (%s) takes addresses and ranges, as 10.0.0.0/8 or 192.0.2.7, and not %q", envName("trusted-proxies"), given)
		}
		out = append(out, netip.PrefixFrom(address, address.BitLen()))
	}

	return out, nil
}

// options is the gate the settings ask for, less where its decisions are written.
func (f *FlagData) options() (gate.Options, error) {
	kind, err := f.kind()
	if err != nil {
		return gate.Options{}, err
	}

	trusted, err := f.trusted()
	if err != nil {
		return gate.Options{}, err
	}

	var short []string
	for _, length := range []struct {
		flag string
		is   time.Duration
	}{{"remember", f.Remember}, {"remember-refused", f.RememberRefused}, {"remember-name", f.RememberName}} {
		if length.is <= 0 {
			short = append(short, fmt.Sprintf("--%s (%s) has to be more than nothing, not %s", length.flag, envName(length.flag), length.is))
		}
	}
	if f.BypassFor < 0 {
		short = append(short, fmt.Sprintf("--bypass-for (%s) is a length of time, or 0 for never, not %s", envName("bypass-for"), f.BypassFor))
	}
	if f.BypassGrace < 0 {
		short = append(short, fmt.Sprintf("--bypass-grace (%s) is a length of time, or 0 for never, not %s", envName("bypass-grace"), f.BypassGrace))
	}
	if f.Tries == 0 {
		short = append(short, fmt.Sprintf("--tries (%s) is how many refused keys an address may send in a minute: 1 or more, or -1 for no limit", envName("tries")))
	}
	if len(short) > 0 {
		return gate.Options{}, errors.New(strings.Join(short, "; "))
	}

	return gate.Options{Kind: kind, Watch: f.Watch, PassUnreachable: f.PassWhenUnreachable, Remember: f.Remember, RememberRefused: f.RememberRefused, RememberName: f.RememberName, Bypass: f.BypassFor, Grace: f.BypassGrace, State: f.State, Tries: f.Tries, Trusted: trusted, Log: clog.Log}, nil
}
