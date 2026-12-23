package guards

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// cliPage is what the generated reference says about one command.
type cliPage struct {
	flags map[string]bool
}

var (
	flagInReference = regexp.MustCompile(`(?m)^\s+(?:-(\w), )?--([a-z][a-z0-9-]*)`)
	inlineCode      = regexp.MustCompile("`([^`]+)`")
	programCall     = regexp.MustCompile(`^\s*(?:\./|\.\\)?chemOrc(?:\.exe)?\s+(.*)$`)
	bareCommand     = regexp.MustCompile(`^(?:instance|system|gui) [a-z-]`)
	commandWord     = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	hiddenCommands  = []string{"system telemetry send", "system maintain check-installation"} // run by scheduled jobs; not in the reference
	endOfCommand    = regexp.MustCompile(`\s#|\s\||[;&]|…|\.\.\.|\\$`)
)

// readReference reads docs/cli: one page per command.
func readReference(t *testing.T, root string) map[string]cliPage {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "docs", "cli", "chemOrc*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no command reference in docs/cli (%v)", err)
	}
	pages := map[string]cliPage{}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		path := strings.ReplaceAll(strings.TrimSuffix(filepath.Base(file), ".md"), "_", " ")
		page := cliPage{flags: map[string]bool{"--help": true, "-h": true, "--version": true}}
		for _, m := range flagInReference.FindAllStringSubmatch(string(content), -1) {
			page.flags["--"+m[2]] = true
			if m[1] != "" {
				page.flags["-"+m[1]] = true
			}
		}
		pages[path] = page
	}
	return pages
}

// hasChildren says whether path is a group of commands.
func hasChildren(pages map[string]cliPage, path string) bool {
	for other := range pages {
		if strings.HasPrefix(other, path+" ") {
			return true
		}
	}
	return false
}

// checkCall follows the words of a call through the reference and returns
// what it doesn't know, or "".
func checkCall(pages map[string]cliPage, call string) string {
	if cut := endOfCommand.FindStringIndex(call); cut != nil {
		call = call[:cut[0]]
	}
	for _, hidden := range hiddenCommands {
		if strings.HasPrefix(call, hidden) {
			return ""
		}
	}
	path, words := "chemOrc", strings.Fields(call)
	var flags []string
	descending := true
	for i := 0; i < len(words); i++ {
		word := strings.TrimRight(words[i], ".,:)")
		if strings.HasPrefix(word, "-") {
			name, _, withValue := strings.Cut(word, "=")
			flags = append(flags, strings.Split(name, "/")...)
			if (name == "-i" || name == "--selected-instance") && !withValue {
				i++ // the instance's name
			}
			continue
		}
		if !descending {
			continue
		}
		alternatives := strings.FieldsFunc(word, func(r rune) bool { return r == '|' || r == '/' })
		known := 0
		for _, a := range alternatives {
			if _, ok := pages[path+" "+a]; ok {
				known++
			}
		}
		switch {
		case known > 0 && known == len(alternatives):
			if known == 1 {
				path += " " + alternatives[0]
			} else {
				descending = false
			}
		case commandWord.MatchString(word) && hasChildren(pages, path) && path != "chemOrc gui":
			return "no command `" + path + " " + word + "`"
		default:
			descending = false
		}
	}
	for _, flag := range flags {
		if strings.HasSuffix(flag, "*") || strings.HasSuffix(flag, "-") || flag == "" {
			continue // a family of flags, such as --keep-*
		}
		if strings.HasPrefix(flag, "-") && !pages[path].flags[flag] {
			return "`" + path + "` has no flag " + flag
		}
	}
	return ""
}

// docCall is a call of chemOrc shown in a document.
type docCall struct {
	line int
	text string
}

// callsIn returns the calls of chemOrc in a Markdown text: the lines of its
// code blocks that start with the program, and its inline code (which may
// run over a line break).
func callsIn(text string) []docCall {
	var calls []docCall
	var paragraph []string
	start, fenced := 1, false
	flush := func() {
		for _, code := range inlineCode.FindAllStringSubmatch(strings.Join(paragraph, " "), -1) {
			if m := programCall.FindStringSubmatch(code[1]); m != nil {
				calls = append(calls, docCall{start, m[1]})
			} else if bareCommand.MatchString(code[1]) {
				calls = append(calls, docCall{start, code[1]})
			}
		}
		paragraph = nil
	}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimPrefix(strings.TrimPrefix(line, ">"), " ") // a quoted block is read like the rest
		trimmed := strings.TrimSpace(line)
		fence := strings.HasPrefix(trimmed, "```")
		if fence || trimmed == "" || fenced || strings.HasPrefix(trimmed, "|") || strings.HasPrefix(trimmed, "- ") {
			flush()
		}
		switch {
		case fence:
			fenced = !fenced
		case fenced:
			if m := programCall.FindStringSubmatch(line); m != nil {
				calls = append(calls, docCall{i + 1, m[1]})
			}
		default:
			if len(paragraph) == 0 {
				start = i + 1
			}
			paragraph = append(paragraph, trimmed)
		}
	}
	flush()
	return calls
}

// TestDocsNameOnlyExistingCommands: every command and flag the guides show
// is in the generated reference.
func TestDocsNameOnlyExistingCommands(t *testing.T) {
	root := filepath.Join("..", "..")
	pages := readReference(t, root)
	files := append(docsPages(t, root), filepath.Join(root, "README.md"), filepath.Join(root, "CHANGELOG.md"))
	checked := 0
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(content)
		if filepath.Base(file) == "CHANGELOG.md" {
			// the notes of earlier versions name the commands of their time
			text, _, _ = strings.Cut(text, "\n## Version 0.2")
		}
		for _, call := range callsIn(text) {
			checked++
			if problem := checkCall(pages, call.text); problem != "" {
				t.Errorf("%s, from line %d: %s", filepath.Base(file), call.line, problem)
			}
		}
	}
	if checked < 100 {
		t.Errorf("only %d calls found in the docs: the search is broken", checked)
	}
}

func TestCheckCallKnowsWrongCommandsAndFlags(t *testing.T) {
	pages := readReference(t, filepath.Join("..", ".."))
	for call, wrong := range map[string]bool{
		"instance backup snapshot --db-only":               false,
		"-q instance backup prune --force":                 false,
		"on -i staging":                                    false,
		"instance users list|describe|update":              false,
		"gui connect myserver --ssh-user me":               false,
		"instance maintain files out a.txt b.txt":          false,
		"instance backup schedule --keep-*":                false,
		"instance rollback":                                true,
		"instance backup snapshot --no-such-flag":          true,
		"system new from-backup":                           true,
		"instance users list|frobnicate":                   false, // not a plain word: left alone
		"instance settings services version spectra 1.7.0": false,
	} {
		if got := checkCall(pages, call); (got != "") != wrong {
			t.Errorf("%q: got %q", call, got)
		}
	}
}

// TestCommandTreesAreComplete: the command trees drawn in the guides name
// every command of the reference, and nothing else.
func TestCommandTreesAreComplete(t *testing.T) {
	root := filepath.Join("..", "..")
	want := map[string]bool{}
	for path := range readReference(t, root) {
		want[path[strings.LastIndex(path, " ")+1:]] = true
	}
	for _, guide := range []string{"start/concepts.md", "development/architecture.md"} {
		content, err := os.ReadFile(filepath.Join(root, "docs", guide))
		if err != nil {
			t.Fatal(err)
		}
		_, tree, found := strings.Cut(string(content), "```text\n  chemOrc\n")
		if !found {
			t.Fatalf("%s: no command tree", guide)
		}
		tree, _, _ = strings.Cut(tree, "```")
		named := map[string]bool{"chemOrc": true}
		for line := range strings.SplitSeq(tree, "\n") {
			line, _, _ = strings.Cut(line, "what acts on")
			for _, word := range regexp.MustCompile(`[a-z][a-z0-9-]*`).FindAllString(line, -1) {
				named[word] = true
				if !want[word] {
					t.Errorf("%s: the command tree names %q, which is no command", guide, word)
				}
			}
		}
		for word := range want {
			if !named[word] {
				t.Errorf("%s: the command tree lacks %q", guide, word)
			}
		}
	}
}
