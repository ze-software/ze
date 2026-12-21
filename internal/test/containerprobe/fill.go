// Design: docs/architecture/container/runtime.md -- the test store and its fixture image
// Related: main.go -- dispatches the fill mode implemented here

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
)

// fillChunkSize is the write buffer size for fillFile: 64 KiB balances
// syscall count against reporting close to the exact byte where a hard quota
// refuses writes with EDQUOT.
const fillChunkSize = 64 << 10

// fillPattern is a non-zero byte written to every chunk so sparse holes never
// hide filesystem block allocation or project-quota accounting.
const fillPattern byte = 0x5a

// runFill parses CLI arguments for `ze-containerprobe fill <path> <bytes>`,
// calls fillFile, and returns the process exit status (0 on full write, 1 on
// I/O/quota failure, 2 on bad arguments).
func runFill(args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: ze-containerprobe fill PATH BYTES") //nolint:errcheck // exit status carries failure
		return 2
	}
	target, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fill: invalid byte count "+strconv.Quote(args[1])+": "+err.Error()) //nolint:errcheck // exit status carries failure
		return 2
	}
	if target <= 0 {
		fmt.Fprintln(os.Stderr, "fill: byte count must be > 0, got "+intString(target)) //nolint:errcheck // exit status carries failure
		return 2
	}
	written, err := fillFile(args[0], target)
	if err != nil {
		msg := "fill: wrote " + intString(written) + " of " + intString(target) + " bytes to " + args[0] + ": " + err.Error()
		fmt.Fprintln(os.Stderr, msg) //nolint:errcheck // exit status carries failure
		return 1
	}
	fmt.Println("fill: wrote " + intString(written) + " bytes to " + args[0])
	return 0
}

// intString renders v in base 10 without importing ze packages, matching the
// standalone containerprobe contract.
func intString(v int64) string {
	var scratch [24]byte
	return string(strconv.AppendInt(scratch[:0], v, 10))
}

// fillFile creates or truncates path and writes target non-zero bytes in
// 64 KiB chunks, followed by Sync and Close. It returns the number of bytes
// successfully written even when an error (such as EDQUOT) interrupts writing.
func fillFile(path string, target int64) (int64, error) {
	if path == "" {
		return 0, errors.New("path is empty")
	}
	if target <= 0 {
		return 0, errors.New("byte count must be > 0")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // cliio:allow containerprobe writes the target path requested by its test caller
	if err != nil {
		return 0, err
	}
	chunk := bytes.Repeat([]byte{fillPattern}, fillChunkSize)
	var written int64
	for written < target {
		remaining := target - written
		toWrite := min(remaining, int64(len(chunk)))
		n, writeErr := file.Write(chunk[:toWrite])
		written += int64(n)
		if writeErr != nil {
			_ = file.Close() //nolint:errcheck,gosec // the write error carries the kernel refusal (for example EDQUOT)
			return written, writeErr
		}
	}
	if err := file.Sync(); err != nil {
		_ = file.Close() //nolint:errcheck,gosec // the sync error is primary
		return written, err
	}
	if err := file.Close(); err != nil {
		return written, err
	}
	return written, nil
}
