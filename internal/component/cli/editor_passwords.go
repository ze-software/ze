// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- edit-authorized config

package cli

import "github.com/ze-software/ze/internal/component/config"

// SetRunningPasswordSource binds this editor to the daemon configuration it
// edits. A stored peer configuration and an offline editor have no live source.
func (e *Editor) SetRunningPasswordSource(source func() map[string]any) {
	e.runningPasswordSource = source
}

func (e *Editor) runningPasswordTree() map[string]any {
	if e.runningPasswordSource == nil {
		return nil
	}
	return e.runningPasswordSource()
}

// RecoverableTree returns the restorable configuration for an edit-authorized
// operator. The caller owns the authorization check for this configuration.
func (e *Editor) RecoverableTree() (*config.Tree, error) {
	return e.passwords.RecoverableTree(e.tree, e.schema, e.runningPasswordTree())
}

func (e *Editor) applyPasswordHashing(tree *config.Tree) ([]config.HashedPassword, error) {
	return e.passwords.Apply(tree, e.schema, e.runningPasswordTree())
}
