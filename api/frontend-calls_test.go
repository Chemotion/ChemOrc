package api

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The dashboard (frontend/src) names the API in string and template
// literals that start with "/api/" (after an optional ${backendUrl}), or
// through the API client's instancePath, which feExpand writes out. The
// extractor finds those literals in the non-test sources and turns each into
// a request: the path with every ${...} segment as ":p" and the query
// dropped, and the HTTP method read from the call the literal is the first
// argument of (fetch and apiFetch read it from their options, sendJSON
// takes it as its second argument; getJSON, WebSocket and
// window.open are GET; the parcel helpers POST). A literal that is not the
// first argument of such a call, a path built partly at run time, and a
// call whose first argument is not a literal are never skipped: they are
// reported with file and line unless the table of dynamic calls names the
// requests they make.

// feCall is one API request the dashboard makes.
type feCall struct {
	file   string
	line   int
	method string
	path   string // "/api/instances/:p/start"
}

func (c feCall) String() string { return fmt.Sprintf("%s:%d: %s %s", c.file, c.line, c.method, c.path) }

// feDynamic names the requests of a call the extractor cannot read from the
// source: the key is the file and the literal (or first argument) as
// written. An empty list says the requests are read where the value is made.
type feDynamic struct {
	requests []string // "METHOD /api/path/:p"
	why      string
}

type feProblem struct {
	file string
	line int
	what string
}

func (p feProblem) String() string { return fmt.Sprintf("%s:%d: %s", p.file, p.line, p.what) }

// feCallMethods is the method of a call that takes the path as its first
// argument; "" means fetch (read from its options), "-" is not a request.
var feCallMethods = map[string]string{
	"fetch": "", "apiFetch": "", "originalFetch": "", "getJSON": "GET", "sendJSON": "", "open": "GET", "WebSocket": "GET",
	"runParcel": "POST", "use": "POST", "postWithKeyFile": "POST", "includes": "-", "startsWith": "-",
}

var (
	feLiteralRe  = regexp.MustCompile("[\"'`](?:\\$\\{(?:backendUrl|BACKEND_URL)\\})?/api/")
	fePrefixRe   = regexp.MustCompile(`^\$\{(?:backendUrl|BACKEND_URL)\}`)
	feCallRe     = regexp.MustCompile(`(?:\bfetch|\bapiFetch|\boriginalFetch|\bgetJSON|\bsendJSON|\bnew WebSocket|\bwindow\.open)\(`)
	feBeforeRe   = regexp.MustCompile(`([A-Za-z_]+)\(\s*$`)
	feMethodRe   = regexp.MustCompile(`\bmethod\s*:\s*"([A-Z]+)"`)
	feQueryInExp = regexp.MustCompile("[\"'`]\\?")
	// serverUrl(<literal>): the literal is what is requested
	feServerURLRe = regexp.MustCompile("\\bserverUrl\\((\"[^\"\n]*\"|`[^`\n]*`)\\)")
)

type fePart struct {
	text   string
	isExpr bool
}

// feBlankComments empties the lines that are only a comment, keeping the
// line numbers.
func feBlankComments(src string) string {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*") {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// feSkipLiteral reads the literal that starts at src[i] (a quote) into
// parts and returns the index after it.
func feSkipLiteral(src string, i int) (parts []fePart, end int, ok bool) {
	q := src[i]
	var cur strings.Builder
	for j := i + 1; j < len(src); j++ {
		switch c := src[j]; {
		case c == '\\' && j+1 < len(src):
			cur.WriteByte(src[j+1])
			j++
		case c == q:
			return append(parts, fePart{text: cur.String()}), j + 1, true
		case q == '`' && c == '$' && j+1 < len(src) && src[j+1] == '{':
			parts = append(parts, fePart{text: cur.String()})
			cur.Reset()
			k := feSkipBalanced(src, j+1)
			if k < 0 {
				return nil, 0, false
			}
			parts = append(parts, fePart{text: src[j+2 : k-1], isExpr: true})
			j = k - 1
		default:
			cur.WriteByte(c)
		}
	}
	return nil, 0, false
}

// feSkipBalanced returns the index after the bracket that closes the one at
// src[i]; -1 when it does not close.
func feSkipBalanced(src string, i int) int {
	_, end, ok := feScan(src, i, nil)
	if !ok {
		return -1
	}
	return end
}

// feScan walks from the bracket at src[open] to its closing one, calling
// onComma (when set) for each top-level comma, and returns the index after it.
func feScan(src string, open int, onComma func(i int)) (struct{}, int, bool) {
	depth := 0
	for j := open; j < len(src); j++ {
		switch src[j] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth == 0 {
				return struct{}{}, j + 1, true
			}
		case ',':
			if depth == 1 && onComma != nil {
				onComma(j)
			}
		case '"', '\'', '`':
			_, e, ok := feSkipLiteral(src, j)
			if !ok {
				return struct{}{}, 0, false
			}
			j = e - 1
		}
	}
	return struct{}{}, 0, false
}

// feArgs splits the arguments of the call whose "(" is at src[open].
func feArgs(src string, open int) []string {
	var args []string
	start := open + 1
	_, end, ok := feScan(src, open, func(i int) {
		args = append(args, strings.TrimSpace(src[start:i]))
		start = i + 1
	})
	if !ok {
		return nil
	}
	if last := strings.TrimSpace(src[start : end-1]); last != "" {
		args = append(args, last)
	}
	return args
}

// feKey is a literal as written, without its quotes and ${backendUrl}.
func feKey(parts []fePart) string {
	var b strings.Builder
	for _, p := range parts {
		if p.isExpr {
			b.WriteString("${" + p.text + "}")
		} else {
			b.WriteString(p.text)
		}
	}
	return fePrefixRe.ReplaceAllString(b.String(), "")
}

// feShape is the route shape of a literal: a ${...} that is a whole segment
// becomes ":p", the query is dropped; why is set when the path is partly
// built at run time.
func feShape(parts []fePart) (shape, why string) {
	var b strings.Builder
	for i, p := range parts {
		if p.isExpr {
			if i == 1 && fePrefixRe.MatchString("${"+p.text+"}") && parts[0].text == "" {
				continue
			}
			if feQueryInExp.MatchString(p.text) {
				break
			}
			b.WriteString("\x00")
			continue
		}
		if k := strings.Index(p.text, "?"); k >= 0 {
			b.WriteString(p.text[:k])
			break
		}
		b.WriteString(p.text)
	}
	segs := strings.Split(b.String(), "/")
	for i, s := range segs {
		if s == "\x00" {
			segs[i] = ":p"
		} else if strings.Contains(s, "\x00") {
			return "", "a path segment is partly built at run time"
		}
	}
	return strings.Join(segs, "/"), ""
}

func feLine(src string, i int) int { return strings.Count(src[:i], "\n") + 1 }

// feExpand writes the API client's path helpers out as the literals they
// stand for, so the rest of the extractor reads them like any other:
// instancePath(name, "users", email) is `/api/instances/${name}/users/${email}`
// (also inside a template that appends a query), and serverUrl(<literal>) is
// the literal.
func feExpand(src string) string {
	for from := 0; ; {
		i := strings.Index(src[from:], "instancePath(")
		if i < 0 {
			break
		}
		i += from
		open := i + len("instancePath")
		from = open
		end := feSkipBalanced(src, open)
		args := feArgs(src, open)
		if end < 0 || len(args) == 0 || strings.HasSuffix(src[:i], "function ") {
			continue
		}
		path := "/api/instances/${" + args[0] + "}"
		for _, a := range args[1:] {
			if parts, n, ok := feSkipLiteral(a, 0); ok && n == len(a) && len(parts) == 1 {
				path += "/" + parts[0].text
			} else {
				path += "/${" + a + "}"
			}
		}
		if strings.HasSuffix(src[:i], "`${") && strings.HasPrefix(src[end:], "}") {
			src = src[:i-len("${")] + path + src[end+1:]
		} else {
			src = src[:i] + "`" + path + "`" + src[end:]
		}
		from = i
	}
	return feServerURLRe.ReplaceAllString(src, "$1")
}

// feExtract reads one source (name is relative to frontend/src); used counts
// the uses of each dynamic table entry.
func feExtract(name, raw string, dynamic map[string]feDynamic, used map[string]int) (calls []feCall, problems []feProblem) {
	src := feExpand(feBlankComments(raw))
	fail := func(i int, format string, a ...any) {
		problems = append(problems, feProblem{name, feLine(src, i), fmt.Sprintf(format, a...)})
	}
	table := func(key string, i int) bool {
		d, ok := dynamic[name+" "+key]
		if !ok {
			return false
		}
		used[name+" "+key]++
		for _, r := range d.requests {
			m, p, _ := strings.Cut(r, " ")
			calls = append(calls, feCall{name, feLine(src, i), m, p})
		}
		return true
	}

	// every call whose first argument is not an API literal needs a table entry
	for _, loc := range feCallRe.FindAllStringIndex(src, -1) {
		args := feArgs(src, loc[1]-1)
		if len(args) == 0 {
			fail(loc[0], "the arguments of %s cannot be read", src[loc[0]:loc[1]])
			continue
		}
		if feLiteralRe.MatchString(args[0]) && feLiteralRe.FindStringIndex(args[0])[0] == 0 {
			continue
		}
		if !table(strings.Join(strings.Fields(args[0]), " "), loc[0]) {
			fail(loc[0], "%s... takes %s, not an API path; say what it requests in the table of dynamic calls", src[loc[0]:loc[1]], args[0])
		}
	}

	for _, loc := range feLiteralRe.FindAllStringIndex(src, -1) {
		parts, _, ok := feSkipLiteral(src, loc[0])
		if !ok {
			fail(loc[0], "an API literal never ends")
			continue
		}
		key := feKey(parts)
		if key == "/api/" {
			continue
		}
		before := src[:loc[0]]
		callee := ""
		if m := feBeforeRe.FindStringSubmatch(before); m != nil {
			callee = m[1]
		}
		method, isCall := feCallMethods[callee]
		if method == "-" {
			continue // a test of a URL
		}
		if table(key, loc[0]) {
			continue
		}
		if !isCall {
			fail(loc[0], "the API path %q is not the first argument of a request call; say what it requests in the table of dynamic calls", key)
			continue
		}
		shape, why := feShape(parts)
		if why != "" {
			fail(loc[0], "%q: %s", key, why)
			continue
		}
		if callee == "sendJSON" {
			args := feArgs(src, strings.LastIndex(before, "("))
			m := ""
			if len(args) > 1 {
				m = strings.Trim(args[1], `"`)
			}
			if m == "" || m == args[1] {
				fail(loc[0], "%q: the HTTP method is not a literal", key)
				continue
			}
			method = m
		}
		if callee == "fetch" || callee == "apiFetch" || callee == "originalFetch" {
			opts := strings.Join(feArgs(src, strings.LastIndex(before, "("))[1:], ",")
			switch m := feMethodRe.FindStringSubmatch(opts); {
			case m != nil:
				method = m[1]
			case strings.Contains(opts, "method"):
				fail(loc[0], "%q: the HTTP method is not a literal", key)
				continue
			default:
				method = "GET"
			}
		}
		calls = append(calls, feCall{name, feLine(src, loc[0]), method, shape})
	}
	return calls, problems
}

// feMatch is the route a request is for ("METHOD /path" with ":x"
// parameters), or "": a ":p" of the request stands for a parameter of the
// route only.
func feMatch(routes []string, c feCall) string {
	want := strings.Split(c.path, "/")
	for _, r := range routes {
		m, p, _ := strings.Cut(r, " ")
		segs := strings.Split(p, "/")
		if m != c.method || len(segs) != len(want) {
			continue
		}
		ok := true
		for i, s := range segs {
			if s != want[i] && !(want[i] == ":p" && strings.HasPrefix(s, ":")) {
				ok = false
				break
			}
		}
		if ok {
			return r
		}
	}
	return ""
}

// feSources reads the dashboard sources that make requests: everything
// below dir except tests.
func feSources(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n := d.Name()
		if strings.HasSuffix(n, ".test.js") || !(strings.HasSuffix(n, ".js") || strings.HasSuffix(n, ".svelte")) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		out[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	return out, err
}
