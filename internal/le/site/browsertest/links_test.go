// Design: docs/contributing/gh-pages.md -- Documentation URLs in the canonical publication.
package browsertest

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	xhtml "golang.org/x/net/html"
)

// PREVENTS: moving a guide or renaming a section while a published page still
// sends a reader to the old address. Resolve the actual HTML, including links
// to pages outside the set of guides under review.
func TestPublishedDocumentationLinks(t *testing.T) {
	repository, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(recordedBrowserSite(repository))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close() //nolint:errcheck // Read-only publication.
	files := root.FS()
	cache := make(map[string]publishedLinks)
	fragments := 0
	for _, start := range []string{
		"index.html", "release/master/docs", "release/master/features", "release/master/guides",
		"release/master/compare", "release/master/reference/command-equivalents",
	} {
		pages, links := 0, 0
		err := fs.WalkDir(files, start, func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".html") {
				return err
			}
			pages++
			base := url.URL{Scheme: "https", Host: "ze-software.net", Path: "/" + name}
			for _, href := range readPublishedLinks(t, files, cache, name).hrefs {
				target, err := base.Parse(href)
				if err != nil {
					t.Errorf("%s: invalid href %q: %v", name, href, err)
					continue
				}
				if (target.Scheme != "https" && target.Scheme != "http") || !strings.EqualFold(target.Hostname(), base.Host) {
					continue
				}
				links++
				dest := strings.TrimPrefix(path.Clean(target.Path), "/")
				if strings.HasSuffix(target.Path, "/") {
					dest = path.Join(dest, "index.html")
				}
				info, err := fs.Stat(files, dest)
				if err == nil && info.IsDir() {
					dest = path.Join(dest, "index.html")
					info, err = fs.Stat(files, dest)
				}
				if err != nil || !info.Mode().IsRegular() {
					t.Errorf("%s: href %q has no file at %s", name, href, dest)
					continue
				}
				if id := target.Fragment; id != "" && !strings.EqualFold(id, "top") && strings.HasSuffix(dest, ".html") {
					fragments++
					if !readPublishedLinks(t, files, cache, dest).anchors[id] {
						t.Errorf("%s: href %q has no anchor %q in %s", name, href, id, dest)
					}
				}
			}
			return nil
		})
		if err != nil || pages == 0 || links == 0 {
			t.Errorf("%s: read %d pages, %d local links, error %v", start, pages, links, err)
		}
	}
	if fragments == 0 {
		t.Fatal("no published links exercised the HTML anchor check")
	}
}

// PREVENTS: accepting stale section slugs or a setting under the wrong parent
// when the configuration explorer would send the reader back to its root.
func TestPublishedConfigurationFragments(t *testing.T) {
	const name = "release/master/reference/configuration/index.html"
	files := fstest.MapFS{name: {Data: []byte(`<script id="config-tree" type="application/json">{
		"interface":{"name":"interface","children":[{"name":"xfrm"}]},
		"vpn":{"name":"vpn","children":[{"name":"ipsec","children":[{"name":"peer"}]}]}
	}</script><script id="config-owners" type="application/json">{"ipsec-vpn":{}}</script>`)}}
	page := readPublishedLinks(t, files, make(map[string]publishedLinks), name)
	for _, id := range []string{"interface", "interface/xfrm", "vpn/ipsec", "vpn/ipsec/peer"} {
		if !page.anchors[id] {
			t.Errorf("missing configuration path #%s", id)
		}
	}
	for _, id := range []string{"ipsec-vpn", "xfrm-interfaces", "interface/ipsec", "vpn//ipsec", "vpn/ipsec/unknown"} {
		if page.anchors[id] {
			t.Errorf("accepted nonexistent configuration path #%s", id)
		}
	}
}

type publishedLinks struct {
	hrefs   []string
	anchors map[string]bool
}

func readPublishedLinks(t *testing.T, files fs.FS, cache map[string]publishedLinks, name string) publishedLinks {
	t.Helper()
	if page, ok := cache[name]; ok {
		return page
	}
	file, err := files.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // The tokenizer reports read errors.
	page := publishedLinks{anchors: make(map[string]bool)}
	z := xhtml.NewTokenizer(file)
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			if !errors.Is(z.Err(), io.EOF) {
				t.Fatalf("%s: %v", name, z.Err())
			}
			cache[name] = page
			return page
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			tag, more := z.TagName()
			configTree := false
			if string(tag) == "noscript" {
				z.NextIsNotRawText()
			}
			for more {
				var key, value []byte
				key, value, more = z.TagAttr()
				switch {
				case string(tag) == "a" && string(key) == "href":
					page.hrefs = append(page.hrefs, strings.TrimSpace(string(value)))
				case string(key) == "id", string(tag) == "a" && string(key) == "name":
					page.anchors[string(value)] = true
					configTree = string(tag) == "script" && string(value) == "config-tree" &&
						strings.HasSuffix(name, "/reference/configuration/index.html")
				case string(tag) == "button" && string(key) == "data-cat":
					// site.js resolves category hashes against the rendered filter buttons.
					page.anchors[string(value)] = true
				}
			}
			if configTree {
				if z.Next() != xhtml.TextToken {
					t.Fatalf("%s: missing configuration tree JSON", name)
				}
				var roots map[string]publishedConfigNode
				if err := json.Unmarshal(z.Text(), &roots); err != nil {
					t.Fatalf("%s: invalid configuration tree: %v", name, err)
				}
				for _, node := range roots {
					page.addConfigPaths("", node)
				}
			}
		case xhtml.TextToken, xhtml.EndTagToken, xhtml.CommentToken, xhtml.DoctypeToken:
		}
	}
}

type publishedConfigNode struct {
	Name     string                `json:"name"`
	Children []publishedConfigNode `json:"children"`
}

// configscript.go's pathFromHash and nodeAt walk the exact slash-separated
// node names, including leaf nodes that have no static HTML anchor.
func (page publishedLinks) addConfigPaths(prefix string, node publishedConfigNode) {
	id := prefix + node.Name
	page.anchors[id] = true
	for _, child := range node.Children {
		page.addConfigPaths(id+"/", child)
	}
}
