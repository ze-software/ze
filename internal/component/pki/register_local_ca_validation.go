// Design: docs/architecture/pki/pki-store.md -- structural CA source validation.
// Related: local_ca_config.go -- parses the CA source without opening host files.

package pki

import "github.com/ze-software/ze/internal/component/config"

func init() {
	if err := config.RegisterTreeValidator("pki-local-ca", validateLocalCASource); err != nil {
		panic("BUG: local CA source validator registration refused: " + err.Error())
	}
}

func validateLocalCASource(tree *config.Tree) error {
	_, err := ParseLocalCASource(tree)
	return err
}
