package plugins

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Path is a path of the server the gate treats in a way of its own, and why.
type Path struct {
	// Methods are the methods it is for: every method when empty.
	Methods []string
	// Template is the path as the server's own documentation writes it, /Videos/{Id}/Subtitles/{Index}/Stream.{Format}. Each {Name} stands for part
	// of one segment, and a closing /* for everything below.
	Template string
	// Open is a path that carries no key by its nature, such as the sign-in call, and is passed without one. A path that is not open is one the
	// server answers without checking the key: the reason to put the gate in front of it.
	Open bool
	// Bypass is a path an app asks for with no key while it is in use, such as each piece of a stream it is playing. It is passed without one
	// only from an address a key was accepted from a little while before. From anywhere else it needs a key like any other path.
	Bypass bool
	// Why says so in a sentence.
	Why string
}

// Table finds the listed path a request is for.
type Table struct {
	paths    []Path
	patterns []*regexp.Regexp
}

// placeholder is a {Name} in a template.
var placeholder = regexp.MustCompile(`\{[A-Za-z]+\}`)

// NewTable reads a kind's paths. A template that cannot be read is a mistake in the program, so it panics.
func NewTable(paths ...Path) *Table {
	t := &Table{paths: paths}
	for _, p := range paths {
		template, below := strings.CutSuffix(p.Template, "/*")
		if !strings.HasPrefix(template, "/") && template != "" {
			panic(fmt.Sprintf("plugins: the path %q does not start with a /", p.Template))
		}
		if p.Open && p.Bypass {
			panic(fmt.Sprintf("plugins: the path %q is both open and a bypass", p.Template))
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

		t.patterns = append(t.patterns, regexp.MustCompile(pattern.String()))
	}

	return t
}

// Paths is every path in the table.
func (t *Table) Paths() []Path { return slices.Clone(t.paths) }

// Match finds the listed path for a method and a path. The path must already be plain and in lower case: see Plain.
func (t *Table) Match(method, path string) (Path, bool) {
	for i, pattern := range t.patterns {
		p := t.paths[i]
		if len(p.Methods) > 0 && !slices.Contains(p.Methods, strings.ToUpper(method)) {
			continue
		}
		if pattern.MatchString(path) {
			return p, true
		}
	}

	return Path{}, false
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
