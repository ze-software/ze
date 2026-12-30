// Related: source_receipt.go -- revokeOwnerRetained, the production revocation

package reactor

import (
	"context"

	"github.com/ze-software/ze/internal/component/plugin"
)

// revokeOwner is revokeOwnerRetained for a test that needs only the revocation.
func (store *sourceReceiptStore) revokeOwner(ctx context.Context, owner plugin.SelectedOwner) error {
	_, err := store.revokeOwnerRetained(ctx, owner)
	return err
}
