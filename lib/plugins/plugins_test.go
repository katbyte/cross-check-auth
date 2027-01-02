package plugins_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/katbyte/cross-check-auth/lib/plugins"
)

// An address's parameters are read decoded and in the order sent, and one that cannot be decoded is left out rather than guessed at.
func TestParamsAreDecodedInOrder(t *testing.T) {
	t.Parallel()

	r := &plugins.Request{Query: "b=2&%61pi_key=k%31&bad=%zz&%zz=1&=nameless&flag&a=x+y&a=second"}
	want := []plugins.Param{{Name: "b", Value: "2"}, {Name: "api_key", Value: "k1"}, {Name: "flag", Value: ""}, {Name: "a", Value: "x y"}, {Name: "a", Value: "second"}}

	if got := r.Params(); !slices.Equal(got, want) {
		t.Errorf("Params() = %v, want %v", got, want)
	}

	if got := (&plugins.Request{}).Params(); len(got) != 0 {
		t.Errorf("an address with no parameters has %v", got)
	}
}

// A key that could not be one a server gave out is told apart without asking the server: empty, too long, or holding a space, a quote, a comma
// or anything unprintable.
func TestWellFormed(t *testing.T) {
	t.Parallel()

	for key, want := range map[string]bool{
		"0123456789abcdef0123456789abcdef":    true,
		"A-key_with.other~marks":              true,
		strings.Repeat("a", plugins.MaxKey):   true,
		"":                                    false,
		strings.Repeat("a", plugins.MaxKey+1): false,
		"two words":                           false,
		`quo"te`:                              false,
		"com,ma":                              false,
		`back\slash`:                          false,
		"new\nline":                           false,
		"tab\t":                               false,
		"cl\u00e9":                            false,
	} {
		if got := plugins.WellFormed(key); got != want {
			t.Errorf("WellFormed(%q) = %v, want %v", key, got, want)
		}
	}
}

// The same keys in the same places hash alike, and anything that could change the server's answer, or the name it gives, hashes apart.
func TestHashTellsKeysApart(t *testing.T) {
	t.Parallel()

	base := plugins.Keys{Header: http.Header{"X-Emby-Token": {"one"}}, Params: []plugins.Param{{Name: "api_key", Value: "two"}}, Device: "phone"}
	same := plugins.Keys{Found: []string{"only for the log"}, Header: http.Header{"X-Emby-Token": {"one"}}, Params: []plugins.Param{{Name: "api_key", Value: "two"}}, Device: "phone"}

	if base.Hash() != same.Hash() {
		t.Error("the same keys in the same places hash apart")
	}

	for name, other := range map[string]plugins.Keys{
		"another key in the header":    {Header: http.Header{"X-Emby-Token": {"other"}}, Params: base.Params, Device: "phone"},
		"the header's key given twice": {Header: http.Header{"X-Emby-Token": {"one", "one"}}, Params: base.Params, Device: "phone"},
		"another header":               {Header: http.Header{"Authorization": {"one"}}, Params: base.Params, Device: "phone"},
		"another key in the address":   {Header: base.Header, Params: []plugins.Param{{Name: "api_key", Value: "other"}}, Device: "phone"},
		"another parameter":            {Header: base.Header, Params: []plugins.Param{{Name: "x-emby-token", Value: "two"}}, Device: "phone"},
		"the keys swapped over":        {Header: http.Header{"X-Emby-Token": {"two"}}, Params: []plugins.Param{{Name: "api_key", Value: "one"}}, Device: "phone"},
		"another device":               {Header: base.Header, Params: base.Params, Device: "tablet"},
		"no keys at all":               {},
	} {
		if other.Hash() == base.Hash() {
			t.Errorf("%s hashes the same", name)
		}
	}
}

// Only a path written the plain way is ever matched against a kind's list, since a server may read any other spelling as somewhere else.
func TestPlain(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]bool{
		"/":                       true,
		"/web/index.html":         true,
		"/Items/6/Images/Primary": true,
		"/a.b/c-d_e~f":            true,
		"":                        false,
		"web/index.html":          false,
		"/web/":                   false,
		"//web/index.html":        false,
		"/web//index.html":        false,
		"/web/./index.html":       false,
		"/web/../Items":           false,
		"/web/..":                 false,
		"/web/%2e%2e/Items":       false,
		"/web/index%2Ehtml":       false,
		`/web\index.html`:         false,
		"/web/index.html;x=1":     false,
		"/web/in dex.html":        false,
		"/web/caf\u00e9":          false,
		"/web/\x00":               false,
	} {
		if got := plugins.Plain(path); got != want {
			t.Errorf("Plain(%q) = %v, want %v", path, got, want)
		}
	}
}

// Strict keeps only the rules no setup can do without, a name given as open keeps an optional one all the same, and a name given as closed
// leaves a rule out whatever it is. The list given is left alone.
func TestKept(t *testing.T) {
	t.Parallel()

	rules := []plugins.Rule{
		{Path: "/sign-in", Pass: plugins.Open, Name: "sign-in"},
		{Path: "/forgot", Pass: plugins.Open, Optional: true, Name: "forgot-password"},
		{Path: "/forgot/pin", Pass: plugins.Open, Optional: true, Name: "forgot-password"},
		{Path: "/ping", Pass: plugins.Open, Optional: true, Name: "ping"},
		{Path: "/piece", Pass: plugins.BypassIP, Name: "player"},
	}

	for name, c := range map[string]struct {
		o    plugins.Options
		want string
	}{
		"nothing set":                    {plugins.Options{}, "/sign-in /forgot /forgot/pin /ping /piece"},
		"strict":                         {plugins.Options{Strict: true}, "/sign-in /piece"},
		"strict, one opened":             {plugins.Options{Strict: true, Open: []string{"ping"}}, "/sign-in /ping /piece"},
		"strict, a name of two paths":    {plugins.Options{Strict: true, Open: []string{"forgot-password"}}, "/sign-in /forgot /forgot/pin /piece"},
		"opened with nothing to open":    {plugins.Options{Open: []string{"ping", "sign-in"}}, "/sign-in /forgot /forgot/pin /ping /piece"},
		"one closed":                     {plugins.Options{Close: []string{"ping"}}, "/sign-in /forgot /forgot/pin /piece"},
		"one no setup can do without":    {plugins.Options{Close: []string{"sign-in"}}, "/forgot /forgot/pin /ping /piece"},
		"a bypass closed":                {plugins.Options{Close: []string{"player"}}, "/sign-in /forgot /forgot/pin /ping"},
		"strict, one opened, one closed": {plugins.Options{Strict: true, Open: []string{"ping"}, Close: []string{"player"}}, "/sign-in /ping"},
		"closed beats opened":            {plugins.Options{Strict: true, Open: []string{"ping"}, Close: []string{"ping"}}, "/sign-in /piece"},
		"a name no rule has":             {plugins.Options{Strict: true, Open: []string{"pign"}, Close: []string{"nothing"}}, "/sign-in /piece"},
		"a name is read as written":      {plugins.Options{Close: []string{"Ping", " ping"}}, "/sign-in /forgot /forgot/pin /ping /piece"},
		"everything closed":              {plugins.Options{Close: []string{"sign-in", "forgot-password", "ping", "player"}}, ""},
	} {
		var got []string
		for _, r := range plugins.Kept(rules, c.o) {
			got = append(got, r.Path)
		}

		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: kept %q, want %q", name, strings.Join(got, " "), c.want)
		}
	}

	if len(rules) != 5 || rules[1].Path != "/forgot" || rules[4].Path != "/piece" {
		t.Errorf("the list given was changed: %+v", rules)
	}
}

// A rule leaves out the paths it names as exceptions. One of them comes under a rule of its own when there is one, and under none otherwise.
func TestARuleLeavesOutItsExceptions(t *testing.T) {
	t.Parallel()

	table := plugins.NewTable(
		plugins.Rule{Methods: []string{"GET"}, Path: "/web/*", Except: []string{"/web/Page", "/web/Pages", "/web/private/*"}, Pass: plugins.Open, Why: "files"},
		plugins.Rule{Methods: []string{"GET"}, Path: "/web/Page", Pass: plugins.BypassIP, Why: "page"},
	)

	for _, c := range []struct{ path, want string }{
		{"/web/index.html", "files"},
		{"/web/pagesmore", "files"},
		{"/web/page/more", "files"},
		{"/web/page", "page"},
		{"/web/pages", ""},
		{"/web/private/notes.txt", ""},
		{"/web/private/a/b", ""},
	} {
		if got, _ := table.Match("GET", c.path); got.Why != c.want {
			t.Errorf("%s comes under %q, want %q", c.path, got.Why, c.want)
		}
	}
}

// An exception is written like any path, so one that does not start with a / is a mistake in the program.
func TestAnExceptionIsWrittenLikeAPath(t *testing.T) {
	t.Parallel()

	defer func() {
		if recover() == nil {
			t.Error("an exception that does not start with a / was taken")
		}
	}()

	plugins.NewTable(plugins.Rule{Path: "/web/*", Except: []string{"web/Page"}, Pass: plugins.Open, Why: "files"})
}

// A path that does not say whether it is open or a bypass would change nothing, so it is a mistake to list one.
func TestAPathSaysWhetherItIsOpenOrABypass(t *testing.T) {
	t.Parallel()

	defer func() {
		if recover() == nil {
			t.Error("a path that is neither open nor a bypass was taken")
		}
	}()

	plugins.NewTable(plugins.Rule{Path: "/x", Why: "neither"})
}

// A template matches the paths it stands for and no others: each {Name} is part of one segment, a closing /* is everything below, the case of
// the template does not matter, and a path listed for some methods is unlisted for the rest.
func TestTableMatch(t *testing.T) {
	t.Parallel()

	table := plugins.NewTable(
		plugins.Rule{Methods: []string{"GET", "HEAD"}, Path: "/Videos/{Id}/Subtitles/{Index}/Stream.{Format}", Pass: plugins.BypassPlaying, Item: "Id", Why: "subtitles"},
		plugins.Rule{Methods: []string{"GET"}, Path: "/", Pass: plugins.Open, Why: "front"},
		plugins.Rule{Methods: []string{"GET"}, Path: "/web/*", Pass: plugins.Open, Why: "files"},
		plugins.Rule{Methods: []string{"POST"}, Path: "/Users/AuthenticateByName", Pass: plugins.Open, Why: "sign-in"},
		plugins.Rule{Methods: []string{"OPTIONS"}, Path: "/*", Pass: plugins.Open, Why: "preflight"},
	)

	for _, c := range []struct {
		method, path, want string
	}{
		{"GET", "/videos/6/subtitles/2/stream.srt", "subtitles"},
		{"HEAD", "/videos/6/subtitles/2/stream.srt", "subtitles"},
		{"get", "/videos/6/subtitles/2/stream.srt", "subtitles"},
		{"POST", "/videos/6/subtitles/2/stream.srt", ""},
		{"GET", "/videos/6/subtitles/2/stream.", ""},
		{"GET", "/videos/6/subtitles/2/streamxsrt", ""},
		{"GET", "/videos/6/7/subtitles/2/stream.srt", ""},
		{"GET", "/videos/6/subtitles/2/stream.srt/more", ""},
		{"GET", "/x/videos/6/subtitles/2/stream.srt", ""},
		{"GET", "/", "front"},
		{"GET", "/web/index.html", "files"},
		{"GET", "/web/modules/a/b.js", "files"},
		{"GET", "/web", ""},
		{"GET", "/webby/index.html", ""},
		{"POST", "/users/authenticatebyname", "sign-in"},
		{"GET", "/users/authenticatebyname", ""},
		{"POST", "/users/authenticatebyname/more", ""},
		{"OPTIONS", "/anything/at/all", "preflight"},
		{"OPTIONS", "/", "preflight"},
		{"", "/web/index.html", ""},
		{"GET", "/items", ""},
	} {
		got, found := table.Match(c.method, c.path)
		if found != (c.want != "") || got.Why != c.want {
			t.Errorf("Match(%q, %q) = %q (%v), want %q", c.method, c.path, got.Why, found, c.want)
		}
	}

	if got := table.Rules(); len(got) != 5 {
		t.Errorf("Paths() has %d paths, want the 5 it was made with", len(got))
	}
}

// A rule for what is playing says which part of its path is the item, and the table gives that part of a path back. No other rule has an item,
// and a rule that gets this wrong is a mistake in the program.
func TestTableItem(t *testing.T) {
	t.Parallel()

	table := plugins.NewTable(
		plugins.Rule{Methods: []string{"GET"}, Path: "/Videos/{Id}/hls1/{PlaylistId}/{SegmentId}.{SegmentContainer}", Pass: plugins.BypassPlaying, Item: "Id", Why: "player"},
		plugins.Rule{Methods: []string{"GET"}, Path: "/Items/{Id}/Images/{Type}", Pass: plugins.BypassIP, Why: "pictures"},
		plugins.Rule{Methods: []string{"GET"}, Path: "/web/*", Pass: plugins.Open, Why: "files"},
	)

	for _, c := range []struct{ method, path, want string }{
		{"GET", "/videos/42/hls1/main/900.ts", "42"},
		{"GET", "/videos/abc-1/hls1/subs/0.vtt", "abc-1"},
		{"POST", "/videos/42/hls1/main/900.ts", ""},
		{"GET", "/videos/42/hls1/main", ""},
		{"GET", "/items/42/images/primary", ""},
		{"GET", "/web/index.html", ""},
		{"GET", "/items", ""},
	} {
		if got := table.Item(c.method, c.path); got != c.want {
			t.Errorf("Item(%q, %q) = %q, want %q", c.method, c.path, got, c.want)
		}
	}

	for what, wrong := range map[string]plugins.Rule{
		"for what is playing, with no item":      {Path: "/Videos/{Id}/x", Pass: plugins.BypassPlaying},
		"for what is playing, an item not in it": {Path: "/Videos/{Id}/x", Pass: plugins.BypassPlaying, Item: "Other"},
		"for the address, with an item":          {Path: "/Videos/{Id}/x", Pass: plugins.BypassIP, Item: "Id"},
		"open, with an item":                     {Path: "/Videos/{Id}/x", Pass: plugins.Open, Item: "Id"},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("a rule %s was taken", what)
				}
			}()

			plugins.NewTable(wrong)
		}()
	}
}

// A template gives back what a path has in place of one of its names, and nothing for a path that is not its own or a name it does not have.
func TestTemplateValue(t *testing.T) {
	t.Parallel()

	template := plugins.NewTemplate("/Items/{Id}/PlaybackInfo")

	for _, c := range []struct{ path, name, want string }{
		{"/items/42/playbackinfo", "Id", "42"},
		{"/items/42/playbackinfo", "id", "42"},
		{"/items/42/playbackinfo", "Other", ""},
		{"/items/42/playbackinfo/more", "Id", ""},
		{"/items/42", "Id", ""},
		{"/items//playbackinfo", "Id", ""},
	} {
		if got := template.Value(c.path, c.name); got != c.want {
			t.Errorf("Value(%q, %q) = %q, want %q", c.path, c.name, got, c.want)
		}
	}

	if !template.Matches("/items/42/playbackinfo") || template.Matches("/items/42/images/primary") {
		t.Error("the template matches a path that is not its own, or not one that is")
	}
}
