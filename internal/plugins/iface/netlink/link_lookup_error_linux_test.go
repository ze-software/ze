//go:build linux

// Design: docs/architecture/iface/README.md -- the Linux interface backend
// Related: manage_linux.go -- linkLookupError

package ifacenetlink

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
)

// TestLinkLookupErrorNamesOnlyAnAbsentLink separates the two ways a link lookup
// fails.
//
// VALIDATES: the kernel's "no such link" reaches a caller as
// iface.ErrInterfaceNotFound.
// PREVENTS: a lookup that did not answer being read as a device that is gone,
// which would drop an address or a route still installed.
func TestLinkLookupErrorNamesOnlyAnAbsentLink(t *testing.T) {
	assert.ErrorIs(t, linkLookupError(netlink.LinkNotFoundError{}), iface.ErrInterfaceNotFound)

	unanswered := errors.New("netlink receive: interrupted")
	assert.NotErrorIs(t, linkLookupError(unanswered), iface.ErrInterfaceNotFound)
	assert.ErrorIs(t, linkLookupError(unanswered), unanswered)
}
