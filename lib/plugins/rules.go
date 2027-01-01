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
	// Bypass is a path an app asks for with no key while it is in use, such as each piece of a stream it is playing. It is passed without one
	// only from an address a key was accepted from a little while before. From anywhere else it needs a key like any other path.
	Bypass
)

// String is the word the log and the paths command use for it.
func (p Pass) String() string {
	switch p {
	case Open:
		return "open"
	case Bypass:
		return "bypass"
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
	// Pass is who it is passed for: Open or Bypass.
	Pass Pass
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
	patterns []*regexp.Regexp
	// except is, for each rule, the paths under it that it does not cover
	except [][]*regexp.Regexp
}

// placeholder is a {Name} in a template.
var placeholder = regexp.MustCompile(`\{[A-Za-z]+\}`)

// NewTable reads a kind's rules. A path that cannot be read, or a rule that is neither open nor a bypass, is a mistake in the program, so it panics.
func NewTable(rules ...Rule) *Table {
	t := &Table{rules: rules}
	for _, p := range rules {
		if p.Pass != Open && p.Pass != Bypass {
			panic(fmt.Sprintf("plugins: the path %q does not say whether it is open or a bypass", p.Path))
		}

		except := make([]*regexp.Regexp, 0, len(p.Except))
		for _, e := range p.Except {
			except = append(except, compile(e))
		}

		t.patterns = append(t.patterns, compile(p.Path))
		t.except = append(t.except, except)
	}

	return t
}

// compile turns a path as a rule writes it into what matches it: each {Name} is part of one segment, and a closing /* is everything below.
func compile(path string) *regexp.Regexp {
	template, below := strings.CutSuffix(path, "/*")
	if !strings.HasPrefix(template, "/") && template != "" {
		panic(fmt.Sprintf("plugins: the path %q does not start with a /", path))
	}

	var pattern strings.Builder
	pattern.WriteString("^")

	rest := strings.ToLower(template)
	for {
		at := placeholder.FindStringIndex(rest)
		if at == nil {
			break
		}
		pattern.WriteString(regexp.QuoteMeta(rest[:at[0]]) + "[^/]+")
		rest = rest[at[1]:]
	}
	pattern.WriteString(regexp.QuoteMeta(rest))

	if below {
		pattern.WriteString("/.*")
	}
	pattern.WriteString("$")

	return regexp.MustCompile(pattern.String())
}

// Rules is every rule in the table.
func (t *Table) Rules() []Rule { return slices.Clone(t.rules) }

// Match finds the rule for a method and a path. The path must already be plain and in lower case: see Plain.
func (t *Table) Match(method, path string) (Rule, bool) {
	for i, pattern := range t.patterns {
		p := t.rules[i]
		if len(p.Methods) > 0 && !slices.Contains(p.Methods, strings.ToUpper(method)) {
			continue
		}
		if !pattern.MatchString(path) {
			continue
		}

		// a path the rule leaves out comes under another rule, or under none and needs a key
		if slices.ContainsFunc(t.except[i], func(e *regexp.Regexp) bool { return e.MatchString(path) }) {
			continue
		}

		return p, true
	}

	return Rule{}, false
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
