// Design: docs/architecture/cli/command-completion.md -- value completion of a `| limit` key narrowed to the selected protocol provider's families
// Related: register_isis_show_rib_family_completion.go -- the isis provider's families
// Related: register_ospf_show_rib_family_completion.go -- the ospf provider's families
// Related: register_ui_limit_completes_family_value.go -- refuseShortFamilyForms, dropdownRows
// Related: ui_fixture_display_fill_completion.go -- displayFillTabAfter, the PTY driver of `ze cli`

package fixture

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// showRIBProviderFamilyCompletion proves, over a real SSH CLI session to the
// daemon the .ci started, which the inherited ze.ssh.* environment names, that
// Tab after `show rib <protocol> | limit family ` offers the families the
// protocol's provider declares and no other value: neither another registered
// family nor a short form (`ipv6`) the family key's kind refuses. It waits for
// the menu's title and every declared family, the state the Tab frame draws,
// then reads every menu row, so a declared family missing from the menu fails
// the wait and an extra row fails the read.
func showRIBProviderFamilyCompletion(ctx context.Context, protocol string, declared ...string) error {
	var typed textbuf.Buffer
	typed.Str("show rib ").Str(protocol).Str(" | limit family ")
	line := typed.String()
	env := displayFillEnvironment(os.Environ(), map[string]string{
		envTerm:    termXterm,
		envNoColor: "1",
	})
	awaited := append([]string{completionsTitle}, declared...)
	screen, err := displayFillTabAfter(ctx, env, line, awaited...)
	if err != nil {
		return err
	}
	if err := refuseShortFamilyForms(line, screen); err != nil {
		return err
	}
	rows := dropdownRows(screen)
	if len(rows) == 0 {
		return fmt.Errorf("tab after `%s` drew no menu row:\n%s", line, screen)
	}
	for _, row := range rows {
		if !slices.Contains(declared, row) {
			return fmt.Errorf("tab after `%s` offered %q, which the %s provider does not answer (it declares %q):\n%s",
				line, row, protocol, declared, screen)
		}
	}
	var ok textbuf.Buffer
	ok.Str("OK: tab after `").Str(line).Str("` offered exactly ").Join(rows, ", ")
	fmt.Println(ok.String())
	return nil
}
