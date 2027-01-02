package plugins

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Pass is who a listed path is passed for with no key.
type Pass int

const (
	// Open is a path that carries no key by its nature, such as the sign-in call. It is passed without one from anywhere.
	Open Pass = iota + 1
	// BypassIP is a path an app asks for with no key while it is in use, such as a picture. It is passed without one only from an address a key
	// was accepted from a little while before. From anywhere else it needs a key like any other path.
	BypassIP
	// BypassPlaying is a path a player asks for with no key, such as each piece of a stream. It is passed as BypassIP is, and only for an item
	// that address asked to play with a key: see Plugin.Playing.
	BypassPlaying
)

// Bypass reports whether a path is passed with no key only from a signed-in address, whichever kind of bypass it is.
func (p Pass) Bypass() bool { return p == BypassIP || p == BypassPlaying }

// String is the word the log and the paths command use for it.
func (p Pass) String() string {
	switch p {
	case Open:
		return "open"
	case BypassIP:
		return "bypass-ip"
	case BypassPlaying:
		return "bypass-playing"
	default:
		return ""
	}
}

// Reason is why a path is listed, and the name every path listed for it goes by.
type Reason struct {
	// Name is what --open and --close call it, and the log: lower case, its words joined by dashes.
	Name string
	// Why says so in a sentence.
	Why string
}

// Rule is a path of the server the gate passes with no key, and why. Every other path needs a key the server accepts, so nothing else is listed.
type Rule struct {
	// Methods are the methods it is for: every method when empty.
	Methods []string
	// Path is the path as the server's own documentation writes it, /Videos/{Id}/hls1/{PlaylistId}/{SegmentId}.{SegmentContainer}. Each {Name}
	// stands for part of one segment, and a closing /* for everything below.
	Path string
	// Except is paths under Path the rule does not cover, written the same way. Each needs a key like any path not listed, unless a rule of its own
	// lists it.
	Except []string
	// Pass is who it is passed for: Open, BypassIP or BypassPlaying.
	Pass Pass
	// Item is the {Name} in Path that says which item is being played, without its braces. A BypassPlaying rule names one and no other rule does.
	Item string
	// Optional is a rule a setup can do without: another way to sign in, a forgotten password, a monitor's question. A strict plug-in leaves it
	// out, so its path needs a key.
	Optional bool
	// Reason is its name and why it is listed.
	Reason
}

// Kept is the rules a plug-in goes by: all of them, less any closed by name and, when strict, the optional ones not opened by name. The list it
// was given is left alone.
func Kept(rules []Rule, o Options) []Rule {
	return slices.DeleteFunc(slices.Clone(rules), func(r Rule) bool {
		return slices.Contains(o.Close, r.Name) || (o.Strict && r.Optional && !slices.Contains(o.Open, r.Name))
	})
}

// Table finds the rule a request comes under.
type Table struct {
	rules    []Rule
	patterns []*Template
	// except is, for each rule, the paths under it that it does not cover
	except [][]*Template
}

// placeholder is a {Name} in a template.
var placeholder = regexp.MustCompile(`\{[A-Za-z]+\}`)

// NewTable reads a kind's rules. A path that cannot be read, a rule that is neither open nor a bypass, or one that is for what is playing and
// does not say which part of its path is the item, is a mistake in the program, so it panics.
func NewTable(rules ...Rule) *Table {
	t := &Table{rules: rules}
	for _, p := range rules {
		if p.Pass != Open && !p.Pass.Bypass() {
			panic(fmt.Sprintf("plugins: the path %q does not say whether it is open or a bypass", p.Path))
		}

		pattern := NewTemplate(p.Path)
		if playing := p.Pass == BypassPlaying; playing != slices.Contains(pattern.names, strings.ToLower(p.Item)) || playing == (p.Item == "") {
			panic(fmt.Sprintf("plugins: the path %q has to name its item if it is passed for what is playing, and only then", p.Path))
		}

		except := make([]*Template, 0, len(p.Except))
		for _, e := range p.Except {
			except = append(except, NewTemplate(e))
		}

		t.patterns = append(t.patterns, pattern)
		t.except = append(t.except, except)
	}

	return t
}

// Template is a path as a rule writes it, ready to be matched: each {Name} is part of one segment, and a closing /* is everything below.
type Template struct {
	pattern *regexp.Regexp
	// names are its {Name}s in order, in lower case and without their braces
	names []string
}

// NewTemplate reads a path as a rule writes it. One that does not start with a / is a mistake in the program, so it panics.
func NewTemplate(path string) *Template {
	template, below := strings.CutSuffix(path, "/*")
	if !strings.HasPrefix(template, "/") && template != "" {
		panic(fmt.Sprintf("plugins: the path %q does not start with a /", path))
	}

	t := &Template{}

	var pattern strings.Builder
	pattern.WriteString("^")

	rest := strings.ToLower(template)
	for {
		at := placeholder.FindStringIndex(rest)
		if at == nil {
			break
		}
		pattern.WriteString(regexp.QuoteMeta(rest[:at[0]]) + "([^/]+)")
		t.names = append(t.names, rest[at[0]+1:at[1]-1])
		rest = rest[at[1]:]
	}
	pattern.WriteString(regexp.QuoteMeta(rest))

	if below {
		pattern.WriteString("/.*")
	}
	pattern.WriteString("$")

	t.pattern = regexp.MustCompile(pattern.String())

	return t
}

// Matches reports whether a path is one the template stands for. The path must already be plain and in lower case: see Plain.
func (t *Template) Matches(path string) bool { return t.pattern.MatchString(path) }

// Value is what a path has where the template has {name}, and "" when the path is not one of the template's or the template has no such name.
// The path must already be plain and in lower case: see Plain.
func (t *Template) Value(path, name string) string {
	at := slices.Index(t.names, strings.ToLower(name))
	if at < 0 {
		return ""
	}

	found := t.pattern.FindStringSubmatch(path)
	if found == nil {
		return ""
	}

	return found[at+1]
}

// Rules is every rule in the table.
func (t *Table) Rules() []Rule { return slices.Clone(t.rules) }

// Match finds the rule for a method and a path. The path must already be plain and in lower case: see Plain.
func (t *Table) Match(method, path string) (Rule, bool) {
	at := t.find(method, path)
	if at < 0 {
		return Rule{}, false
	}

	return t.rules[at], true
}

// Item is the item a path belongs to, when its rule is for what is playing: see BypassPlaying. "" is any other path. The path must already be
// plain and in lower case: see Plain.
func (t *Table) Item(method, path string) string {
	at := t.find(method, path)
	if at < 0 || t.rules[at].Pass != BypassPlaying {
		return ""
	}

	return t.patterns[at].Value(path, t.rules[at].Item)
}

// find is which rule a method and a path come under, or -1.
func (t *Table) find(method, path string) int {
	for i, pattern := range t.patterns {
		p := t.rules[i]
		if len(p.Methods) > 0 && !slices.Contains(p.Methods, strings.ToUpper(method)) {
			continue
		}
		if !pattern.Matches(path) {
			continue
		}

		// a path the rule leaves out comes under another rule, or under none and needs a key
		if slices.ContainsFunc(t.except[i], func(e *Template) bool { return e.Matches(path) }) {
			continue
		}

		return i
	}

	return -1
}

// Plain reports whether a path is written the plain way: nothing encoded, no empty or dot segments, no odd characters. A server may read a path
// written another way as the same place or as a different one, and a proxy may read it differently again. So only a plain path is ever matched
// against the list, and one that is not plain is treated as unlisted: it needs a key like any other.
func Plain(path string) bool {
	if !strings.HasPrefix(path, "/") {
		return false
	}

	for i := range len(path) {
		if c := path[i]; c <= ' ' || c > '~' || c == '%' || c == '\\' || c == ';' {
			return false
		}
	}

	if path == "/" {
		return true
	}

	for segment := range strings.SplitSeq(path[1:], "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}

	return true
}
