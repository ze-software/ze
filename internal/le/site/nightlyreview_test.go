// Design: docs/contributing/gh-pages.md -- the nightly word of a homepage review render, and the check that refuses its homepage
// Related: buildproducer_test.go -- fullArtifactFixture; home_test.go -- homeFixture; lgreplay_check_test.go -- lgReplayCheckedRefusal
package site

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// reviewNightlyFixture is a review server's nightly listener, on a documentation
// address (RFC 5737).
const reviewNightlyFixture = "https://203.0.113.7:8445/"

// reviewNightlyArtifact lays out an artifact a full build of a checkout wrote,
// whose homepage the home producer claims, and registers a home producer that
// renders the homepage over that artifact. ./le resolves its checkout to the
// fixture, so the registered build and check actions act on it.
func reviewNightlyArtifact(t *testing.T) (root, output string) {
	t.Helper()
	home := homeFixture(t)
	// A full build the nightly refusal let through would run with these inputs,
	// never with a daemon compiled from the checkout.
	stubLiveInputs(t, `[]`)
	stubProducers(t, Producer{Name: homeProducerName, Render: func(paths Paths) ([]string, error) {
		// The homepage reads its sources from homeFixture's checkout and is
		// written over this run's artifact, with the nightly base this run
		// names. The review render's stylesheet and script refresh reads
		// sources the fixture does not hold and plays no part in the base, so
		// renderHome runs without it.
		home.Output = paths.Output
		home.reviewNightly = paths.reviewNightly
		return renderHome(home)
	}})
	root, output = fullArtifactFixture(t, []Claim{{Route: homeRoute, Producers: []string{homeProducerName}}})
	writeHeroDemo(t, home.Repository, output)
	writeArtifactFile(t, output, factsFile, publishedFactsSnapshot)
	writeArtifactFile(t, filepath.Join(root, "website"), plainFigureRatchetFile, noRatchetedPages)
	t.Setenv(lepath.RootKey, root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	return root, output
}

// VALIDATES: AC-18's render and check, through the registered actions.
// ./le site build producer home nightly <url> renders that base into the
// homepage's start card, from which the launcher loads the lab and to which it
// routes the guest's mapped host name, and keeps the host name. ./le site
// check then refuses the artifact, naming the homepage, the base it names and
// ./le site build. Rendered again without the word, the homepage names the
// declared base and the check refuses nothing of it. A full build refuses the
// word, with code 2, before it writes anything.
// PREVENTS: a review base published to every visitor, a review render that
// silently names the declared base, and a full build that takes the word.
func TestReviewRenderNamesTheReviewNightly(t *testing.T) {
	root, output := reviewNightlyArtifact(t)
	stubBuildClock(t, producerRunNow)
	build := func(words ...string) int {
		t.Helper()
		_, code := Answer(append([]string{"build", "output", output}, words...))
		return code
	}
	check := func() (checkReport, int) {
		t.Helper()
		payload, code := Answer([]string{"check", "output", output})
		report, ok := payload.(checkReport)
		if !ok {
			t.Fatalf("check exited %d and returned %T", code, payload)
		}
		return report, code
	}
	declared := `data-nightly-base="` + nightlyBaseURL + `"`
	review := `data-nightly-base="` + reviewNightlyFixture + `"`
	host := `data-nightly-host="` + nightlyHostName + `"`

	if code := build(keywordProducer, homeProducerName, keywordNightly, reviewNightlyFixture); code != 0 {
		t.Fatalf("the review render exited %d, want 0", code)
	}
	page := readArtifact(t, output, homeDest)
	if !strings.Contains(page, review) {
		t.Fatalf("the review render does not name the review base on the start card:\n%s", page)
	}
	if !strings.Contains(page, host) {
		t.Errorf("the review render changed the guest's mapped host name, want %s", host)
	}
	if strings.Contains(page, declared) {
		t.Errorf("the review render still names the declared base %s", nightlyBaseURL)
	}
	report, code := check()
	if code != 1 {
		t.Fatalf("check of a homepage naming a review base exited %d, want 1", code)
	}
	refusal := lgReplayCheckedRefusal(t, report.Nightly, nightlyRestoreCommand)
	for _, want := range []string{"The homepage (" + homeDest + ")", strconv.Quote(reviewNightlyFixture), nightlyBaseURL} {
		if !strings.Contains(refusal.Problem(), want) {
			t.Errorf("the refusal does not name %s: %s", want, refusal.Problem())
		}
	}
	if !strings.Contains(refusal.Why(), "nightly word") {
		t.Errorf("the refusal does not say which render names the review base: %s", refusal.Why())
	}

	if code := build(keywordProducer, homeProducerName); code != 0 {
		t.Fatalf("the render without the word exited %d, want 0", code)
	}
	page = readArtifact(t, output, homeDest)
	if !strings.Contains(page, declared) || !strings.Contains(page, host) {
		t.Fatalf("the render without the word does not name the declared base and host:\n%s", page)
	}
	if strings.Contains(page, review) {
		t.Errorf("the render without the word kept the review base")
	}
	// The fixture's homepage is not a whole published site, so other checks
	// may still refuse it: what this reads is that the nightly check does not.
	report, _ = check()
	if len(report.Nightly) != 0 {
		t.Fatalf("the check refused the homepage naming the declared base: %+v", report.Nightly)
	}

	record := producerRecordPath(Paths{Repository: root, Output: output})
	recordBefore, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if code := build(keywordNightly, reviewNightlyFixture); code != 2 {
		t.Fatalf("a full build with the nightly word exited %d, want the usage refusal 2", code)
	}
	if after := readArtifact(t, output, homeDest); after != page {
		t.Errorf("a refused full build rewrote the homepage")
	}
	if recordAfter, err := os.ReadFile(record); err != nil || !bytes.Equal(recordAfter, recordBefore) {
		t.Errorf("a refused full build changed the build record (%v)", err)
	}
}

// VALIDATES: the nightly word is refused, before anything is written, when its
// value is no base the homepage can load the router lab from (not https, no
// host, a user name, a query, a fragment, no trailing slash, not written as a
// URL is written, empty), and when the run does not render the homepage. Each
// refusal names the review render as its fix.
// PREVENTS: a homepage that joins router-lab/ to a base it cannot load from,
// an attribute broken by the value, and a word that silently changes nothing.
func TestReviewNightlyRefusesABaseThePageCannotLoad(t *testing.T) {
	stubProducers(t,
		Producer{Name: homeProducerName, Render: func(Paths) ([]string, error) {
			t.Error("a refused review render ran the homepage")
			return nil, nil
		}},
		Producer{Name: "guides", Render: func(Paths) ([]string, error) {
			t.Error("a refused review render ran a producer")
			return nil, nil
		}},
	)
	root, output := fullArtifactFixture(t, []Claim{
		{Route: homeRoute, Producers: []string{homeProducerName}},
		{Route: "/guides/", Producers: []string{"guides"}},
	})
	record := producerRecordPath(Paths{Repository: root, Output: output})
	recordBefore, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(name string, producers []string, nightly, want string) {
		t.Helper()
		_, err := buildProducers(producerBuildOptions{Repository: root, Output: output, Producers: producers, Nightly: nightly})
		if err == nil {
			t.Errorf("%s: the review render was accepted", name)
			return
		}
		for _, part := range []string{want, "\nfix: " + nightlyReviewCommand} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: the refusal lacks %q: %v", name, part, err)
			}
		}
	}
	home := []string{homeProducerName}
	for name, bad := range map[string]struct{ value, want string }{
		"plain http":      {"http://203.0.113.7:8445/", "not an https address"},
		"relative":        {"/tmp/nightly/", "not an https address"},
		"no host":         {"https:///tmp/nightly/", "names no host"},
		"a user name":     {"https://user@203.0.113.7:8445/", "user name"},
		"a query":         {"https://203.0.113.7:8445/?base=other", "query"},
		"an empty query":  {"https://203.0.113.7:8445/?", "query"},
		"a fragment":      {"https://203.0.113.7:8445/#top", "fragment"},
		"no slash":        {"https://203.0.113.7:8445", "does not end with /"},
		"an inner path":   {"https://203.0.113.7:8445/nightly", "does not end with /"},
		"a quote":         {`https://203.0.113.7:8445/"onload=/`, "not written as a URL is written"},
		"an upper scheme": {"HTTPS://203.0.113.7:8445/", "not written as a URL is written"},
	} {
		refused(name, home, bad.value, bad.want)
	}
	refused("without the homepage", []string{"guides"}, reviewNightlyFixture, "does not render the homepage")
	if recordAfter, err := os.ReadFile(record); err != nil || !bytes.Equal(recordAfter, recordBefore) {
		t.Errorf("a refused review render changed the build record (%v)", err)
	}

	arguments := leaction.Arguments{keywordProducer: {homeProducerName}, keywordNightly: {""}}
	if _, code := runProducerBuild(root, arguments); code != 2 {
		t.Errorf("an empty nightly value answered %d, want the usage refusal 2", code)
	}
}
