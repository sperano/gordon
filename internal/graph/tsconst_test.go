package graph_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// tsResolver evaluates the web app's string constants the way the module
// loader would, for the narrow shapes its GraphQL queries use: a template
// literal whose ${...} name constants, or a + concatenation of
// single-quoted literals, integers and constants. A name it cannot follow
// (an alias, a computed value) is an error, never an empty string.
type tsResolver struct {
	modules map[string]*tsModule
	values  map[string]string
	pending map[string]bool
}

// tsModule is one TypeScript source: its text, where each top-level
// constant's value starts, and the module each imported name comes from.
type tsModule struct {
	src     string
	consts  map[string]int
	imports map[string]string
}

var (
	// tsConst matches a top-level, untyped constant up to its value.
	tsConst = regexp.MustCompile(`(?m)^(?:export\s+)?const\s+([A-Za-z_]\w*)\s*=\s*`)
	// tsImport matches a named import from a relative module.
	tsImport = regexp.MustCompile(`(?s)import\s*\{([^}]*)\}\s*from\s*'(\.[^']+)'`)
)

func newTSResolver() *tsResolver {
	return &tsResolver{modules: map[string]*tsModule{}, values: map[string]string{}, pending: map[string]bool{}}
}

// resolve returns the value of the constant name as module path sees it.
func (r *tsResolver) resolve(path, name string) (string, error) {
	m, err := r.module(path)
	if err != nil {
		return "", err
	}
	if from, ok := m.imports[name]; ok {
		return r.resolve(from, name)
	}
	key := path + "#" + name
	if v, ok := r.values[key]; ok {
		return v, nil
	}
	start, ok := m.consts[name]
	if !ok {
		return "", fmt.Errorf("%s: no constant %s", path, name)
	}
	if r.pending[key] {
		return "", fmt.Errorf("%s: %s refers to itself", path, name)
	}
	r.pending[key] = true
	defer delete(r.pending, key)
	v, err := r.expression(path, m.src[start:])
	if err != nil {
		return "", fmt.Errorf("%s: %s: %w", path, name, err)
	}
	r.values[key] = v
	return v, nil
}

func (r *tsResolver) module(path string) (*tsModule, error) {
	if m, ok := r.modules[path]; ok {
		return m, nil
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := &tsModule{src: string(src), consts: map[string]int{}, imports: map[string]string{}}
	for _, loc := range tsConst.FindAllStringSubmatchIndex(m.src, -1) {
		m.consts[m.src[loc[2]:loc[3]]] = loc[1]
	}
	for _, im := range tsImport.FindAllStringSubmatch(m.src, -1) {
		from := filepath.Join(filepath.Dir(path), im[2]+".ts")
		for _, n := range strings.Split(im[1], ",") {
			n = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(n), "type "))
			if n != "" && !strings.Contains(n, " ") {
				m.imports[n] = from
			}
		}
	}
	r.modules[path] = m
	return m, nil
}

// expression evaluates the + separated terms at the start of src, up to
// the semicolon that ends the statement.
func (r *tsResolver) expression(path, src string) (string, error) {
	var b strings.Builder
	for {
		src = strings.TrimLeftFunc(src, unicode.IsSpace)
		term, rest, err := r.term(path, src)
		if err != nil {
			return "", err
		}
		b.WriteString(term)
		rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
		switch {
		case strings.HasPrefix(rest, "+"):
			src = rest[1:]
		case strings.HasPrefix(rest, ";"):
			return b.String(), nil
		default:
			return "", fmt.Errorf("unsupported expression at %.20q", rest)
		}
	}
}

// term evaluates one literal or constant at the start of src and returns
// what follows it.
func (r *tsResolver) term(path, src string) (string, string, error) {
	if src == "" {
		return "", "", fmt.Errorf("unterminated expression")
	}
	switch c := src[0]; {
	case c == '`':
		return r.template(path, src[1:])
	case c == '\'':
		end := strings.IndexAny(src[1:], `'\`)
		if end < 0 || src[1+end] != '\'' {
			return "", "", fmt.Errorf("unsupported string literal at %.20q", src)
		}
		return src[1 : 1+end], src[2+end:], nil
	default:
		n := identLen(src)
		if n == 0 {
			return "", "", fmt.Errorf("unsupported term at %.20q", src)
		}
		if unicode.IsDigit(rune(c)) {
			return src[:n], src[n:], nil
		}
		v, err := r.resolve(path, src[:n])
		return v, src[n:], err
	}
}

// template evaluates a template literal's body, after its opening
// backtick, and returns what follows its closing one.
func (r *tsResolver) template(path, src string) (string, string, error) {
	var b strings.Builder
	for {
		i := strings.IndexAny(src, "`\\$")
		if i < 0 {
			return "", "", fmt.Errorf("unterminated template literal")
		}
		b.WriteString(src[:i])
		switch {
		case src[i] == '`':
			return b.String(), src[i+1:], nil
		case strings.HasPrefix(src[i:], "${"):
			body := src[i+2:]
			end := strings.IndexByte(body, '}')
			if end < 0 {
				return "", "", fmt.Errorf("unterminated ${ in template literal")
			}
			v, rest, err := r.term(path, strings.TrimSpace(body[:end])+";")
			if err != nil {
				return "", "", err
			}
			if rest != ";" {
				return "", "", fmt.Errorf("unsupported ${%s} in template literal", body[:end])
			}
			b.WriteString(v)
			src = body[end+1:]
		case src[i] == '$':
			b.WriteByte('$')
			src = src[i+1:]
		default:
			return "", "", fmt.Errorf("unsupported escape in template literal")
		}
	}
}

// identLen is the length of the identifier or integer at the start of s.
func identLen(s string) int {
	for i, c := range s {
		if c != '_' && !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			return i
		}
	}
	return len(s)
}

// writeModules writes each named TypeScript source into a new directory
// and returns that directory.
func writeModules(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTSResolverFollowsImportsTemplatesAndConcatenation(t *testing.T) {
	dir := writeModules(t, map[string]string{
		"a.ts": "import { B, type T } from './b';\n" +
			"const LIMIT = 10;\n" +
			"const PARTS =\n\t'x y ' +\n\tB;\n" +
			"export const Q = `q(limit: ${LIMIT}) { ${PARTS} $ }`;\n",
		"b.ts": "export const B = 'z';\n",
	})
	got, err := newTSResolver().resolve(filepath.Join(dir, "a.ts"), "Q")
	if err != nil {
		t.Fatal(err)
	}
	if want := "q(limit: 10) { x y z $ }"; got != want {
		t.Errorf("Q = %q, want %q", got, want)
	}
}

func TestTSResolverRefusesWhatItCannotEvaluate(t *testing.T) {
	dir := writeModules(t, map[string]string{"a.ts": "" +
		"const MISSING = `${NOPE}`;\n" +
		"const SELF = SELF;\n" +
		"const CALL = A();\n" +
		"const ESCAPED = `a\\nb`;\n" +
		"const EXPR = `${A + B}`;\n" +
		"const A = 'a';\nconst B = 'b';\n"})
	path := filepath.Join(dir, "a.ts")
	for name, want := range map[string]string{
		"MISSING": path + ": MISSING: " + path + ": no constant NOPE",
		"SELF":    path + ": SELF: " + path + ": SELF refers to itself",
		"CALL":    path + `: CALL: unsupported expression at "();\nconst ESCAPED = "`,
		"ESCAPED": path + ": ESCAPED: unsupported escape in template literal",
		"EXPR":    path + ": EXPR: unsupported ${A + B} in template literal",
		"ABSENT":  path + ": no constant ABSENT",
	} {
		_, err := newTSResolver().resolve(path, name)
		if err == nil || err.Error() != want {
			t.Errorf("resolve(%s) error = %v, want %q", name, err, want)
		}
	}
}
