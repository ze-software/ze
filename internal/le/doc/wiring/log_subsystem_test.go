// Design: docs/architecture/core-design.md -- the checks this gate runs itself
// Overview: checks.go -- checkLogSubsystemKeys, subsystemReadingsInGo
//
// Goal: prove the ci-log-subsystem-key gate refuses exactly the hyphenated
// ze.log keys that name no subsystem in any spelling. Method: build a fixture
// tree whose Go source declares a plugin name, a dotted logger name and a
// literal hyphenated logger name, write one .ci per key form, and run the
// check on each.

package docwiring

import (
	"strings"
	"testing"
)

// TestALogKeyIsJudgedInEverySpellingEnvReads holds the gate to the env
// reading: a dot, a hyphen and an underscore are one separator.
//
// VALIDATES: a hyphenated key whose reading is a declared plugin name, a
// declared dotted logger name, a literal hyphenated logger name or a leading
// run of one of them passes; a hyphenated key that names nothing in any
// spelling is refused, and the refusal names the file and the key without
// proposing the dotted spelling as a fix.
// PREVENTS: the gate refusing ze.log.bgp-rib, which env reads as bgp.rib since
// the hyphen became a separator, and the gate passing a key nothing reads.
func TestALogKeyIsJudgedInEverySpellingEnvReads(t *testing.T) {
	const source = "package x\n\n" +
		"var plugin = \"bgp-filter-prefix\"\n" +
		"var logger = \"daemon.managed.server\"\n" +
		"var literal = \"l2tp-shaper\"\n"

	for _, tc := range []struct {
		name    string
		key     string
		refused bool
	}{
		{"plugin name with hyphens", "bgp-filter-prefix", false},
		{"dotted logger, hyphenated key", "daemon-managed-server", false},
		{"hyphenated logger literal", "l2tp-shaper", false},
		{"leading run of a plugin name", "bgp-filter", false},
		{"mixed separators", "daemon.managed-server", false},
		{"names no subsystem", "bgp-no-such-thing", true},
		{"a segment past every subsystem", "l2tp-shaper-extra", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel := "test/plugin/key.ci"
			root := tree(t, map[string]string{
				"internal/x/x.go": source,
				rel:               "option=env:var=ze.log." + tc.key + ":value=debug\n# ze.log.commented-no-such-key is a comment\n",
			})
			g := &checker{root: root, report: Report{Changed: []string{rel}}}

			result := g.checkLogSubsystemKeys()
			if result.Failed != tc.refused {
				t.Fatalf("ze.log.%s: refused = %v, want %v (%s %v)", tc.key, result.Failed, tc.refused, result.Message, result.Violations)
			}
			if !tc.refused {
				return
			}
			joined := strings.Join(result.Violations, "\n")
			if !strings.Contains(joined, rel+":1: ze.log."+tc.key) {
				t.Errorf("the refusal does not name %s line 1 and the key: %s", rel, joined)
			}
			if strings.Contains(joined, "commented-no-such-key") {
				t.Errorf("a key quoted in a comment was judged: %s", joined)
			}
			if strings.Contains(joined, "did you mean") {
				t.Errorf("the refusal proposes another spelling of the same key as a fix: %s", joined)
			}
		})
	}
}

// TestRetiredLogSubsystemKeysAreRefused proves that renamed bgp.reactor*,
// hub.*, update-check, self-update, and removed ze.log.backend keys in .ci
// tests are refused with their canonical replacement name.
//
// VALIDATES: dotted and hyphenated retired subsystem keys are refused even
// when a non-logging literal still carries the old spelling elsewhere.
// PREVENTS: .ci drift reintroducing bgp.reactor*, hub.*, or ze.log.backend.
func TestRetiredLogSubsystemKeysAreRefused(t *testing.T) {
	const source = "package x\n\nvar keep = \"bgp.reactor\"\n"
	for _, tc := range []struct {
		key  string
		want string
	}{
		{"bgp.reactor", "ze.log.bgp"},
		{"bgp.reactor.peer", "ze.log.bgp.peer"},
		{"bgp.reactor.session", "ze.log.bgp.session"},
		{"hub.infra", "ze.log.daemon.startup"},
		{"hub.ssh", "ze.log.ssh"},
		{"backend", "system { log"},
		{"update-check", "ze.log.update.check"},
		{"self-update", "ze.log.update.apply"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			rel := "test/plugin/retired.ci"
			root := tree(t, map[string]string{
				"internal/x/x.go": source,
				rel:               "option=env:var=ze.log." + tc.key + ":value=debug\n",
			})
			g := &checker{root: root, report: Report{Changed: []string{rel}}}
			result := g.checkLogSubsystemKeys()
			if !result.Failed {
				t.Fatalf("ze.log.%s: expected refusal, got pass (%s)", tc.key, result.Message)
			}
			joined := strings.Join(result.Violations, "\n")
			if !strings.Contains(joined, tc.want) {
				t.Errorf("refusal for ze.log.%s does not name %q: %s", tc.key, tc.want, joined)
			}
		})
	}
}
