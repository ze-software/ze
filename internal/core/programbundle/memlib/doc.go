// Design: docs/architecture/core-design.md -- the library that names the files of a program started from memory.
//
// Package memlib holds the interception library, ready built for Linux on amd64
// and arm64. A program that Ze starts from memory loads it first, and it answers
// the program's file calls about names under /ze-memory (memlib.c says how).
//
// The library is embedded in every binary that imports this package, so only a
// build that carries such a program may import it. The package names no program.
//
// `./le build memory-library update` builds the two files and memlib.json, their
// record, from memlib.c and memlib.ld. `./le build memory-library check` builds
// them again and compares the bytes.
package memlib
