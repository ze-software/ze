// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- edit-authorized config
// Related: password_hash.go -- the same plaintext transform feeds commits and restores

package config

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"strconv"
	"strings"
	"sync"
)

// EditorPasswords belongs to one editor of one configuration. Only the current
// pending inputs have entries. A keyed tag recognizes repeat renders without
// retaining cleartext or repeating bcrypt work. Its zero value is ready to use.
type EditorPasswords struct {
	mu      sync.Mutex
	tagKey  []byte
	pending map[string]preparedPassword
}

type preparedPassword struct {
	tag      [sha256.Size]byte
	running  string
	verifier string
}

// RecoverableTree produces the credential-bearing view for an edit-authorized
// caller. The source tree retains its semantic values for editing and commit.
func (e *EditorPasswords) RecoverableTree(tree *Tree, schema *Schema, running map[string]any) (*Tree, error) {
	if tree == nil {
		return nil, errors.New("the editable configuration is unavailable")
	}
	if schema == nil {
		return nil, errors.New("the configuration schema is unavailable")
	}
	if err := RejectMaskedSecretLeaves(tree, schema); err != nil {
		return nil, err
	}
	printed := tree.Clone()
	if _, err := e.Apply(printed, schema, running); err != nil {
		return nil, err
	}
	if warnings := CheckBcryptLeaves(printed, schema); len(warnings) > 0 {
		return nil, errors.New(strings.Join(warnings, "\n"))
	}
	if err := encodeSecretLeaves(tree, printed, schema.root); err != nil {
		return nil, err
	}
	return printed, nil
}

// Apply chooses the verifier once per pending credential. When running holds a
// verifier at the same full path it is preferred if it verifies the input.
func (e *EditorPasswords) Apply(tree *Tree, schema *Schema, running map[string]any) ([]HashedPassword, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	next := make(map[string]preparedPassword)
	prepare := func(path []string, plaintext string) (string, error) {
		if e.tagKey == nil {
			key := make([]byte, sha256.Size)
			if _, err := rand.Read(key); err != nil {
				return "", err
			}
			e.tagKey = key
		}
		mac := hmac.New(sha256.New, e.tagKey)
		_, _ = mac.Write([]byte(plaintext)) // hash.Hash.Write never returns an error.
		tag := [sha256.Size]byte(mac.Sum(nil))

		var pathKey []byte
		for _, part := range path {
			pathKey = strconv.AppendQuote(pathKey, part)
		}
		key := string(pathKey)
		active := runningVerifier(running, path)
		previous, exists := e.pending[key]
		if exists && previous.tag == tag && (previous.running == active || previous.verifier != previous.running) {
			next[key] = previous
			return previous.verifier, nil
		}
		verifier, err := reusePasswordHash(active, path, plaintext)
		if err != nil {
			return "", err
		}
		next[key] = preparedPassword{tag: tag, running: active, verifier: verifier}
		return verifier, nil
	}
	hashed, err := applyPasswordHashing(tree, schema, prepare)
	if err == nil {
		e.pending = next
	}
	return hashed, err
}
