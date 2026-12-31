// Design: docs/research/l2tpv2-ze-integration.md -- same-file unit stream handoff

//go:build linux

package kernel

import (
	"errors"
	"io"
	"os"
)

// This function borrows the exact original file while constructing its polled
// reader. On any error the consuming session lease still owns unit.Close.
func newInterruptibleCreatedUnit(unit *CreatedUnit, file *os.File) (io.ReadWriteCloser, error) {
	if unit == nil {
		return nil, errors.New("ppp: no original unit file to wrap")
	}
	if file == nil {
		return nil, errors.New("ppp: no original unit file to wrap")
	}
	if unit.file != file {
		return nil, errors.New("ppp: no original unit file to wrap")
	}
	return newInterruptibleSessionFile(file, "ppp.unit", unit.Close)
}

// newInterruptibleSessionFile keeps file as the stream's original and reads
// through a polled duplicate. file MUST already be attached to its PPP channel
// or unit (interruptibleFDFile says why).
func newInterruptibleSessionFile(file *os.File, name string, closeFile func() error) (io.ReadWriteCloser, error) {
	if file == nil {
		return nil, errors.New("ppp: original stream file has no owner")
	}
	if closeFile == nil {
		return nil, errors.New("ppp: original stream file has no owner")
	}
	connection, err := file.SyscallConn()
	if err != nil {
		return nil, err
	}
	var reader *os.File
	var readerErr error
	if err := connection.Control(func(fd uintptr) { reader, readerErr = openPolledReader(int(fd), name) }); err != nil {
		return nil, err
	}
	if readerErr != nil {
		return nil, readerErr
	}
	return &interruptibleFDFile{channel: file, reader: reader, closeChannel: closeFile}, nil
}
