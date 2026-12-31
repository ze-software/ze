// Design: docs/architecture/core-design.md -- the library that names the files of a program started from memory.
package memlib

import _ "embed"

//go:embed memlib-arm64.so
var library string
