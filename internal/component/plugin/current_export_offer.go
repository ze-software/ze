// Design: docs/architecture/api/process-protocol.md -- current export-offer callback.
// Related: selected_current.go -- CurrentSelection remains read-only and separate.
package plugin

import (
	"context"
	"errors"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// WithCurrentExportOffer binds the current-export-offer callback on this exact
// Process connection before the owner is published. It copies the existing
// immutable reader record and never looks up a replacement process by name.
func (owner SelectedOwner) WithCurrentExportOffer(read rpc.CurrentExportOfferHandler) (SelectedOwner, error) {
	if err := owner.Current(); err != nil {
		return SelectedOwner{}, err
	}
	if owner.currentSelection == nil {
		return SelectedOwner{}, errors.New("current-export-offer requires the captured Process connection")
	}
	if read == nil {
		return SelectedOwner{}, errors.New("current-export-offer has no handler")
	}
	if owner.currentSelection.exportOffer != nil {
		return SelectedOwner{}, errors.New("current-export-offer is already bound")
	}
	connection := *owner.currentSelection
	connection.exportOffer = read
	owner.currentSelection = &connection
	return owner, nil
}

// HasCurrentExportOffer reports whether this captured process connection
// declared and bound the current-export-offer callback.
func (owner SelectedOwner) HasCurrentExportOffer() bool {
	if owner.currentSelection == nil {
		return false
	}
	return owner.currentSelection.exportOffer != nil
}

// CurrentExportOffer requests renewed current owner authority on this exact
// captured connection. A missing declaration, ended process, or mismatched
// reply fails closed without consulting a same-name replacement.
func (owner SelectedOwner) CurrentExportOffer(ctx context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
	ctx, cancel := rpc.CurrentExportOfferCallContext(ctx, &input)
	defer cancel()
	if err := input.Validate(time.Now()); err != nil {
		return nil, err
	}
	if err := owner.Current(); err != nil {
		return nil, err
	}
	if owner.currentSelection == nil {
		return nil, errors.New("current-export-offer has no original Process connection")
	}
	if owner.currentSelection.exportOffer == nil {
		return nil, errors.New("original exporting Process did not declare current-export-offer")
	}
	output, err := owner.currentSelection.exportOffer(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := owner.Current(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := output.Validate(input); err != nil {
		return nil, err
	}
	return output, nil
}
