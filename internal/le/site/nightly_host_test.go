// Design: website/AI.md -- the start card names the nightly site the router lab loads from
// Related: home.go -- nightlyBaseURL and nightlyHostName, the one declaration

package site

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// nightlyPythonString answers the string constant name of nightly.py.
func nightlyPythonString(t *testing.T, script, name string) string {
	t.Helper()
	found := regexp.MustCompile(`(?m)^`+name+` = "([^"]*)"$`).FindAllStringSubmatch(script, -1)
	if len(found) != 1 {
		t.Fatalf("nightly.py declares %s %d times as a string, want once", name, len(found))
	}
	return found[0][1]
}

// launcherAssignments answers the plain top-level assignments of ze-lab.sh,
// name=value at the start of a line, and refuses a name assigned twice.
func launcherAssignments(t *testing.T, launcher string) map[string]string {
	t.Helper()
	assignments := map[string]string{}
	for _, match := range regexp.MustCompile(`(?m)^([a-z_]+)=(\S+)$`).FindAllStringSubmatch(launcher, -1) {
		if _, twice := assignments[match[1]]; twice {
			t.Fatalf("ze-lab.sh assigns %s twice at top level", match[1])
		}
		assignments[match[1]] = match[2]
	}
	return assignments
}

// VALIDATES: the nightly base URL and the guest's mapped host name the homepage
// renders are the ones the nightly publication and the guest launcher use:
// nightly.py's DEFAULT_BASE_URL is nightlyBaseURL, the launcher's nightly_host
// is nightlyHostName, and the base is served under that host name. The files
// the launcher downloads are the ones nightly.py publishes: its Ze directory
// (ZE_PROJECT), SHA256SUMS (CHECKSUMS), the lab's stripped arm64 archive
// (ZE_LAB_ARCHIVE) and the lab configs archive (ZE_LAB_CONFIGS). The Ze
// archive the launcher downloads, and the one whose size the page shows
// (router-lab.js zeArchive), is the lab archive, never the full arm64 archive
// of ZE_ARCHIVES.
// PREVENTS: a page mapping one host name while the guest asks for another, a
// launcher asking the nightly site for a file it no longer publishes, and a
// guest downloading the full arm64 archive, which does not fit its root tmpfs
// while it unpacks.
func TestNightlyHostNameAgrees(t *testing.T) {
	root := nightlyRoot(t)
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, "third_party", "unkernel", name)) //nolint:gosec // the checkout's own sources
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	script := read("nightly.py")
	launcher := launcherAssignments(t, read("ze-lab.sh"))
	page, err := os.ReadFile(filepath.Join(root, "website", "assets", "js", "router-lab.js")) //nolint:gosec // the checkout's own sources
	if err != nil {
		t.Fatal(err)
	}

	if got := nightlyPythonString(t, script, "DEFAULT_BASE_URL"); got != nightlyBaseURL {
		t.Errorf("nightly.py DEFAULT_BASE_URL is %q, the homepage renders %q", got, nightlyBaseURL)
	}
	base, err := url.Parse(nightlyBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if base.Scheme != "https" || base.Host != nightlyHostName || base.Path != "/" {
		t.Errorf("nightlyBaseURL %q is not the HTTPS root of %s, the name the guest asks for", nightlyBaseURL, nightlyHostName)
	}

	archives := regexp.MustCompile(`\("arm64", "([^"]+)"\)`).FindAllStringSubmatch(script, -1)
	if len(archives) != 1 {
		t.Fatalf("nightly.py ZE_ARCHIVES names the arm64 archive %d times, want once", len(archives))
	}
	labArchive := nightlyPythonString(t, script, "ZE_LAB_ARCHIVE")
	if labArchive == archives[0][1] {
		t.Fatalf("nightly.py ZE_LAB_ARCHIVE is %q, the full arm64 archive of ZE_ARCHIVES", labArchive)
	}
	if got := launcher["ze_archive"]; got == archives[0][1] {
		t.Errorf("ze-lab.sh ze_archive=%s, the full arm64 archive: the guest must download the lab archive %s", got, labArchive)
	}
	pageArchives := regexp.MustCompile(`(?m)^const zeArchive = "([^"]*)";$`).FindAllStringSubmatch(string(page), -1)
	if len(pageArchives) != 1 {
		t.Fatalf("router-lab.js declares zeArchive %d times as a string, want once", len(pageArchives))
	}
	if pageArchives[0][1] != labArchive {
		t.Errorf("router-lab.js shows the size of %q, but the guest downloads the lab archive %q", pageArchives[0][1], labArchive)
	}
	for _, pair := range []struct{ launcher, published string }{
		{"nightly_host", nightlyHostName},
		{"nightly_directory", nightlyPythonString(t, script, "ZE_PROJECT")},
		{"checksums", nightlyPythonString(t, script, "CHECKSUMS")},
		{"ze_archive", labArchive},
		{"config_archive", nightlyPythonString(t, script, "ZE_LAB_CONFIGS")},
	} {
		got, found := launcher[pair.launcher]
		if !found {
			t.Errorf("ze-lab.sh declares no %s= at top level", pair.launcher)
			continue
		}
		if got != pair.published {
			t.Errorf("ze-lab.sh %s=%s, but the nightly site publishes %q", pair.launcher, got, pair.published)
		}
	}
}
