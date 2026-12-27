// Design: docs/architecture/web-interface.md -- the editor mount and its table of routes
// Overview: editor_mount.go -- the mount, and the checks of a row
// Related: editor_routes.go -- the rows such a mount serves
// Related: rbac.go -- mountPermission, which asks for the permission of the file

package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

// NewFileEditorMount builds the editor of one stored configuration file other
// than the hub's own: the one parts.Manager edits. Every permission asked for
// on the mount carries the name of that file, which comes from the manager, so
// the name asked about is always the file that changes. The handler answers
// every address below the prefix that address makes. address holds the segments
// of that prefix as plain text.
//
// The caller MUST register the handler for the prefix and for everything below
// it, and MUST set Manager, Renderer, Schema and Authenticate. It MUST set the
// OtherEditors that the hub's own editor holds, and register in it first, so
// that the hub's editor refuses what a page of this mount posts to it.
//
// The mount always serves the YANG editor and none of the "hub only" rows. So
// it does not read parts.UIMode, nor the fields that serve the hub alone: Tree,
// Broker, Dispatch, CommandTrees and PowerUsers.
//
// A commit there has the origin of a local session and no automatic rollback.
//
// The caller MUST give the manager a commit scope first
// (EditorManager.SetCommitScope). Without one a commit says that it applied, and
// nothing records it or passes it on.
//
// The manager MUST NOT have the hub's commit hook, live verify hook or confirm
// window, now or later. They act on the hub's own configuration: a commit of
// this file would reload the hub, and with the origin of a local session it
// would skip the hub's lockout check.
func NewFileEditorMount(address []string, parts EditorParts) http.Handler {
	m := newFileEditorMount(address, parts)
	return m.enter(m.fileMux())
}

// newFileEditorMount builds the mount that NewFileEditorMount serves.
func newFileEditorMount(address []string, parts EditorParts) *EditorMount {
	switch {
	case parts.Manager == nil:
		panic("BUG: web: the mount of a configuration file has no editor manager")
	case !parts.Manager.hasCommitScope():
		panic("BUG: web: the mount of a configuration file has no commit scope")
	case parts.Manager.hasHubCommitPart():
		panic("BUG: web: the mount of a configuration file has a commit hook, a live verify hook or a confirm window, which act on the hub's own configuration")
	case parts.Renderer == nil:
		panic("BUG: web: the mount of a configuration file has no renderer")
	case parts.Schema == nil:
		panic("BUG: web: the mount of a configuration file has no schema")
	case parts.Authenticate == nil:
		panic("BUG: web: the mount of a configuration file has no authentication")
	case !parts.OtherEditors.registered():
		panic("BUG: web: the mount of a configuration file is not registered beside the hub's own editor")
	}
	file, err := parts.Manager.storedName()
	if err != nil {
		panic("BUG: web: the manager of an editor mount edits no stored configuration file: " + err.Error())
	}
	// The committed tree of the parts is the hub's. This mount reads its file
	// through the manager alone.
	parts.Tree = nil
	// A change of this file is no change of the hub's configuration, so no
	// viewer of the hub's pages hears of it. The panel that the command trees
	// fill posts to a "hub only" row.
	parts.Broker = nil
	parts.CommandTrees = nil
	m := &EditorMount{prefix: mountPrefix(address), file: file}
	parts.Manager.claimFile(m.prefix, file)
	parts.Renderer = parts.Renderer.onMount(m)
	m.parts = parts
	m.detail = HandleFragment(parts.Renderer, parts.Schema, parts.Tree, parts.Manager, parts.Insecure, parts.Authorizer)
	m.view = m.detail
	return m
}

// mountPrefix answers the percent-encoded prefix that address makes.
func mountPrefix(address []string) string {
	if len(address) == 0 {
		panic("BUG: web: an editor mount has no address of its own")
	}
	var prefix strings.Builder
	for _, segment := range address {
		switch segment {
		case "", ".", "..":
			panic("BUG: web: the address of an editor mount has an empty or a dot segment, which a browser removes")
		}
		prefix.WriteByte('/')
		prefix.WriteString(url.PathEscape(segment))
	}
	return prefix.String()
}

// fileMux serves the rows of every mount, and answers 404 for every other
// address. Its requests have no prefix any more. The mount has this mux to
// itself, so it can register "/show/": "/show" is a row too, and is therefore
// not redirected.
func (m *EditorMount) fileMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", m.notFound)
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, m.address(showPathPrefix), http.StatusFound)
	})
	served := map[string]bool{}
	for _, route := range m.mounted(everyMountRow, m.checks) {
		mux.Handle(route.Pattern, route.Handler)
		served[patternPath(route.Pattern)] = true
	}
	// ServeMux redirects "/config/set" to a registered "/config/set/". It knows
	// no prefix, so that redirect would send the request, a POST with its body
	// included, to the hub's own editor.
	for path := range served {
		exact, subtree := strings.CutSuffix(path, "/")
		if !subtree {
			continue
		}
		if !served[exact] {
			mux.HandleFunc(exact, m.notFound)
		}
	}
	return mux
}

// everyMountRow selects the rows a mount of another file serves.
func everyMountRow(row editorRoute) bool { return row.scope == editorRouteEveryMount }

// notFound answers an address the mount does not have.
func (m *EditorMount) notFound(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, opererr.New("This configuration editor has no page at this address.",
		"It edits one stored configuration file, so it has no page that shows or changes the running system.",
		"Open "+m.address(showPathPrefix)).Error(), http.StatusNotFound)
}

// belowPrefix answers the address of r without the prefix of the mount, and
// false for an address that is not below it.
//
// It also refuses the addresses cutPrefix refuses. The hub's mux cleans an
// address before a mount sees it, but it leaves "%2e%2e" alone. The mount's own
// mux would clean a plain one with a redirect that has lost the prefix.
func (m *EditorMount) belowPrefix(r *http.Request) (*url.URL, bool) {
	if m.prefix == "" {
		return r.URL, true
	}
	escaped, err := escapedRequestPath(r)
	if err != nil {
		return nil, false
	}
	rest, found := m.cutPrefix(escaped)
	if !found {
		return nil, false
	}
	decoded, err := url.PathUnescape(rest)
	if err != nil {
		return nil, false
	}
	address := *r.URL
	address.Path = decoded
	if address.RawPath != "" {
		address.RawPath = rest
	}
	return &address, true
}

// cutPrefix answers the percent-encoded path without the prefix of the mount,
// and false for a path that is not below it. It answers "/" for the prefix
// alone. It refuses a path with an empty, "." or ".." segment, encoded or not.
func (m *EditorMount) cutPrefix(path string) (rest string, found bool) {
	rest, found = cutEscapedPrefix(path, m.prefix)
	if !found {
		return "", false
	}
	if rest == "" {
		return "/", true
	}
	segments := strings.Split(rest, "/")[1:]
	for i, segment := range segments {
		plain, err := url.PathUnescape(segment)
		if err != nil {
			return "", false
		}
		switch plain {
		case ".", "..":
			return "", false
		case "":
			// The last one is what follows the slash at the end.
			if i < len(segments)-1 {
				return "", false
			}
		}
	}
	return rest, true
}

// cutEscapedPrefix removes prefix from the percent-encoded path, segment by
// segment, and answers false when path is not below it. A browser may encode
// more characters than prefix does. http.StripPrefix cannot do this: it compares
// one text with both the decoded and the encoded path, so a prefix with an
// encoded character never matches.
func cutEscapedPrefix(path, prefix string) (rest string, found bool) {
	rest = path
	for want := range strings.SplitSeq(strings.TrimPrefix(prefix, "/"), "/") {
		after, rooted := strings.CutPrefix(rest, "/")
		if !rooted {
			return "", false
		}
		segment, _, _ := strings.Cut(after, "/")
		decoded, err := url.PathUnescape(segment)
		if err != nil {
			return "", false
		}
		if url.PathEscape(decoded) != want {
			return "", false
		}
		rest = after[len(segment):]
	}
	return rest, true
}

// permission answers what an account is asked for when it runs command on this
// mount. The file's name follows the command, as in an SSH session on a named
// configuration (cli.Model.SetConfigAuthorizer): "config commit other.conf".
func (m *EditorMount) permission(command string) string {
	if m.file == "" {
		return command
	}
	return command + " " + m.file
}
