// Design: docs/architecture/module-tiers.md -- test-only helper packages
// Related: ../tier/testonly.go -- the import gate that refuses a shipped importer
// Related: ../../doc/wiring/wiring.go -- the wiring check that exempts their exports
// Related: ../../repo/wiring.go -- the check for cross-package callers
//
// Package testonly declares the helper packages only tests may import. It is
// a leaf, so every check that honors the declaration reads this one list.
package testonly

// Packages are module-relative helpers reserved for tests and development
// tooling. They may import testing and manage containers, guest fixtures, test
// processes, TLS servers or the engine side of a plugin connection.
// A _test.go file imports them, and so may tooling under internal/le; a
// shipped file elsewhere never does.
var Packages = [...]string{
	"internal/component/command/commandtest",
	"internal/core/authlimit/authlimittest",
	"internal/core/certpath/certpathtest",
	"internal/core/instancekey/keytest",
	"internal/le/interoplab/labtest",
	"internal/test/ext4fixture",
	"internal/test/gptfixture",
	"internal/test/pluginengine",
	"internal/test/testcond",
	"internal/test/vrftest",
}

// Owner answers the declared test-only package that rel, a module-relative
// package or file path, names or lies under, and false when it is none.
func Owner(rel string) (string, bool) {
	for _, helper := range Packages {
		if under(rel, helper) {
			return helper, true
		}
	}
	return "", false
}

// under reports whether rel names dir or a descendant. It slices rather than
// concatenating dir+"/", so a query allocates nothing
// (`ai/rules/performance.md`).
func under(rel, dir string) bool {
	if rel == dir {
		return true
	}
	return len(rel) > len(dir) && rel[:len(dir)] == dir && rel[len(dir)] == '/'
}
