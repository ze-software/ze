//go:build linux && (amd64 || arm64)

// Design: docs/architecture/core-design.md -- the library that names the files of a program started from memory.
package memlib

// Library answers the bytes of the library for the architecture of this build,
// in a copy that the caller owns.
func Library() []byte { return []byte(library) }
