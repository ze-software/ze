// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- mask secret leaves on display
// Related: password_hash.go -- CheckBcryptLeaves walk pattern; joinDotPath
// Related: schema.go -- SecretDataPlaceholder, LeafNode.Bcrypt, SensitiveKeys

package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
)

// LeafHoldsSecret reports whether the schema marks this leaf as holding a
// secret. It is the ONE answer to that question. Every display mask and every
// write guard reads it, so the two halves of the placeholder pair cannot
// disagree: a path that renders SecretDataPlaceholder is always paired with a
// path that refuses to store it.
//
// YANG marks a leaf ze:sensitive (a password or a key, $9$-encoded on disk and
// decoded into the tree by the parser) or ze:bcrypt (a one-way hash). Both hold
// a secret. A nil node holds none, because nothing was resolved.
//
// ze:ephemeral is NOT read here. That extension answers "is this value
// persisted", not "is this value a secret". A leaf that holds a cleartext
// secret says so with ze:sensitive, plaintext-password included.
func LeafHoldsSecret(leaf *LeafNode) bool {
	return leaf != nil && (leaf.Sensitive || leaf.Bcrypt)
}

// secretAtPath reports whether the schema marks the leaf named by a path of CLI
// tokens as holding a secret. It is the path-shaped reading of LeafHoldsSecret,
// for the command that holds an operator's path and value and no tree at all.
//
// It FAILS CLOSED on the two answers it cannot give. A nil schema resolves
// nothing, and a path that names no node resolves nothing, so neither can be
// told from a path that resolves to a credential. Editor.DisplayTreeAtPath
// failed OPEN in that same position and published the tree it was asked to
// mask, which is the fourth time this defect class reopened.
//
// A node that is not a LeafNode answers false, and that is the SCHEMA
// answering rather than a failure: ze:sensitive and ze:bcrypt are fields of
// LeafNode, so no other node kind can carry the marking, and maskWalk makes the
// same judgement over a tree. A leaf-list that could hold a secret would need
// the marking on its own node kind first, and this function then has to read
// it.
func secretAtPath(schema *Schema, path []string) bool {
	node := schema.LookupTokenPath(path)
	if node == nil {
		return true
	}
	leaf, isLeaf := node.(*LeafNode)
	if !isLeaf {
		return false
	}
	return LeafHoldsSecret(leaf)
}

// DisplayValueAtPath answers the text a command may echo back for the value the
// operator supplied at path. A secret reads as SecretDataPlaceholder.
//
// This is the shape no tree mask fits. MaskSecrets, MaskSecretsInPlace and
// Editor.DisplayTreeAtPath each clean a tree, and an acknowledgement is written
// from the operator's own tokens before any tree is read: `set %s %s` in
// cmdSetImpl, the status line of the SSH CLI's set, the dry-run line, the
// resume offer of the session editor and the answer of its `resume session`.
//
// An empty value stays empty, so an unset leaf echoes no placeholder.
func DisplayValueAtPath(schema *Schema, path []string, value string) string {
	if value == "" || !secretAtPath(schema, path) {
		return value
	}

	return SecretDataPlaceholder
}

// DisplayCommand masks configuration assignments using the same schema as
// DisplayValueAtPath. It recognizes set, config set and ze config set, including
// peer-scoped display forms. The latter two forms may carry a config-file
// argument before the tree path. Unknown paths and unavailable schemas fail closed.
// Only a display copy is changed; execution retains the original arguments.
func DisplayCommand(input string) string {
	return DisplayCommandAtPath(input, nil)
}

// DisplayCommandAtPath masks an editor command at its relative configuration
// address. Leading top/run words reset that address without changing the text
// the operator recalls. Unknown addresses retain DisplayCommand's closed mask.
func DisplayCommandAtPath(input string, contextPath []string) string {
	tokens, ctxPath, hasFile, isSet := parseSetCommandPrefix(input, contextPath)
	if !isSet {
		// Non-set commands never consult the YANG schema; avoid acquiring the
		// global DefaultLoader lock and cloning plugin registrations on every
		// operational RPC dispatched through command accounting.
		return redact.Command(input)
	}
	schema, err := YANGSchema()
	if err != nil {
		// An unavailable schema is deliberately passed to the closed mask;
		// operational commands still use the credential-keyword producer.
		return displaySetCommandWithSchema(input, tokens, ctxPath, hasFile, nil)
	}
	return displaySetCommandWithSchema(input, tokens, ctxPath, hasFile, schema)
}

// DisplayCommandWithSchema uses the owning editor's schema rather than the
// process-wide schema. A nil schema masks configuration assignments closed.
func DisplayCommandWithSchema(input string, contextPath []string, schema *Schema) string {
	tokens, ctxPath, hasFile, isSet := parseSetCommandPrefix(input, contextPath)
	if !isSet {
		return redact.Command(input)
	}
	return displaySetCommandWithSchema(input, tokens, ctxPath, hasFile, schema)
}

func parseSetCommandPrefix(input string, contextPath []string) (*tokenizer, []string, bool, bool) {
	tokens := newTokenizer(input)
	first := tokens.next()
	for strings.EqualFold(first.value, "top") || strings.EqualFold(first.value, "run") {
		contextPath = nil
		first = tokens.next()
	}
	if strings.EqualFold(first.value, "peer") {
		first = tokens.next()
		// Typed accounting omits the selector value; command transcripts retain
		// it. Neither form may hide an assignment from schema-based masking.
		switch strings.ToLower(first.value) {
		case "set", "config", "ze":
		default:
			first = tokens.next()
		}
	}
	if strings.EqualFold(first.value, "ze") {
		first = tokens.next()
	}
	hasFile := false
	if strings.EqualFold(first.value, "config") {
		hasFile = true
		contextPath = nil
		first = tokens.next()
	}
	if !strings.EqualFold(first.value, "set") {
		return nil, nil, false, false
	}
	return tokens, contextPath, hasFile, true
}

func displaySetCommandWithSchema(input string, tokens *tokenizer, contextPath []string, hasFile bool, schema *Schema) string {
	prefix := tokens.pos
	if schema == nil {
		return input[:prefix] + " " + redact.Placeholder
	}
	path := slices.Clone(contextPath)
	// Every iteration consumes a token from input. Stop before reading a
	// secret's value: quoted or malformed values are masked in their entirety.
	for {
		token := tokens.next()
		if token.kind != tokenWord && token.kind != tokenString {
			return input[:prefix] + " " + redact.Placeholder
		}
		path = append(path, token.value)
		node := schema.LookupTokenPath(path)
		if node == nil && hasFile && len(path) > 1 {
			node = schema.LookupTokenPath(path[1:])
		}
		leaf, ok := node.(*LeafNode)
		if !ok {
			continue
		}
		if LeafHoldsSecret(leaf) {
			// RFC 8907 Section 10.5.1: "TACACS+ servers and clients MUST
			// treat shared secrets as sensitive data to be managed securely,
			// as would be expected for other sensitive data such as identity
			// credential information."
			return input[:tokens.pos] + " " + redact.Placeholder
		}
		return redact.Command(input)
	}
}

// DisplayMessageAtPath answers the refusal text a command may publish about the
// value it rejected at path. It is DisplayValueAtPath for the other shape a
// value reaches a terminal in: inside a sentence.
//
// A refusal names what it refused. A type refusal (ValidateValue writes
// `invalid uint16: %q`) carries the credential the operator just typed; the
// schema's value refusal masks its own value where it is built.
func DisplayMessageAtPath(schema *Schema, path []string, message, value string) string {
	if !secretAtPath(schema, path) {
		return message
	}

	return MaskSecretInMessage(message, value)
}

// MaskSecretInMessage removes value from message, wherever the message wrote
// it. The caller has already decided that value is a secret.
//
// Replacement rather than truncation keeps the rest of the sentence, so the
// operator still reads which rule the value broke.
func MaskSecretInMessage(message, value string) string {
	if value == "" {
		return message
	}

	masked := strings.ReplaceAll(message, value, SecretDataPlaceholder)

	// A message built with %q carries the ESCAPED value, so a secret holding a
	// quote, a backslash or a control character survives the replacement above:
	// `pa"ss` is written `"pa\"ss"` and the raw text appears nowhere in it.
	// strconv.Quote produces exactly what %q wrote, and the outer quotes belong
	// to the message rather than to the value, so only what sits between them is
	// replaced. A guard that covers the easy values and not the awkward ones
	// publishes the credential precisely when it is least guessable.
	if quoted := strconv.Quote(value); len(quoted) > 2 {
		masked = strings.ReplaceAll(masked, quoted[1:len(quoted)-1], SecretDataPlaceholder)
	}

	return masked
}

// SecretKeys answers the NAME of every leaf the schema marks as holding a
// secret. It reads LeafHoldsSecret, so it names what MaskSecrets hides.
//
// A caller that masks a TREE walks the schema beside it and needs no name set.
// This is for map-shaped data whose paths no longer address a schema node:
// ResolveBGPTree flattens group and peer inheritance, so `peer/edge1/...` in the
// resolved map has no node at that path. `ze config diff` and `ze config dump`
// both read a name there.
//
// Nil-safe: returns an empty set when schema is nil.
func SecretKeys(schema *Schema) map[string]bool {
	keys := make(map[string]bool)
	if schema == nil {
		return keys
	}
	collectLeafNames(schema.root, LeafHoldsSecret, keys)
	return keys
}

// leafIsBcrypt reports whether the leaf holds a one-way hash. It is the narrow
// predicate MaskBcrypt keeps, and the comment on that function says why.
func leafIsBcrypt(leaf *LeafNode) bool {
	return leaf != nil && leaf.Bcrypt
}

// MaskBcrypt returns a deep clone of tree in which every ze:bcrypt leaf holding
// a non-empty value is replaced with SecretDataPlaceholder. The input tree is
// never modified, so the caller's live/committed tree keeps the real hash.
//
// It masks the bcrypt half alone, and MaskSecrets is what a display path
// usually wants. A bcrypt hash has no other display form: $9$ is reversible
// and the parser refuses it on a bcrypt leaf. A ze:sensitive value does have
// one, and `ze config dump` writes it as $9$ so the dump reloads. That dump
// calls this function first, so widening it here would replace an encoded
// secret with the placeholder and break the round trip.
//
// The persistence serializers must run against the original unmasked tree, so
// the on-disk config keeps the real hash.
//
// Nil-safe: returns tree unchanged when tree or schema is nil.
func MaskBcrypt(tree *Tree, schema *Schema) *Tree {
	return maskClone(tree, schema, leafIsBcrypt)
}

// MaskSecretsInPlace is MaskSecrets over a tree the caller already owns, with no
// second clone. Use it only when that tree is private and feeds a display
// serializer. A caller holding the live or committed tree must use MaskSecrets,
// so the stored value survives.
//
// It reads the same predicate as MaskSecrets. A narrower in-place mask beside a
// wider cloning one is two answers to one question, and the display path that
// picks the narrower one publishes what its sibling hides.
//
// Nil-safe: does nothing when tree or schema is nil.
func MaskSecretsInPlace(tree *Tree, schema *Schema) {
	if tree == nil || schema == nil {
		return
	}
	maskWalk(tree, schema.root, LeafHoldsSecret)
}

// MaskSecrets returns a deep clone of tree in which every secret leaf holding a
// non-empty value reads as SecretDataPlaceholder. The input tree is never
// modified, so the caller's working tree keeps the real value. A pending
// plaintext bcrypt input displays under its canonical credential name.
//
// Use it on any path that renders a whole tree or serializes one for display.
// An empty value stays empty, so an unset secret renders no placeholder and the
// field reads as unconfigured.
//
// Nil-safe: returns tree unchanged when tree or schema is nil.
func MaskSecrets(tree *Tree, schema *Schema) *Tree {
	return maskClone(tree, schema, LeafHoldsSecret)
}

func maskClone(tree *Tree, schema *Schema, holdsSecret func(*LeafNode) bool) *Tree {
	if tree == nil || schema == nil {
		return tree
	}
	clone := tree.Clone()
	maskWalk(clone, schema.root, holdsSecret)
	return clone
}

// bcryptDisplayPair identifies the two schema leaves that display as one credential.
func bcryptDisplayPair(parent ChildProvider, name string, leaf *LeafNode) (canonical, input string) {
	if leaf.Ephemeral {
		target, prefixed := strings.CutPrefix(name, plaintextPrefix)
		if prefixed {
			if hash, ok := parent.Get(target).(*LeafNode); ok && hash.Bcrypt {
				return target, name
			}
		}
	}
	if leaf.Bcrypt {
		sibling := plaintextPrefix + name
		if plain, ok := parent.Get(sibling).(*LeafNode); ok && plain.Ephemeral {
			return name, sibling
		}
	}
	return name, ""
}

// maskWalk replaces the value of every leaf holdsSecret accepts. It descends
// each node kind that can carry an addressable leaf value: a container, a flex
// node, a list and an inline list. A kind missing from that set leaves the
// secrets under it in the clear, which is what the ze:bcrypt walk did to a flex
// node before this function was one walk.
func maskWalk(tree *Tree, node Node, holdsSecret func(*LeafNode) bool) {
	cp, ok := node.(ChildProvider)
	if !ok {
		return
	}
	for _, childName := range cp.Children() {
		child := cp.Get(childName)
		if leaf, ok := child.(*LeafNode); ok {
			if !holdsSecret(leaf) {
				continue
			}
			if leaf.Ephemeral {
				canonical, input := bcryptDisplayPair(cp, childName, leaf)
				if input != "" {
					source, value := effectiveSecret(tree, canonical, input)
					if value != "" {
						tree.SetLeafInactive(canonical, tree.IsLeafInactive(source))
						tree.Set(canonical, SecretDataPlaceholder)
					}
					tree.removeValue(input)
					continue
				}
			}
			if val, present := tree.Get(childName); present && val != "" {
				tree.Set(childName, SecretDataPlaceholder)
			}
			continue
		}
		switch n := child.(type) {
		case *ContainerNode:
			if sub := tree.GetContainer(childName); sub != nil {
				maskWalk(sub, n, holdsSecret)
			}
		case *FlexNode:
			if sub := tree.GetContainer(childName); sub != nil {
				maskWalk(sub, n, holdsSecret)
			}
		case *ListNode:
			for _, entry := range tree.GetList(childName) {
				maskWalk(entry, n, holdsSecret)
			}
		case *InlineListNode:
			for _, entry := range tree.GetList(childName) {
				maskWalk(entry, n, holdsSecret)
			}
		}
	}
}

// ChangedSecretPaths reports the dotted path of every secret leaf whose value
// differs between base and work, when both sides hold a value. A display path
// uses it to say that a secret changed. It publishes neither side.
//
// A mask gives both sides the same SecretDataPlaceholder, so a diff of two
// masked texts reads as no change at all. That is the hole this closes: the
// operator must learn that the leaf moved, and neither value.
//
// A leaf that holds a value on one side alone is NOT reported. The masked text
// already carries that line as an addition or a removal.
//
// The answer is sorted, because a list projects to a map.
//
// Nil-safe: returns nil when a tree or the schema is nil.
func ChangedSecretPaths(base, work *Tree, schema *Schema) []string {
	if schema == nil {
		return nil
	}
	return changedSecretPaths(base, work, schema.root)
}

// ChangedSecretPathsSubtree is ChangedSecretPaths under one schema node, for a
// caller that already walked to a subtree. The paths it returns are relative to
// node. Serialize and SerializeSubtree are the same pair, for the same reason:
// the schema root is not a Node, so the two cases need two doors.
func ChangedSecretPathsSubtree(base, work *Tree, node Node) []string {
	return changedSecretPaths(base, work, node)
}

func changedSecretPaths(base, work *Tree, node Node) []string {
	if base == nil || work == nil || node == nil {
		return nil
	}
	var changed []string
	changedSecretWalk(base, work, node, "", &changed)
	slices.Sort(changed)
	return changed
}

// changedSecretWalk descends the two trees together and keeps the paths where
// they disagree. It walks the same node kinds as maskWalk, so a secret the mask
// hides cannot fall outside the report that names it.
func changedSecretWalk(base, work *Tree, node Node, prefix string, changed *[]string) {
	cp, ok := node.(ChildProvider)
	if !ok {
		return
	}
	for _, childName := range cp.Children() {
		child := cp.Get(childName)
		path := joinDotPath(prefix, childName)
		if leaf, ok := child.(*LeafNode); ok {
			if !LeafHoldsSecret(leaf) {
				continue
			}
			canonical, input := bcryptDisplayPair(cp, childName, leaf)
			if canonical != childName {
				continue
			}
			baseKey, baseValue := effectiveSecret(base, canonical, input)
			workKey, workValue := effectiveSecret(work, canonical, input)
			if baseValue != "" && workValue != "" && (baseKey != workKey || baseValue != workValue) {
				*changed = append(*changed, path)
			}
			continue
		}
		switch child.(type) {
		case *ContainerNode, *FlexNode:
			baseSub, workSub := base.GetContainer(childName), work.GetContainer(childName)
			if baseSub != nil && workSub != nil {
				changedSecretWalk(baseSub, workSub, child, path, changed)
			}
		case *ListNode, *InlineListNode:
			workEntries := work.GetList(childName)
			for key, baseEntry := range base.GetList(childName) {
				if workEntry := workEntries[key]; workEntry != nil {
					changedSecretWalk(baseEntry, workEntry, child, joinDotPath(path, key), changed)
				}
			}
		}
	}
}

// An active plaintext replacement takes precedence over a hash. A deactivated
// input can supply the displayed value only if there is no active hash.
func effectiveSecret(tree *Tree, canonical, input string) (key, value string) {
	hash, _ := tree.Get(canonical)
	if input != "" {
		pending, _ := tree.Get(input)
		if pending != "" && (hash == "" || tree.IsLeafInactive(canonical) || !tree.IsLeafInactive(input)) {
			return input, pending
		}
	}
	return canonical, hash
}

// RejectMaskedSecretLeaves returns an error if any secret leaf in tree holds
// exactly SecretDataPlaceholder or redact.Placeholder, the values tree and
// command display masks emit. It is a
// fail-closed guard for the commit, load and upload/validate entry points: a
// masked `show config` (or a `ze config dump --strip` artifact) pasted back into
// a commit would otherwise clobber the stored secret with the placeholder.
// Rejecting (rather than silently resolving the placeholder to the committed
// value) keeps the behavior explicit and the error recoverable via the
// edit-authorized raw download or plaintext-<name>.
//
// It reads LeafHoldsSecret, so it refuses the placeholder wherever a display
// path can emit one. The read half and the write half MUST answer one
// predicate: a guard narrower than the mask beside it turns the mask into a way
// to destroy what it protects.
//
// Nil-safe: returns nil when tree or schema is nil.
func RejectMaskedSecretLeaves(tree *Tree, schema *Schema) error {
	if tree == nil || schema == nil {
		return nil
	}
	var masked []string
	rejectMaskedSecretWalk(tree, schema.root, "", &masked)
	if len(masked) == 0 {
		return nil
	}
	return opererr.New(
		fmt.Sprintf("config leaf %s holds a display placeholder (%q or %q).",
			strings.Join(masked, ", "), SecretDataPlaceholder, redact.Placeholder),
		"The value was masked for display and cannot be used. Restore the real value from the edit-authorized raw config download. For a login password, use plaintext-password or 'ze passwd'.",
		"set <secret-leaf-path> <real-value>",
	)
}

func rejectMaskedSecretWalk(tree *Tree, node Node, prefix string, masked *[]string) {
	cp, ok := node.(ChildProvider)
	if !ok {
		return
	}
	for _, childName := range cp.Children() {
		child := cp.Get(childName)
		path := joinDotPath(prefix, childName)
		if leaf, ok := child.(*LeafNode); ok {
			if !LeafHoldsSecret(leaf) {
				continue
			}
			val, present := tree.Get(childName)
			if !present {
				continue
			}
			switch val {
			case SecretDataPlaceholder, redact.Placeholder:
				*masked = append(*masked, path)
			}
			continue
		}
		switch n := child.(type) {
		case *ContainerNode:
			if sub := tree.GetContainer(childName); sub != nil {
				rejectMaskedSecretWalk(sub, n, path, masked)
			}
		case *FlexNode:
			if sub := tree.GetContainer(childName); sub != nil {
				rejectMaskedSecretWalk(sub, n, path, masked)
			}
		case *ListNode:
			for key, entry := range tree.GetList(childName) {
				rejectMaskedSecretWalk(entry, n, joinDotPath(path, key), masked)
			}
		case *InlineListNode:
			for key, entry := range tree.GetList(childName) {
				rejectMaskedSecretWalk(entry, n, joinDotPath(path, key), masked)
			}
		}
	}
}
