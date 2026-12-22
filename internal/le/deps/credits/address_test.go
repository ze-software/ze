package credits

import "testing"

// VALIDATES: a module's address is a page its host serves. A Go module path
// used as a GitHub address stops at the repository, and an address the
// declaration states itself is kept.
// PREVENTS: a dependency link that answers 404 because the module path carries
// a major version or a directory after the repository's name.
func TestAModuleAddressIsItsRepository(t *testing.T) {
	for _, row := range []struct {
		module, source, want string
	}{
		{"github.com/cespare/xxhash/v2", "https://github.com/cespare/xxhash/v2", "https://github.com/cespare/xxhash"},
		{"github.com/charmbracelet/x/term", "https://github.com/charmbracelet/x/term", "https://github.com/charmbracelet/x"},
		{"github.com/google/go-cmp", "https://github.com/google/go-cmp", "https://github.com/google/go-cmp"},
		{"golang.org/x/crypto/x509roots/fallback", "https://golang.org/x/crypto/x509roots/fallback", "https://golang.org/x/crypto/x509roots/fallback"},
		{"filippo.io/mlockexe", "https://pkg.go.dev/filippo.io/mlockexe", "https://pkg.go.dev/filippo.io/mlockexe"},
		{"mvdan.cc/sh/v3", "https://github.com/mvdan/sh", "https://github.com/mvdan/sh"},
	} {
		module := DeclaredModule{Module: row.module, Source: row.source}
		if got := module.Address(); got != row.want {
			t.Errorf("the address of %s is %s, want %s", row.module, got, row.want)
		}
	}
}
