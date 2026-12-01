// Design: docs/architecture/storage-backends.md -- restoring saved filter inputs.
// Related: storage_restore_filters.go -- the offline and live functional scenarios.

package fixture

import "context"

func init() {
	Register("plugin/data-restore-config-filter-inputs-offline", func(ctx context.Context, args []string) error {
		return restoreFilterInputs(ctx, args, false)
	})
	Register("plugin/data-restore-config-filter-inputs-live", func(ctx context.Context, args []string) error {
		return restoreFilterInputs(ctx, args, true)
	})
}
