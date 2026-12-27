// Design: docs/contributing/gh-pages.md -- the shared lab's controls and the tapes that call them
// Related: scenarios_showcase_control.go -- controlShowcaseLab

package siteterminaldemo

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// VALIDATES: every control a topic's tape calls is one the lab's fixture offers.
// PREVENTS: a renamed control that only a live recording would find.
func TestTopicTapesCallControlsTheLabOffers(t *testing.T) {
	tapes, err := filepath.Glob(filepath.Join(repoDemoRoot, "topics", "*", "*.tape"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tapes) == 0 {
		t.Fatal("no topic tape was found")
	}
	call := regexp.MustCompile(`ze-demo run showcase-lab control (\S+) (\w+)`)
	fixtures := make(map[string]labFixture)
	for _, fixture := range append(showcaseLabFixtures(), showcaseCustomer()) {
		fixtures[fixture.name] = fixture
	}
	calls := make(map[string]bool)
	for _, tape := range tapes {
		text, err := os.ReadFile(tape) //nolint:gosec // the glob names this repository's own tapes
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range call.FindAllStringSubmatch(string(text), -1) {
			name, verb := match[1], match[2]
			calls[name+" "+verb] = true
			fixture, ok := fixtures[name]
			if !ok {
				t.Errorf("%s controls %q, which the lab does not run", tape, name)
				continue
			}
			restart := fixture.restartable && (verb == controlStart || verb == controlStop)
			if _, ok := fixture.controls[verb]; !ok && !restart {
				t.Errorf("%s asks %s to %q, which its fixture does not offer", tape, name, verb)
			}
		}
	}
	for _, want := range []string{"frr " + controlSilence, "frr " + controlAnswer} {
		if !calls[want] {
			t.Errorf("no topic calls %q: the OSPF lab shows a silent neighbor with it", want)
		}
	}
}
