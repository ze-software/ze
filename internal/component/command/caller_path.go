// Design: docs/architecture/api/commands.md — path arguments and stdin on the daemon route
// Related: route.go — the route a handler answers on, which decides the rule
// Related: local_data.go — the handlers that read a path the caller names
//
// caller_path.go decides which file a local-data handler may read for the
// caller it answers. On the operator's own `ze` process the path is the
// operator's to name, whatever it is, and `-` is the operator's standard
// input. On the daemon route the path names a file on the daemon's host, read
// with the daemon's identity, for a caller whose authorization (a word match
// over the command text) says nothing about filesystem locations. So the
// daemon reads only inside the directories it already reads configuration
// from, and never a standard input it does not share with the caller.

package command

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// callerPathDirs holds the function that answers the directories the daemon
// route may read a named file from. The config owner registers it, because the
// command layer knows no configuration location of its own.
var callerPathDirs struct {
	mu       sync.RWMutex
	source   func() []string
	withheld func(resolved string) string
}

// RegisterCallerPathDirs names the function that answers the directories a
// daemon-route handler may read a caller-named file from, and the function
// that answers why a file inside them is withheld all the same ("" when it is
// not). The second exists because the configuration store lives in one of
// those directories and its own files hold every stored value: they are read
// through the store's commands, never as a file. It is called once, from the
// init of the package that owns the configuration locations; a nil function
// or a second registration is a Ze defect and panics.
func RegisterCallerPathDirs(source func() []string, withheld func(resolved string) string) {
	callerPathDirs.mu.Lock()
	defer callerPathDirs.mu.Unlock()
	if source == nil {
		panic("BUG: command.RegisterCallerPathDirs: nil source")
	}
	if withheld == nil {
		panic("BUG: command.RegisterCallerPathDirs: nil withheld")
	}
	if callerPathDirs.source != nil {
		panic("BUG: command.RegisterCallerPathDirs: registered twice")
	}
	callerPathDirs.source = source
	callerPathDirs.withheld = withheld
}

// confinedDirs answers the registered directories, each made absolute and
// with its symbolic links resolved, so a resolved file path can be compared
// with them. A directory that is the filesystem root is left out: confining a
// read to `/` confines nothing. A directory that does not exist is left out too, since no
// file is inside it. No registration answers no directory, so every path is
// refused rather than every path allowed.
func confinedDirs() []string {
	callerPathDirs.mu.RLock()
	source := callerPathDirs.source
	callerPathDirs.mu.RUnlock()
	if source == nil {
		return nil
	}
	var dirs []string
	for _, dir := range source() {
		if dir == "" {
			continue
		}
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue // a directory that does not exist holds no file
		}
		resolved, err = filepath.Abs(resolved)
		if err != nil {
			continue
		}
		if filepath.Dir(resolved) == resolved {
			continue // the filesystem root confines nothing
		}
		if slices.Contains(dirs, resolved) {
			continue
		}
		dirs = append(dirs, resolved)
	}
	return dirs
}

// CallerPath answers the path a local-data handler reads for the file its
// caller named, or the refusal the handler answers instead.
//
// On RouteLocal the path is answered unchanged, `-` included: the operator's
// own process reads the operator's files and standard input. On every other
// route `-` is refused, and a named path is answered only when, made absolute
// and with every symbolic link resolved, it lies inside one of the registered
// directories; the resolved path is answered, so the read cannot follow a link
// out again. A path outside them, a `..` that climbs out, a link that points
// out and a file that does not exist are refused alike, so the refusal tells a
// caller nothing about files outside the directories. A file inside them that
// the registered withheld function names (one of the configuration store's
// own files) is refused too, with the reason it gave.
//
// commandPath and tokens are the command and the words the caller typed after
// it: the refusal names the local `ze` command that reads any file.
func CallerPath(route Route, commandPath string, tokens []string, path string) (string, *opererr.Error) {
	if route.CallerLocal() {
		return path, nil
	}
	if cliio.IsStdin(path) {
		return "", callerPathRefusal(commandPath, tokens,
			"reads standard input, which reaches only the ze process the operator runs")
	}
	dirs := confinedDirs()
	resolved, err := resolveCallerPath(path)
	if err != nil {
		return "", callerPathOutside(commandPath, tokens, path, dirs)
	}
	for _, dir := range dirs {
		if !inside(dir, resolved) {
			continue
		}
		if reason := callerPathWithheld(resolved); reason != "" {
			return "", callerPathRefusal(commandPath, tokens, callerPathWithheldReason(path, reason))
		}
		return resolved, nil
	}
	return "", callerPathOutside(commandPath, tokens, path, dirs)
}

// callerPathWithheld answers why the registered withheld function keeps
// resolved from a daemon-route read, or "" when it does not. With no
// registration nothing is withheld, and nothing is admitted either:
// confinedDirs then answers no directory, so no path reaches this call.
func callerPathWithheld(resolved string) string {
	callerPathDirs.mu.RLock()
	withheld := callerPathDirs.withheld
	callerPathDirs.mu.RUnlock()
	// refuse-by-default: guards confinedDirs -- with no registration it admits no directory, so no path reaches here
	if withheld == nil {
		return ""
	}
	return withheld(resolved)
}

// callerPathWithheldReason is the reason a withheld file is refused: what it
// is, and the command a caller reads a stored value with instead.
func callerPathWithheldReason(path, what string) string {
	var reason textbuf.Buffer
	reason.Str("reads ").Quoted(path).Str(", which is the configuration store's own data (").Str(what).
		Str("), not a configuration file: the daemon route reads a stored value only with 'show data cat | limit key <key>'")
	return reason.String()
}

// resolveCallerPath makes path absolute, against the daemon's working
// directory, and resolves every symbolic link in it.
func resolveCallerPath(path string) (string, error) {
	if path == "" {
		return "", errors.New("empty path")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	return resolved, nil
}

// inside reports whether path lies under dir. Both are absolute and clean.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	if rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// callerPathOutside is the refusal of a named path the daemon route will not
// read. It names the directories the daemon does read from, so the operator
// can move the file there, and the local command that reads any file.
func callerPathOutside(commandPath string, tokens []string, path string, dirs []string) *opererr.Error {
	var reason textbuf.Buffer
	reason.Str("reads ").Quoted(path).Str(" on the daemon's host, and the daemon reads only a file inside ")
	if len(dirs) == 0 {
		reason.Str("the configuration directories, none of which exists on this host")
	} else {
		reason.Str("the configuration directories (").Str(strings.Join(dirs, ", ")).Byte(')')
	}
	return callerPathRefusal(commandPath, tokens, reason.String())
}

// callerPathRefusal owns the refusal both cases share and its local recovery
// invocation. Private command content is masked before its words are quoted.
func callerPathRefusal(commandPath string, tokens []string, reason string) *opererr.Error {
	var local textbuf.Buffer
	local.Str("ze ").Str(commandPath)
	private := false
	for _, token := range tokens {
		display := token
		if private || redact.IsPasswordHash(token) {
			display = redact.Placeholder
		}
		local.Byte(' ')
		WriteInvocationValue(&local, display)
		private = redact.IsCredentialKeyword(token)
	}
	invocation := local.String()
	return opererr.New(commandPath+" "+reason,
		"This input must be read where it is available; run '"+invocation+"' on the host that holds the file",
		invocation)
}
