// Design: docs/contributing/gh-pages.md -- configuration examples before publication
// Related: examples.go -- checkSiteExamples, exampleRefusal

package site

import (
	"context"
	"strings"
	"testing"
)

// VALIDATES: an example Ze refuses for a kernel feature this machine lacks
// stays refused, the refusal repeats the feature Ze named, and its fix gives
// the run whose kernel can judge the example.
// PREVENTS: a correct page edited to suit the machine that checked it, and an
// example nothing judged passing the site check.
func TestSiteExampleRefusedByTheKernelNamesTheLabRun(t *testing.T) {
	paths := Paths{Output: t.TempDir()}
	writeArtifactFile(t, paths.Output, "lab.html", `<pre><code class="language-ze">bgp {}</code></pre>`)
	run := func(context.Context, string, []string, []string) ([]string, error) {
		return []string{"the kernel module nft_socket is not loaded"}, nil
	}

	_, bad, err := checkSiteExamples(t.Context(), paths, nil, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) != 1 {
		t.Fatalf("refusals = %+v, want the example refused", bad)
	}
	if !strings.Contains(bad[0].Why, "nft_socket") {
		t.Errorf("the refusal does not repeat the missing module: %q", bad[0].Why)
	}
	if !strings.Contains(bad[0].Fix, `./le --name <name> test qemu docker-lab lab "site check" timeout 15m`) {
		t.Errorf("the refusal does not name the run on the lab kernel: %q", bad[0].Fix)
	}
	if (&checkReport{InvalidExamples: bad}).exit() != 1 {
		t.Error("the check accepted an example no kernel judged")
	}
}
