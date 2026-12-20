// Fixture: a sibling package of the container plugin registering its command
// through container.RegisterSiblingCommand, whose Handle answers the RPC.
package sibling

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/plugins/container"
)

const wireShowSibling = "ze-sibling:show-list"

func init() {
	container.RegisterSiblingCommand(&container.SiblingCommand{
		WireMethod: wireShowSibling,
		Handle:     handleShow,
	})
}

// handleShow refuses with a plain error, which the scan reads as a site.
func handleShow(_ context.Context, _ []string) (any, error) {
	return nil, errors.New("sibling refused")
}
