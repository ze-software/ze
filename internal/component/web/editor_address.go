// Design: docs/architecture/web-interface.md -- the addresses a mounted editor answers with
// Overview: editor_mount.go -- the mount, which holds the prefix
// Related: editor_mount_file.go -- belowPrefix, which removes the prefix from a request
// Related: editor.go -- the manager, whose refusals name addresses too

package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

// address answers the address of path on this mount. path is an address of the
// editor as its handlers write it: percent-encoded, starting with "/", and
// without the prefix.
func (m *EditorMount) address(path string) string { return m.prefix + path }

// mountedAddress answers the address of path on the mount r reached. A request
// that reached no mount is about the hub's own configuration, whose addresses
// have no prefix.
//
// Every address of the editor that a handler writes into a header or a refusal
// MUST come from here or from htmxRedirect. The login page and "/assets/" are
// not addresses of an editor.
func mountedAddress(r *http.Request, path string) string {
	mount, mounted := editorMountFrom(r.Context())
	if !mounted {
		return path
	}
	return mount.address(path)
}

// pageAddress answers the address of path on the mount that draws the page, for
// an attribute of a template. path is an address as the handlers write it,
// without the prefix. It fails when no mount draws the page, because the hub's
// address there would send the reader of another file to the hub's own editor.
//
// Every attribute of a template that holds an address of the editor MUST take
// it from here, a "data-" attribute that a script reads included. The action of
// a plain form that posts takes it from formAddress, which adds the name of the
// editor.
func pageAddress(ctx context.Context, path string) (string, error) {
	mount, mounted := editorMountFrom(ctx)
	if !mounted {
		return "", errNoEditorMount
	}
	return mount.address(path), nil
}

// drawsHubPage reports whether a page may hold what belongs to the hub: its
// menus and its event stream. A page of another configuration file holds
// neither. It answers true when no mount draws the page: the links it admits
// then fail in pageAddress, so such a page is not drawn.
func drawsHubPage(ctx context.Context) bool {
	mount, mounted := editorMountFrom(ctx)
	return !mounted || mount.file == ""
}

// noRollbackAdvice says how to go back after a commit on the mount of another
// configuration file. A commit on the hub's own editor can revert by itself, in
// the confirmed-commit window. That mount has no such window.
const noRollbackAdvice = "This configuration file puts nothing back by itself. To go back, restore a saved revision and apply it."

// prefixedMountFrom answers the mount r reached when it has a prefix, which is
// every mount but the hub's own.
func prefixedMountFrom(r *http.Request) (*EditorMount, bool) {
	mount, mounted := editorMountFrom(r.Context())
	if !mounted {
		return nil, false
	}
	return mount, mount.prefix != ""
}

// pagePath answers the address of page without the prefix, and false when page
// is not an address that this mount serves. page is the percent-encoded path of a page as a
// request header names it, with or without a query, so it can hold anything. It
// is compared with the prefix as the address of a request is. An address with
// a dot segment is refused, because a browser would leave the mount by it.
func (m *EditorMount) pagePath(page string) (string, bool) {
	path, _, _ := strings.Cut(page, "?")
	if !isSameOriginPath(path) {
		return "", false
	}
	rest, below := m.cutPrefix(path)
	if !below {
		return "", false
	}
	return rest, everyMountServes(rest)
}

// parentPage answers the page one level above page, without the prefix. It is
// the first page when this mount does not serve page, or the level above it.
func (m *EditorMount) parentPage(page string) string {
	path, below := m.pagePath(page)
	if !below {
		return showPathPrefix
	}
	path = strings.TrimSuffix(path, "/")
	parent := path[:strings.LastIndexByte(path, '/')+1]
	if !everyMountServes(parent) {
		return showPathPrefix
	}
	return parent
}

// everyMountServes reports whether path, without a prefix, is an address that
// every mount answers.
func everyMountServes(path string) bool {
	for _, row := range editorRoutes() {
		if !everyMountRow(row) {
			continue
		}
		if catchAllTakes(patternPath(row.pattern), path) {
			return true
		}
	}
	return false
}

// patternPath answers the path of an http.ServeMux pattern, without its method.
func patternPath(pattern string) string {
	if _, path, found := strings.Cut(pattern, " "); found {
		return path
	}
	return pattern
}

// address answers the address of path on the mount that serves this manager.
func (m *EditorManager) address(path string) string { return m.prefix + path }

// claim states the prefix of the mount that serves this manager, and MUST be
// called before that mount serves a request, because the prefix is read without
// a lock. One manager edits one file at one address, so a claim for another
// prefix is a defect of Ze. A mount built again at the same prefix writes
// nothing, because requests of the first one can be reading.
func (m *EditorManager) claim(prefix string) {
	if m.claimed {
		if m.prefix != prefix {
			panic("BUG: web: one editor manager serves two mounts, at " + m.prefix + "/ and at " + prefix + "/")
		}
		return
	}
	m.claimed = true
	m.prefix = prefix
}

// mountedRefusal answers err with the editor addresses of its fix on the mount
// that serves this manager. The cli package writes "Reload /show/" and "Open
// /config/recover", and knows no mount. Its ResumeSession,
// PendingDiscardChanges, InspectCorruptChangeFile and Discard return such a
// refusal with nothing around it. The error of each MUST pass here once, where
// it enters this package.
//
// A word of the fix is an address when the table of the editor's routes says
// that every mount serves it. That leaves "/login" as it is.
func (m *EditorManager) mountedRefusal(err error) error {
	if m.prefix == "" {
		return err
	}
	refusal, ok := err.(*opererr.Error) //nolint:errorlint // The cli package returns the refusal itself. Rewriting one below other errors would drop them.
	if !ok {
		return err
	}
	words := strings.Split(refusal.Fix(), " ")
	for i, word := range words {
		if everyMountServes(word) {
			words[i] = m.address(word)
		}
	}
	fix := strings.Join(words, " ")
	if fix == refusal.Fix() {
		return err
	}
	return opererr.Wrap(refusal.Unwrap(), refusal.Problem(), refusal.Why(), fix)
}
