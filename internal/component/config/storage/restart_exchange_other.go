// Design: docs/architecture/storage-backends.md -- durable restart marker publication.
//go:build !linux && !darwin

package storage

import (
	"errors"
	"os"
)

func exchangeRestartFiles(_ *os.File) error { return errors.ErrUnsupported }
