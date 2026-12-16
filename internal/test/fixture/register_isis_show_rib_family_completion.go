// Design: docs/architecture/cli/command-completion.md -- value completion of a `| limit` key narrowed to the selected protocol provider's families
// Related: register_ui_limit_completes_family_value.go -- the same Tab frame read for show bgp's family key
// Related: ui_fixture_display_fill_completion.go -- displayFillTabAfter, the PTY driver of `ze cli`

package fixture

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// showRIBISISFamilyLine is the line typed before Tab: the `family` key of
// show rib with the isis provider selected by the word after the command.
const showRIBISISFamilyLine = "show rib isis | limit family "

func init() {
	registerFixture("isis/show-rib-isis-family-completion", showRIBISISFamilyCompletion)
}

// showRIBISISFamilyCompletion answers AC-3 of spec-show-rib-8-isis over a
// real SSH CLI session to the daemon the .ci started, which the inherited
// ze.ssh.* environment names: Tab after `show rib isis | limit family ` offers
// ipv4/unicast and ipv6/unicast, the families the isis provider declares, and
// no other value, so neither another registered family nor a short form
// (`ipv6`) the family key's kind refuses. It waits for the menu's title and
// both families, the state the Tab frame draws, then reads every menu row.
func showRIBISISFamilyCompletion(ctx context.Context) error {
	env := displayFillEnvironment(os.Environ(), map[string]string{
		envTerm:    termXterm,
		envNoColor: "1",
	})
	supported := []string{familyIPv4Unicast, familyIPv6Unicast}
	screen, err := displayFillTabAfter(ctx, env, showRIBISISFamilyLine, completionsTitle, familyIPv4Unicast, familyIPv6Unicast)
	if err != nil {
		return err
	}
	if err := refuseShortFamilyForms(showRIBISISFamilyLine, screen); err != nil {
		return err
	}
	rows := dropdownRows(screen)
	if len(rows) == 0 {
		return fmt.Errorf("tab after `%s` drew no menu row:\n%s", showRIBISISFamilyLine, screen)
	}
	for _, row := range rows {
		if !slices.Contains(supported, row) {
			return fmt.Errorf("tab after `%s` offered %q, which the isis provider does not answer (it declares %q):\n%s",
				showRIBISISFamilyLine, row, supported, screen)
		}
	}
	var ok textbuf.Buffer
	ok.Str("OK: tab after `").Str(showRIBISISFamilyLine).Str("` offered exactly ").Join(rows, ", ")
	fmt.Println(ok.String())
	return nil
}
