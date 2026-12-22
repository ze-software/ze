// Design: docs/contributing/gh-pages.md -- the container guide needs effective UID zero.
package site

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// PREVENTS: running the whole publication as root or assigning the root
// batch's diagnostics to the wrong rendered example.
func TestSiteContainerExamplesSeparateCredentials(t *testing.T) {
	paths := Paths{Output: t.TempDir()}
	const instance = "set container instance cache image redis:7"
	const ordinary = "set container shell idle-timeout 900"
	writeArtifactFile(t, paths.Output, "lab.html", `<code class="language-ze-container-root">`+instance+
		`</code><code class="language-ze">`+ordinary+`</code>`)
	run := func(_ context.Context, _ string, samples, rootSamples []string) ([]string, error) {
		if !slices.Equal(samples, []string{ordinary}) || !slices.Equal(rootSamples, []string{instance}) {
			t.Fatalf("ordinary %q, root %q", samples, rootSamples)
		}
		return []string{"", "bad image"}, nil
	}
	count, bad, err := checkSiteExamples(t.Context(), paths, nil, run)
	if err != nil || count != 2 || len(bad) != 1 {
		t.Fatalf("count %d, refusals %v, error %v", count, bad, err)
	}
	if !strings.Contains(bad[0].Problem, "lab.html, Ze example 1 (ze-container-root)") || bad[0].Why != "bad image" {
		t.Fatal(bad)
	}
}

// PREVENTS: a root label granting external programs or an unrelated configuration a root runner.
func TestSiteContainerExamplesRefuseUnrelatedInput(t *testing.T) {
	for _, body := range []string{
		"# set container instance cache image redis:7\nset system host lab",
		"set container instance cache image redis:7\nset bus endpoint worker external run ./watcher",
	} {
		if err := checkSiteBusPrograms("ze-container-root", body); err == nil {
			t.Fatalf("accepted root example %q", body)
		}
	}
}

// VALIDATES: both users get their own private CA directory and the same isolation.
func TestSiteExamplePrivateCADirectory(t *testing.T) {
	for _, uid := range []string{"65534", "0"} {
		spec := exampleContainer(nil, "amd64", 1, uid == "0")
		if spec.Network != "none" || len(spec.Mounts) != 0 || spec.Timeout <= 0 {
			t.Fatalf("unsafe validation container for UID %s", uid)
		}
		for _, flag := range []string{
			"--user=" + uid + ":" + uid, "--pull=never", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
			"--tmpfs=/etc/ze/local-ca:rw,noexec,nosuid,nodev,size=1m,mode=0700,uid=" + uid + ",gid=" + uid,
		} {
			if !slices.Contains(spec.Arguments, flag) {
				t.Errorf("UID %s missing %q", uid, flag)
			}
		}
	}
}
