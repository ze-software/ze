// Design: docs/architecture/core-design.md -- kernel route redistribution
// Overview: maintable.go -- what a MainTable delivers

//go:build !linux

package routewatch

import (
	"errors"
	"time"
)

// MainTable exists on Linux only. OpenMainTable and OpenTable never return one here.
type MainTable struct{}

// OpenMainTable answers an error that is errors.ErrUnsupported.
func OpenMainTable(func(protocol int) bool) (*MainTable, error) {
	return nil, errors.ErrUnsupported
}

// OpenTable answers an error that is errors.ErrUnsupported.
func OpenTable(uint32, func(protocol int) bool) (*MainTable, error) {
	return nil, errors.ErrUnsupported
}

func (*MainTable) Close() {}

func (*MainTable) AwaitLinkChanges() error { return errors.ErrUnsupported }

func (*MainTable) ReadRoutes(bool, int) error { return errors.ErrUnsupported }

func (*MainTable) Receive(time.Duration, TableHandler) error { return errors.ErrUnsupported }
