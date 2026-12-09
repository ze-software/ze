// Design: docs/architecture/config/syntax.md -- password hashing on commit
// Related: schema.go -- LeafNode.Bcrypt flag
// Related: parser.go -- parseLeaf skips $9$ decode for Bcrypt leaves

package config

import (
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/core/passhash"
	"github.com/ze-software/ze/internal/core/redact"
)

// IsBcryptHash reports whether s is a syntactically valid bcrypt hash, the one
// format Ze writes. The validator's warning walk asks the wider passhash.Check,
// which also accepts a SHA-crypt hash Ze only reads.
// It delegates to redact.IsBcryptHash so the bcrypt-shape regex has a single
// home shared with the log-redaction path.
func IsBcryptHash(s string) bool {
	return redact.IsBcryptHash(s)
}

// CheckBcryptLeaves walks the tree and returns a warning string for each
// ze:bcrypt leaf whose value is non-empty and not a stored password hash every
// consumer of the leaf can verify (passhash.Check): bcrypt, or a SHA-crypt hash
// ($5$, $6$) kept from an account migrated from another system.
// Path is dot-separated (e.g., "system.authentication.user.alice.password").
// Empty-value leaves are skipped (a missing password is a separate concern).
func CheckBcryptLeaves(tree *Tree, schema *Schema) []string {
	if tree == nil || schema == nil {
		return nil
	}
	var warnings []string
	checkBcryptLeavesWalk(tree, schema.root, "", &warnings)
	return warnings
}

func checkBcryptLeavesWalk(tree *Tree, node Node, prefix string, warnings *[]string) {
	cp, ok := node.(ChildProvider)
	if !ok {
		return
	}
	for _, childName := range cp.Children() {
		child := cp.Get(childName)
		path := joinDotPath(prefix, childName)
		if leaf, ok := child.(*LeafNode); ok && leaf.Bcrypt {
			if val, present := tree.Get(childName); present && val != "" && passhash.Check(val) != nil {
				*warnings = append(*warnings,
					path+": not a valid bcrypt hash or SHA-crypt hash ($5$, $6$); use plaintext-"+childName+" or 'ze passwd' to set")
			}
			continue
		}
		switch child.(type) {
		case *ContainerNode, *FlexNode:
			if sub := tree.GetContainer(childName); sub != nil {
				checkBcryptLeavesWalk(sub, child, path, warnings)
			}
		case *ListNode, *InlineListNode:
			for key, entry := range tree.GetList(childName) {
				checkBcryptLeavesWalk(entry, child, joinDotPath(path, key), warnings)
			}
		}
	}
}

func joinDotPath(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

// plaintextPrefix is the name prefix for the ephemeral write-only companion
// leaf of a ze:bcrypt canonical leaf. The Junos convention uses hyphenated
// names like "plain-text-password"; ze uses "plaintext-<canonical>" so the
// canonical leaf name (e.g., "password") determines the companion.
const plaintextPrefix = "plaintext-"

// ApplyPasswordHashing walks the tree and, for every schema leaf marked
// ze:bcrypt (LeafNode.Bcrypt), bcrypt-hashes the value of the sibling
// "plaintext-<name>" leaf into the canonical leaf.
//
// It never reads the canonical leaf, so a hash written there directly, bcrypt
// or SHA-crypt, is stored as given and never hashed again.
//
// The plaintext sibling is removed on every path that returns without an error,
// whether or not it was hashed. An EMPTY sibling hashes nothing and is still
// deleted, because the leaf is ze:ephemeral: it must reach neither a running tree
// nor a serialized file. An ABSENT sibling is the no-op, and it is what makes the
// call idempotent: an already-hashed canonical leaf is left untouched. A sibling
// over bcrypt's 72-byte limit is the exception and survives, because that path
// returns an error and every caller aborts on it.
//
// It returns one HashedPassword for every canonical leaf it HASHED, and nil
// when it hashed nothing. Order follows the schema walk, except across the
// entries of one list, which come from a Go map and are unordered. Every caller
// reads it. LoadConfig writes no file itself, so it must warn that the plaintext
// is still where the operator put it, and it can only know that from this walk.
// Every caller must also surface the advisory Weakness of each entry, because
// this walk is where the plaintext is last in hand. Making the walk report what
// it did is what keeps a second walk (and a second spelling of the plaintext-
// prefix rule) out of the tree.
//
// Invoke this before persisting the tree (editor commit, cmd_set, cmd_import),
// and on the load path before anything reads a credential.
func ApplyPasswordHashing(tree *Tree, schema *Schema) ([]HashedPassword, error) {
	return applyPasswordHashing(tree, schema, generatePasswordHash)
}

func generatePasswordHash(_ []string, plaintext string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plaintext), bcrypt.DefaultCost)
	return string(hash), err
}

func runningVerifier(running map[string]any, path []string) string {
	var node any = running
	for _, part := range path {
		children, _ := node.(map[string]any)
		node = children[part]
	}
	value, _ := node.(string)
	return value
}

func reusePasswordHash(active string, path []string, plaintext string) (string, error) {
	if active != "" && passhash.Verify(active, plaintext) {
		return active, nil
	}
	return generatePasswordHash(path, plaintext)
}

type passwordHasher func(path []string, plaintext string) (string, error)

func applyPasswordHashing(tree *Tree, schema *Schema, hash passwordHasher) ([]HashedPassword, error) {
	if tree == nil || schema == nil {
		return nil, nil
	}
	var hashed []HashedPassword
	if err := walkHashNodes(tree, schema.root, nil, hash, &hashed); err != nil {
		return nil, err
	}
	return hashed, nil
}

// HashedPassword records one canonical ze:bcrypt leaf that ApplyPasswordHashing
// hashed, and what the policy in password_strength.go thought of the plaintext
// it hashed.
//
// Weakness is ADVISORY. It is empty when the plaintext met the policy, it never
// carries any part of the plaintext, and a caller that finds it non-empty warns
// and continues: the password is already hashed and set by the time the caller
// sees this value, and refusing it here would reject a config that ze accepted
// yesterday.
type HashedPassword struct {
	// Path is the dot-path of the canonical leaf, for example
	// "system.authentication.user.alice.password".
	Path string
	// Weakness is the reason the plaintext was weak, or "" when it was not.
	Weakness string
}

// PasswordWeaknessWarnings renders one operator-facing warning line for each
// weak password in hashed, and returns nil when every password met the policy.
// It is the single home for the wording, so the CLI status line, the daemon log
// and `ze config set` on stderr all say the same thing.
func PasswordWeaknessWarnings(hashed []HashedPassword) []string {
	var warnings []string
	for _, h := range hashed {
		if h.Weakness == "" {
			continue
		}
		warnings = append(warnings, h.Path+": weak password ("+h.Weakness+")")
	}
	return warnings
}

// walkHashNodes recursively applies the bcrypt transform at the current
// tree/schema level and descends into every child-bearing node. prefix is the
// dot-path of the current level, and every canonical leaf hashed is appended to
// hashed.
func walkHashNodes(tree *Tree, node Node, prefix []string, hash passwordHasher, hashed *[]HashedPassword) error {
	cp, ok := node.(ChildProvider)
	if !ok {
		return nil
	}
	for _, childName := range cp.Children() {
		child := cp.Get(childName)
		// A fresh slice per child: appending to prefix would let siblings and
		// their descendants share, and overwrite, one backing array.
		path := make([]string, len(prefix)+1)
		copy(path, prefix)
		path[len(prefix)] = childName
		if leaf, ok := child.(*LeafNode); ok && leaf.Bcrypt {
			weakness, did, err := hashPlaintextSibling(tree, childName, path, hash)
			if err != nil {
				return err
			}
			if did {
				*hashed = append(*hashed, HashedPassword{
					Path:     strings.Join(path, "."),
					Weakness: weakness,
				})
			}
			continue
		}
		if err := descend(tree, childName, child, path, hash, hashed); err != nil {
			return err
		}
	}
	return nil
}

// descend follows the same child storage as the display and validation walks.
func descend(tree *Tree, name string, node Node, path []string, hash passwordHasher, hashed *[]HashedPassword) error {
	switch node.(type) {
	case *ContainerNode, *FlexNode:
		if sub := tree.GetContainer(name); sub != nil {
			return walkHashNodes(sub, node, path, hash, hashed)
		}
	case *ListNode, *InlineListNode:
		for key, entry := range tree.GetList(name) {
			if err := walkHashNodes(entry, node, append(path, key), hash, hashed); err != nil {
				return err
			}
		}
	}
	return nil
}

// hashPlaintextSibling hashes the plaintext-<canonical> leaf into <canonical>
// and deletes the plaintext sibling. An ABSENT sibling is the no-op. An EMPTY
// one hashes nothing and is deleted anyway, because the leaf is ze:ephemeral.
// The bool reports whether a hash was written, so the empty case returns false.
// The string is the ADVISORY weakness reason for the plaintext it hashed, empty
// when the plaintext met the policy, and it never blocks the hash: the password
// is set either way and the caller only warns.
// Returns an error if the plaintext exceeds bcrypt's 72-byte limit (vendored
// bcrypt rejects with ErrPasswordTooLong) so the commit fails fast instead of
// silently storing a hash that only validates a prefix of the user's input.
// The caller surfaces this as a commit failure with a clear message.
func hashPlaintextSibling(tree *Tree, canonical string, path []string, prepare passwordHasher) (string, bool, error) {
	plaintextKey := plaintextPrefix + canonical
	plaintext, ok := tree.Get(plaintextKey)
	if !ok {
		return "", false, nil
	}
	// An empty plaintext leaf is not a password, so there is nothing to hash and
	// nothing to warn about. It is still an EPHEMERAL leaf, so it is dropped
	// rather than carried into the running tree: the leaf exists to be consumed
	// here, and `show config` must never display it. The canonical leaf keeps
	// whatever it held, which for an unset password is empty, and CheckPassword
	// (internal/component/authz/auth.go) refuses an empty hash.
	if plaintext == "" {
		tree.removeValue(plaintextKey)
		return "", false, nil
	}
	// The strength check runs on the plaintext, before hashing, because this is
	// the last point at which it exists. It is advisory: the reason is carried
	// out to the caller and the hash proceeds whatever it says.
	if len(plaintext) > 72 {
		return "", false, fmt.Errorf("%s: password too long (%d bytes; bcrypt limit is 72)", canonical, len(plaintext))
	}
	if source, _ := effectiveSecret(tree, canonical, plaintextKey); source == canonical {
		tree.removeValue(plaintextKey)
		return "", false, nil
	}
	weakness := PasswordWeakness(plaintext)
	hash, err := prepare(path, plaintext)
	if err != nil {
		return "", false, fmt.Errorf("bcrypt %s: %w", canonical, err)
	}
	tree.SetLeafInactive(canonical, tree.IsLeafInactive(plaintextKey))
	tree.Set(canonical, hash)
	tree.removeValue(plaintextKey)
	return weakness, true, nil
}
