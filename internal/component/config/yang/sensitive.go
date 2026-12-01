// Design: docs/architecture/config/yang-config-design.md -- ze: extensions
// Related: refusal.go -- a refusal of a secret leaf shows SecretValuePlaceholder

package yang

import "github.com/ze-software/ze/internal/component/config/yang/model"

// SecretValuePlaceholder is what every surface prints in place of a secret
// value, including validation refusals and the editor display.
const SecretValuePlaceholder = "/* SECRET-DATA */" //nolint:gosec // not a credential

// HasSensitiveExtension reports whether the node masks its value for display.
func HasSensitiveExtension(node *model.Node) bool {
	return hasZeExtension(node, "sensitive")
}

// HasBcryptExtension reports whether the node holds a one-way hash, or the
// plaintext the commit hashes.
func HasBcryptExtension(node *model.Node) bool {
	return hasZeExtension(node, "bcrypt")
}

// EntryHoldsSecret reports whether a refusal must mask the node's value.
func EntryHoldsSecret(node *model.Node) bool {
	return HasSensitiveExtension(node) || HasBcryptExtension(node)
}

func hasZeExtension(node *model.Node, name string) bool {
	if node == nil {
		return false
	}
	for _, extension := range node.Extensions {
		if MatchesExtension(extension, name) {
			return true
		}
	}
	return false
}
