// Design: docs/contributing/navigating-the-code.md -- which searches rebuild a derived index
// Related: bash.go -- materializeNamed, the read half of the derived-artifact loop this answers for
// Related: postbash.go -- wordPath, the one reading of a word as a path of the checkout
package hookruntime

import (
	"path"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/ze-software/ze/internal/le/heavytool"
)

// commandNamesArtifact reports whether a command reaches a derived artifact:
// it spells the artifact's path anywhere in its text, or one of its words
// names the artifact, a path inside it (for a directory artifact), a
// directory that holds it written as a path (with a slash in the word), or a
// glob that bash expands to one of those, or it hands a shell a script whose
// text reaches it (artifactNames.shellScript).
//
// The directory half is what a recursive search needs. `grep -rn X ai/` names
// every artifact under ai/ without spelling one, so matching the full path
// alone let that command walk a directory the artifacts were missing from and
// answer "no match" for a tree the author could not see.
//
// A directory counts only as a whole word of the parsed line, never as text
// inside a longer path: `wc -c plan/templates/TEMPLATE.md` names a file beside
// plan/release/, not a directory that holds the roadmap. Matching `plan/`
// inside the text took every command that named any file under plan/, ai/,
// docs/ or standards/rfc/ for a read of every artifact there, so each one paid, waited
// on, or was refused behind a rebuild it never needed. A here-document body
// and a here-string are data to the command that receives them, so only the
// substitutions they hold are read, unless that command is a shell, which
// runs them: a script handed to a shell (`bash -c`, `env -S`, `flock -c`, or a
// here-document or here-string a shell reads) is a line of its own, read by
// its text. A line the hook cannot read from its tree
// (a control byte, a line that does not parse, a tree that names fewer
// commands than bash runs) is judged by its text, and so is the literal part
// of a word whose value the shell builds at run time: neither can be shown not
// to name the directory, and a read of an absent artifact answers "no match"
// for a tree nobody rendered.
//
// WHAT THIS DOES NOT CATCH, stated because a reader will meet it. A search that
// names neither the path nor a slashed directory holding it is not matched, and
// after an edit removed the artifact such a search reads a tree without it:
//
//	rg ResolveBGPTree                 -- names no path at all
//	grep -rn foo .                    -- names the checkout, not the directory
//	grep -rn X ai                     -- the same files, as a bare segment
//	cd ai && grep -rn X .             -- the directory reached through cd
//	echo 'grep -rn X ai/' | bash      -- a script piped into a shell
//	./le <action>                     -- reads an artifact inside its own process
//
// Widening it to catch them has no bound: every search over the checkout would
// pay a rebuild, and a bare segment such as `ai` is a word a pattern can hold.
// A slash in the word (`ai/`, `plan/release`, `./ai`) is how a directory is
// written when it is MEANT as a path, and that is where the line is drawn. docs/contributing/navigating-the-code.md
// tells the reader to name the path when the answer matters.
func commandNamesArtifact(command string, parse commandParse, root, artifact string) bool {
	if strings.Contains(command, artifact) {
		return true
	}
	if strings.ContainsAny(command, "\r\x00") {
		return textNamesArtifactDirectory(command, artifact)
	}
	if !parse.parsed() {
		return textNamesArtifactDirectory(command, artifact)
	}
	if treeMisreadsLine(command, parse) != "" {
		return textNamesArtifactDirectory(command, artifact)
	}
	names := artifactNames{source: command, root: root, artifact: artifact}
	syntax.Walk(parse.file, names.visit)
	return names.named
}

// textNamesArtifactDirectory is the text reading of a line or a word the hook
// cannot read from its tree: the artifact's path, or a directory holding it
// with its trailing slash, anywhere in the text.
func textNamesArtifactDirectory(text, artifact string) bool {
	if strings.Contains(text, artifact) {
		return true
	}
	for directory := pathDirectory(artifact); directory != ""; directory = pathDirectory(directory) {
		if strings.Contains(text, directory+"/") {
			return true
		}
	}
	return false
}

// artifactNames is one walk of a parsed line for a word that names one
// artifact. It is not safe for concurrent use; each call owns its own.
type artifactNames struct {
	source   string
	root     string
	artifact string
	named    bool
}

// visit is the syntax.Walk visitor. It judges every statement for a script
// it hands a shell, and every word, and passes over the body of a
// here-document and a here-string, judging only the substitutions they hold,
// which run.
func (names *artifactNames) visit(node syntax.Node) bool {
	if names.named {
		return false
	}
	switch node := node.(type) {
	case *syntax.Stmt:
		names.named = names.shellScript(node)
	case *syntax.Redirect:
		return names.hereSubstitutions(node)
	case *syntax.Word:
		names.named = names.pathWord(node)
	}
	return !names.named
}

// shellScript reports whether a statement hands a shell a script whose text
// reaches the artifact: the line of `bash -c`, `env -S` or `flock -c`
// (heavytool.ShellCommand), or the here-document or here-string a shell reads
// its script from (heavytool.StdinShell). The script is read by its text,
// because it is a line of its own and not data. A statement with a word the
// hook cannot read hands no script it can place, and its words are judged one
// by one.
func (names *artifactNames) shellScript(statement *syntax.Stmt) bool {
	call, isCall := statement.Cmd.(*syntax.CallExpr)
	if !isCall {
		return false
	}
	words, read := callValues(call)
	if !read {
		return false
	}
	if script, handed := heavytool.ShellCommand(words); handed {
		if textNamesArtifactDirectory(script, names.artifact) {
			return true
		}
	}
	if !heavytool.StdinShell(words) {
		return false
	}
	reader := readerWalk{source: names.source}
	for _, redirect := range statement.Redirs {
		body := hereBody(redirect)
		if body == nil {
			continue
		}
		if textNamesArtifactDirectory(reader.text(body), names.artifact) {
			return true
		}
	}
	return false
}

// callValues answers the value of each word of a call as bash passes it, and
// false when the call has none or holds one readWord cannot read.
func callValues(call *syntax.CallExpr) ([]string, bool) {
	if len(call.Args) == 0 {
		return nil, false
	}
	values := make([]string, 0, len(call.Args))
	for _, argument := range call.Args {
		value, err := readWord(argument)
		if err != nil {
			return nil, false
		}
		values = append(values, value.text)
	}
	return values, true
}

// hereBody answers the body of a here-document or a here-string, and nil for
// every other redirection.
func hereBody(redirect *syntax.Redirect) *syntax.Word {
	// A projection onto the three operators that carry a body; every other
	// redirection has none.
	//exhaustive:ignore
	switch redirect.Op {
	case syntax.WordHdoc:
		return redirect.Word
	case syntax.Hdoc, syntax.DashHdoc:
		return redirect.Hdoc
	}
	return nil
}

// hereSubstitutions walks the substitutions of a here-document body or a
// here-string and answers false, so the walk does not read the body as words.
// Any other redirection answers true: its target is a word like any other.
func (names *artifactNames) hereSubstitutions(redirect *syntax.Redirect) bool {
	body := hereBody(redirect)
	// refuse-by-default: guards visit -- a redirection with no body is a target, and true sends the walk into its word, which is judged like any other
	if body == nil {
		return true
	}
	for _, part := range body.Parts {
		syntax.Walk(part, names.visit)
	}
	return false
}

// pathWord judges one word: a path of the checkout through wordPath, the
// literal part of a word bash builds at run time by its text, and a word the
// hook cannot read by its source text.
func (names *artifactNames) pathWord(word *syntax.Word) bool {
	value, err := readWord(word)
	if err != nil {
		reader := readerWalk{source: names.source}
		return textNamesArtifactDirectory(reader.text(word), names.artifact)
	}
	named, naming := wordPath(word, names.root)
	switch naming {
	case wordNamesPath:
		return pathNamesArtifact(named, strings.Contains(value.text, "/"), names.artifact)
	case wordNotKnown:
		return textNamesArtifactDirectory(value.text, names.artifact)
	case wordNamesNothing:
		return false
	}
	// wordPath never answers the zero naming. Were it to, the word is read as
	// naming the artifact: a rebuild costs time, a read of an absent artifact
	// answers "no match".
	return true
}

// pathNamesArtifact reports whether one path a word names reaches the
// artifact: the artifact itself, a path inside it, a directory holding it
// written as a path, with a slash in the word (slashed: `plan/`,
// `plan/release`, `./plan`), or a glob that matches one of those. A glob
// shorter than the artifact's path expands to a directory that holds it, so
// it counts only when slashed, as a plain directory does (`plan/rel*` counts,
// `pl*` does not).
func pathNamesArtifact(named namedPath, slashed bool, artifact string) bool {
	if !named.pattern {
		if named.text == artifact {
			return true
		}
		if strings.HasPrefix(named.text, artifact+"/") {
			return true
		}
		if !slashed {
			return false
		}
		return strings.HasPrefix(artifact, named.text+"/")
	}
	patternSegments := strings.Split(named.text, "/")
	artifactSegments := strings.Split(artifact, "/")
	if len(patternSegments) < len(artifactSegments) && !slashed {
		return false
	}
	depth := min(len(patternSegments), len(artifactSegments))
	matched, err := path.Match(strings.Join(patternSegments[:depth], "/"), strings.Join(artifactSegments[:depth], "/"))
	// refuse-by-default: guards materializeNamed -- true is the refusing side here: the artifact is rebuilt rather than read absent
	if err != nil {
		// A pattern path.Match cannot read is read as naming the artifact,
		// for the reason word gives for an answer it cannot place.
		return true
	}
	return matched
}
