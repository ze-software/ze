// Design: docs/architecture/firewall/firewall-irr.md -- selecting saved sets for restored rules.
// Related: irr.go -- reference normalization and limits for a firewall copy.

package irr

import (
	"context"
	"fmt"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func selectIRRRestoreInputs(ctx context.Context, sections []rpc.ConfigSection, source *storage.RestoreInputCapture) error {
	refs := parseIRRConfig(sections).allRefs()
	reader, err := store.NewRestoreReader(source, sections)
	if err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		if _, exists := seen[ref.Name]; exists {
			continue
		}
		seen[ref.Name] = struct{}{}
		state := newRefState(ref)
		if state.keyErr != "" {
			return fmt.Errorf("firewall IRR reference %s: %s", ref.Name, state.keyErr)
		}
		stored, err := reader.Capture(ctx, state.configured, state.asn)
		if err != nil {
			return fmt.Errorf("firewall IRR reference %s: %w", ref.Name, err)
		}
		set := copyOf(ref.Name, stored.Dataset.ASSet(), stored)
		if err := oversizedEntryError(ref.Name, set.entry); err != nil {
			return err
		}
	}
	return nil
}
