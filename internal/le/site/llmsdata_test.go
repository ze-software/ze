// Design: website/AI.md -- llms.txt names each page by its absolute URL
package site

import "testing"

// VALIDATES: a menu link to a homepage heading becomes one clean absolute URL.
// PREVENTS: llms.txt printing https://ze-software.net/./index.md#nightly.
func TestAMenuHeadingLinkBecomesACleanURL(t *testing.T) {
	for _, tc := range []struct{ href, mirror, page string }{
		{"./#nightly", "index.md#nightly", "#nightly"},
		{"guides/ipsec/", "release/master/guides/ipsec/index.md", "release/master/guides/ipsec/"},
		{"./guides/ipsec/#peers", "release/master/guides/ipsec/index.md#peers", "release/master/guides/ipsec/#peers"},
	} {
		if got := mirrorURL(tc.href); got != siteBase+tc.mirror {
			t.Errorf("mirrorURL(%q) = %q, want %q", tc.href, got, siteBase+tc.mirror)
		}
		if got := pageURL(tc.href); got != siteBase+tc.page {
			t.Errorf("pageURL(%q) = %q, want %q", tc.href, got, siteBase+tc.page)
		}
	}
	if got := mirrorURL(siteBase + "./#nightly"); got != siteBase+"index.md#nightly" {
		t.Errorf("an absolute link kept its dot segment: %q", got)
	}
}
