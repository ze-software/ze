// Design: docs/contributing/gh-pages.md -- the wiki's configuration examples, judged as the website's are
// Related: examplewiki.go -- judgeWikiExamples
// Related: examplevalidator.go -- the refusals of a missing daemon and a missing image

package site

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
	sitewiki "github.com/ze-software/ze/internal/le/site/wiki"
)

// VALIDATES: a wiki example Ze refuses is named by its page and by the line its
// fence opens on, with Ze's own message, and a correct one beside it is not.
// The method judges two pages with a validator that refuses one known input.
// PREVENTS: a wiki page showing a configuration Ze does not accept.
func TestWikiExampleRefusedByPageAndLine(t *testing.T) {
	pages := []sitewiki.ExamplePage{
		{Name: "bgp.md", Source: []byte("# BGP\n\n```ze\nbgp { router-id 192.0.2.1; }\n```\n")},
		{Name: "firewall.md", Source: []byte("# Firewall\n\nText.\n\n- Item:\n\n  ```ze\n  firewall { final reject; }\n  ```\n")},
	}
	run := func(_ context.Context, _ string, samples, _ []string) ([]string, error) {
		answers := make([]string, len(samples))
		for i, sample := range samples {
			if sample == "firewall { final reject; }" {
				answers[i] = "unknown leaf final"
			}
		}
		return answers, nil
	}
	report, err := judgeWikiExamples(t.Context(), "", pages, map[string]configNode{"bgp": {}, "firewall": {}}, run)
	if err != nil {
		t.Fatal(err)
	}
	if report.Checked != 2 || len(report.Refused) != 1 {
		t.Fatalf("checked %d, refused %+v, want 2 checked and 1 refused", report.Checked, report.Refused)
	}
	refusal := report.Refused[0]
	if !strings.Contains(refusal.Problem, "firewall.md:7 (ze)") {
		t.Errorf("the refusal does not name the page and line: %q", refusal.Problem)
	}
	if refusal.Why != "unknown leaf final" {
		t.Errorf("the refusal does not carry Ze's message: %q", refusal.Why)
	}
}

// VALIDATES: a plain or text fence that opens with a Ze root is refused by page
// and line, and the marked examples of the run are still judged. A fence that
// says it is something else is left alone.
// PREVENTS: a wiki configuration escaping validation because nobody labeled it.
func TestWikiUnmarkedConfigurationIsRefused(t *testing.T) {
	pages := []sitewiki.ExamplePage{{Name: "bfd.md", Source: []byte(
		"```\nbfd { enabled true; }\n```\n" +
			"```text\n# comment\nset bfd enabled true\n```\n" +
			"```yang\nbfd { }\n```\n" +
			"```text\nPeer  State\n```\n" +
			"```ze\nbfd { enabled true; }\n```\n")}}
	judged := 0
	run := func(_ context.Context, _ string, samples, _ []string) ([]string, error) {
		judged = len(samples)
		return make([]string, len(samples)), nil
	}
	report, err := judgeWikiExamples(t.Context(), "", pages, map[string]configNode{"bfd": {}}, run)
	if err != nil {
		t.Fatal(err)
	}
	if judged != 1 {
		t.Errorf("the validator received %d examples, want the marked one", judged)
	}
	if len(report.Refused) != 2 {
		t.Fatalf("refused %+v, want the two unmarked configurations", report.Refused)
	}
	for i, place := range []string{"bfd.md:2 ", "bfd.md:6 "} {
		if !strings.Contains(report.Refused[i].Problem, place) {
			t.Errorf("refusal %d = %q, want it to name %q", i, report.Refused[i].Problem, place)
		}
	}
}

// VALIDATES: a wiki excerpt reaches Ze inside the context its label names, the
// one the website gives the same label.
// PREVENTS: a second, different meaning of a label for the wiki.
func TestWikiExcerptIsWrappedAsOnTheWebsite(t *testing.T) {
	const excerpt = "family {\n    ipv4/unicast { prefix { maximum 1000; } }\n}"
	pages := []sitewiki.ExamplePage{{Name: "peers.md", Source: []byte("```ze-routing-family\n" + excerpt + "\n```\n")}}
	want, err := siteExampleInput("ze-routing-family", excerpt)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	run := func(_ context.Context, _ string, samples, _ []string) ([]string, error) {
		got = samples
		return make([]string, len(samples)), nil
	}
	report, err := judgeWikiExamples(t.Context(), "", pages, map[string]configNode{"bgp": {}}, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Refused) != 0 {
		t.Fatalf("the excerpt was refused: %+v", report.Refused)
	}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("Ze received %q, want %q", got, want)
	}
	if !strings.HasPrefix(got[0], siteBGPStart) {
		t.Errorf("the excerpt was not wrapped: %q", got[0])
	}
}

// VALIDATES: the wiki's ExaBGP migration commands reach Ze's declaration mode,
// and the same command with anything added is refused before a container runs.
// PREVENTS: a wiki page starting a program the checker has no declaration for.
func TestWikiMigrationCommandsAreExact(t *testing.T) {
	const command = "ze exabgp plugin --family ipv4/unicast ./run/public.py"
	example := func(run string) string {
		return `bus { endpoint public { external { run "` + run + `"; } } }`
	}
	if err := checkSiteBusPrograms("ze", example(command)); err != nil {
		t.Errorf("the wiki's own command was refused: %v", err)
	}
	if err := checkSiteBusPrograms("ze", example(command+" --other")); err == nil {
		t.Error("a command the checker does not list was accepted")
	}
}

// stubDocker puts a docker command on PATH that prints message and fails.
func stubDocker(t *testing.T, message string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\necho \"" + message + "\" >&2\nexit 125\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil { //nolint:gosec // an executable stub in the test's own directory
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

// VALIDATES: the validator asks the daemon DOCKER_HOST names, and a daemon that
// does not answer is a refusal that says how to name another one.
// PREVENTS: a pass, or a refusal with no way out, where Docker listens on
// another socket than its default.
func TestExampleValidatorNamesTheDaemonFix(t *testing.T) {
	stubDocker(t, "no daemon at $DOCKER_HOST")
	t.Setenv("DOCKER_HOST", "unix:///elsewhere/docker.sock")
	_, err := validateSiteExamples(t.Context(), t.TempDir(), []string{"bgp { }"}, nil)
	if err == nil {
		t.Fatal("the examples passed with no Docker daemon")
	}
	for _, want := range []string{"no daemon at unix:///elsewhere/docker.sock", "set DOCKER_HOST"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not contain %q: %v", want, err)
		}
	}
}

// VALIDATES: a missing runner image is a refusal that names the pull command.
// PREVENTS: a batch that never ran counting as examples Ze accepted.
func TestExampleValidatorNamesTheImageFix(t *testing.T) {
	stubDocker(t, "No such image")
	binary := filepath.Join(t.TempDir(), "ze")
	writeFixtureFile(t, binary, "binary")
	_, err := runSiteExampleBatch(t.Context(), interoplab.NewBuildToolDocker(), binary, "arm64", []string{"bgp { }"}, false)
	if err == nil {
		t.Fatal("the examples passed with no runner image")
	}
	for _, want := range []string{"No such image", "docker pull " + interoplab.StaticBinaryImage, "DOCKER_HOST"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not contain %q: %v", want, err)
		}
	}
}
