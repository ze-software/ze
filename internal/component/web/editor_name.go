// Design: docs/architecture/web-interface.md -- how a request names its editor
// Overview: editor_mount.go -- the mount, whose checks end with this one
// Related: editor_address.go -- the address a name is made of
// Related: page_layout.templ, page_workbench.templ -- the page bodies that hold the name

package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// editorNameKey carries the name of the editor a request comes from. It is a
// header, and a key in the query of the address of a plain form, which can send
// no header.
const editorNameKey = "X-Ze-Editor"

// errNoEditorMount is a defect of Ze: a page, a form or an address of an editor,
// which belongs to one editor, was drawn for none. It never reaches the reader.
var errNoEditorMount = errors.New("BUG: web: a page, a form or an address of an editor was drawn for no editor mount")

// OtherEditors says whether the server has an editor beside the hub's own. The
// hub makes one, and gives the same one to its own editor (EditorParts), to the
// renderer of its other pages (Renderer.OnHubEditor) and to the feature routes
// (RouteDeps). It puts the hub's editor in one of three states:
//
//   - Nobody registered: a name is not looked at, and no page holds one.
//   - Somebody registered, and there is no other editor now: a wrong name is
//     refused and a missing one is accepted. No page is drawn with a name. A
//     page of an editor that is gone may still be open in a browser.
//   - There is another editor now: a request that changes something must have
//     the right name, and every page writes it.
//
// Safe for concurrent use once the server serves.
type OtherEditors struct {
	present func() bool
}

// Register states that the caller serves other editors, at any time when
// present answers true. It MUST be called before the server serves its first
// request, and once. The question is asked at each request and each page drawn,
// so present MUST be safe for concurrent use and quick.
func (o *OtherEditors) Register(present func() bool) {
	if present == nil {
		panic("BUG: web: the other editors of the server are registered with no question")
	}
	if o.present != nil {
		panic("BUG: web: the other editors of the server are registered twice")
	}
	o.present = present
}

// registered reports whether somebody serves other editors at some time.
func (o *OtherEditors) registered() bool {
	return o != nil && o.present != nil
}

// presentNow reports whether there is an editor beside the hub's own now. With
// nobody registered the hub's editor is the only one.
func (o *OtherEditors) presentNow() bool {
	return o.registered() && o.present()
}

// asksForName reports whether a request to this mount must say which editor it
// comes from, and so whether its pages write the name. The mount of another
// configuration file always asks: it is never the only editor. A name that a
// request does carry is judged by requireName even while this answers false.
func (m *EditorMount) asksForName() bool {
	return m.file != "" || m.parts.OtherEditors.presentNow()
}

// name answers what names this editor: the address of its mount.
func (m *EditorMount) name() string { return m.address("/") }

// isNamed reports whether name is the name of this editor. The two are compared
// as the address of a request is compared with the prefix: decoded, segment by
// segment, because a browser may encode more characters than the prefix does.
func (m *EditorMount) isNamed(name string) bool {
	if m.prefix == "" {
		return name == m.name()
	}
	rest, below := cutEscapedPrefix(name, m.prefix)
	return below && rest == "/"
}

// requireName refuses a request that names another editor, and one that names
// none when it changes something while asksForName is true. always asks for the
// name of a request that only reads, too. next sees no trace of the name,
// because some handlers refuse a query they do not know.
//
// A wrong name is refused after the other editors are gone too. A page of one of
// them can still be open, and a request it sends to the hub's editor would
// otherwise change the hub's own configuration.
//
// With nobody registered the server never had another editor, so the request
// passes as it is.
//
// It MUST run before next reads or writes anything of the editor. It never reads
// the address of the page, which a browser may hide.
func (m *EditorMount) requireName(always bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !m.parts.OtherEditors.registered() {
			next.ServeHTTP(w, r)
			return
		}
		inQuery, query := cutEditorNames(r.URL.RawQuery)
		inHeader := r.Header.Values(editorNameKey)
		for _, names := range [][]string{inHeader, inQuery} {
			for _, name := range names {
				if !m.isNamed(name) {
					http.Error(w, m.otherEditorRefusal(name).Error(), http.StatusForbidden)
					return
				}
			}
		}
		if len(inHeader)+len(inQuery) == 0 {
			if !m.asksForName() {
				next.ServeHTTP(w, r)
				return
			}
			if !always && onlyReads(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			http.Error(w, m.unnamedRefusal().Error(), http.StatusForbidden)
			return
		}
		unnamed := r.WithContext(r.Context())
		unnamed.Header = r.Header.Clone()
		unnamed.Header.Del(editorNameKey)
		address := *r.URL
		address.RawQuery = query
		unnamed.URL = &address
		next.ServeHTTP(w, unnamed)
	})
}

// onlyReads reports whether a request with method changes nothing. Every method
// but these two counts as a change, an unknown one included.
func onlyReads(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

// cutEditorNames answers the names in a raw query, and the query without them.
// The rest keeps its order and its encoding. A name whose encoding is broken is
// answered as it was sent, which is the name of no editor.
func cutEditorNames(raw string) (names []string, rest string) {
	if raw == "" {
		return nil, ""
	}
	var kept []string
	for pair := range strings.SplitSeq(raw, "&") {
		key, value, _ := strings.Cut(pair, "=")
		plainKey, err := url.QueryUnescape(key)
		if err != nil {
			// Not a name. The handler judges it, as it does with one editor.
			kept = append(kept, pair)
			continue
		}
		if plainKey != editorNameKey {
			kept = append(kept, pair)
			continue
		}
		name, err := url.QueryUnescape(value)
		if err != nil {
			name = value
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, raw
	}
	return names, strings.Join(kept, "&")
}

// unnamedRefusal answers a request that does not say which editor it comes from.
func (m *EditorMount) unnamedRefusal() *opererr.Error {
	return opererr.New("This request does not say which editor it comes from.",
		"This server has more than one configuration editor, so it cannot tell which configuration the request is meant for. Nothing was changed.",
		"Reload the page and try again. A script must send the header "+editorNameKey+": "+m.name()+" to this editor")
}

// otherEditorRefusal answers a request that names an editor which is not this
// one. The client chose name, so the answer shows a bounded part of it, quoted.
func (m *EditorMount) otherEditorRefusal(name string) *opererr.Error {
	return opererr.New("This request comes from another editor than the one it was sent to.",
		"It names the editor "+strconv.Quote(slogutil.BoundText(name))+", and this address belongs to the editor "+
			strconv.Quote(m.name())+". Nothing was changed.",
		"Open "+m.address(showPathPrefix)+" to work on the configuration of this address")
}

// editorNameAttributes answers the attributes that carry the prefix and name
// of the editor on the page body. It answers none on the general mount while
// the hub's editor is the only one.
func editorNameAttributes(ctx context.Context) templ.Attributes {
	mount, mounted := editorMountFrom(ctx)
	// refuse-by-default: guards writePage -- it answers the error of a missing mount before a page is drawn
	if !mounted {
		return nil
	}
	if !mount.asksForName() {
		return nil
	}
	// url.PathEscape made every segment of the name, so it holds no quote, no
	// backslash and no control character, and is a JSON string as it is.
	var headers textbuf.Buffer
	attrs := templ.Attributes{
		"hx-headers:inherited": headers.Str(`{"`).Str(editorNameKey).Str(`":"`).Str(mount.name()).Str(`"}`).String(),
	}
	if mount.prefix != "" {
		attrs["data-editor-prefix"] = mount.prefix
	}
	return attrs
}

// formAddress answers the address that a plain form of the editor posts to:
// path on the mount that draws the form, with the name of the editor in the
// query while a request must have one. path is an address as the handlers write
// it, without the prefix. It MUST NOT be used for a form with method "get",
// whose fields replace the query.
func formAddress(ctx context.Context, path string) (string, error) {
	mount, mounted := editorMountFrom(ctx)
	if !mounted {
		return "", errNoEditorMount
	}
	address := mount.address(path)
	if !mount.asksForName() {
		return address, nil
	}
	separator := byte('?')
	if strings.Contains(address, "?") {
		separator = '&'
	}
	var named textbuf.Buffer
	return named.Str(address).Byte(separator).Str(editorNameKey).Byte('=').Str(url.QueryEscape(mount.name())).String(), nil
}
