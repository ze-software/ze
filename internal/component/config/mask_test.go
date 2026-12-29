package config

import (
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
)

const validBcryptHash = "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ01234"

// maskTestSchema has, under system.authentication.user{name}, a ze:bcrypt
// "password", a ze:sensitive "api-secret", and a plain "shell" leaf.
func maskTestSchema() *Schema {
	schema := NewSchema()

	pw := Leaf(TypeString)
	pw.Bcrypt = true
	secret := Leaf(TypeString)
	secret.Sensitive = true
	plain := Leaf(TypeString)

	users := List(TypeString,
		Field("password", pw),
		Field("api-secret", secret),
		Field("shell", plain),
	)
	users.KeyName = "name"

	auth := Container(Field("user", users))
	sys := Container(Field("authentication", auth))
	schema.Define("system", sys)
	return schema
}

func maskTreeWithUser(t *testing.T, password string) *Tree {
	t.Helper()
	tree := NewTree()
	auth := tree.GetOrCreateContainer("system").GetOrCreateContainer("authentication")
	entry := NewTree()
	if password != "" {
		entry.Set("password", password)
	}
	entry.Set("api-secret", "topsecret")
	entry.Set("shell", "/bin/sh")
	auth.AddListEntry("user", "alice", entry)
	return tree
}

func aliceOf(tree *Tree) *Tree {
	return tree.GetContainer("system").GetContainer("authentication").GetList("user")["alice"]
}

// VALIDATES: AC-5 — MaskBcrypt replaces bcrypt leaf values with the placeholder,
// leaves sensitive/plain leaves untouched, and does not mutate the input tree.
func TestMaskBcryptLeavesForDisplay(t *testing.T) {
	schema := maskTestSchema()
	tree := maskTreeWithUser(t, validBcryptHash)

	masked := MaskBcrypt(tree, schema, DisplayEncode)

	// Masked clone: bcrypt leaf hidden.
	mAlice := aliceOf(masked)
	require.NotNil(t, mAlice)
	got, _ := mAlice.Get("password")
	assert.Equal(t, SecretDataPlaceholder, got, "bcrypt leaf must be masked")
	// Non-bcrypt leaves untouched by MaskBcrypt.
	secret, _ := mAlice.Get("api-secret")
	assert.Equal(t, "topsecret", secret, "sensitive leaf must not be touched by the bcrypt mask")
	shell, _ := mAlice.Get("shell")
	assert.Equal(t, "/bin/sh", shell, "plain leaf must not be touched")

	// Original tree unmodified (clone semantics).
	oAlice := aliceOf(tree)
	orig, _ := oAlice.Get("password")
	assert.Equal(t, validBcryptHash, orig, "MaskBcrypt must not mutate the input tree")
}

// VALIDATES: an empty bcrypt leaf is not turned into the placeholder.
func TestMaskBcryptSkipsEmpty(t *testing.T) {
	schema := maskTestSchema()
	tree := maskTreeWithUser(t, "") // no password set

	masked := MaskBcrypt(tree, schema, DisplayEncode)
	_, present := aliceOf(masked).Get("password")
	assert.False(t, present, "empty/absent bcrypt leaf must stay absent, not become the placeholder")
}

// VALIDATES: nil-safety.
func TestMaskBcryptNilInputs(t *testing.T) {
	assert.Nil(t, MaskBcrypt(nil, nil, DisplayEncode))
	tree := NewTree()
	assert.Same(t, tree, MaskBcrypt(tree, nil, DisplayEncode), "nil schema returns the tree unchanged")
}

// VALIDATES: MaskSecretsInPlace masks every secret leaf of a tree the caller
// already owns, and answers on the same predicate as MaskSecrets.
// PREVENTS: the in-place mask drifting narrower than the cloning one. The two
// used to answer different questions, so `show | display active` published a
// ze:sensitive value that plain `show` masked.
func TestMaskSecretsInPlaceMasksTheSameLeaves(t *testing.T) {
	schema := maskTestSchema()
	tree := maskTreeWithUser(t, validBcryptHash)

	MaskSecretsInPlace(tree, schema)

	alice := aliceOf(tree)
	require.NotNil(t, alice)
	password, _ := alice.Get("password")
	assert.Equal(t, SecretDataPlaceholder, password, "the bcrypt leaf must be masked")
	secret, _ := alice.Get("api-secret")
	assert.Equal(t, SecretDataPlaceholder, secret, "the sensitive leaf must be masked")
	shell, _ := alice.Get("shell")
	assert.Equal(t, "/bin/sh", shell, "a plain leaf must not be touched")

	empty := maskTreeWithUser(t, "")
	MaskSecretsInPlace(empty, schema)
	_, present := aliceOf(empty).Get("password")
	assert.False(t, present, "an absent secret leaf must stay absent, not become the placeholder")

	MaskSecretsInPlace(nil, schema)
	MaskSecretsInPlace(NewTree(), nil)
}

// VALIDATES: AC-8 — the placeholder guard rejects a bcrypt leaf whose value is
// exactly the display placeholder, naming the offending leaf.
func TestRejectMaskedSecretLeaves(t *testing.T) {
	schema := maskTestSchema()

	// A tree carrying the placeholder on the bcrypt leaf is rejected.
	bad := maskTreeWithUser(t, SecretDataPlaceholder)
	err := RejectMaskedSecretLeaves(bad, schema)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "alice")
	assert.Contains(t, err.Error(), "password")
	assert.Contains(t, err.Error(), "plaintext-")

	// A tree with the real hash passes.
	good := maskTreeWithUser(t, validBcryptHash)
	assert.NoError(t, RejectMaskedSecretLeaves(good, schema))

	// Empty / nil are no-ops.
	assert.NoError(t, RejectMaskedSecretLeaves(NewTree(), schema))
	assert.NoError(t, RejectMaskedSecretLeaves(nil, nil))
}

// VALIDATES: MaskSecrets replaces every secret leaf value with the placeholder,
// leaves a plain leaf alone, and does not mutate the input tree.
// PREVENTS: a display path that renders a ze:sensitive value. The only whole-tree
// mask was MaskBcrypt, so the web CLI terminal serialized every ze:sensitive leaf
// in the clear to any authenticated session.
func TestMaskSecretsCoversEverySecretLeaf(t *testing.T) {
	schema := maskTestSchema()
	tree := maskTreeWithUser(t, validBcryptHash)

	masked := aliceOf(MaskSecrets(tree, schema))
	require.NotNil(t, masked)

	hash, _ := masked.Get("password")
	assert.Equal(t, SecretDataPlaceholder, hash, "a ze:bcrypt leaf must be masked")
	secret, _ := masked.Get("api-secret")
	assert.Equal(t, SecretDataPlaceholder, secret, "a ze:sensitive leaf must be masked")
	shell, _ := masked.Get("shell")
	assert.Equal(t, "/bin/sh", shell, "a plain leaf must be rendered")

	original, _ := aliceOf(tree).Get("api-secret")
	assert.Equal(t, "topsecret", original, "MaskSecrets must not mutate the input tree")

	assert.Nil(t, MaskSecrets(nil, nil))
	empty := NewTree()
	assert.Same(t, empty, MaskSecrets(empty, nil), "a nil schema returns the tree unchanged")
}

// VALIDATES: the write guard refuses the placeholder on every leaf the display
// mask can write it to.
// PREVENTS: a dump-then-load round trip storing the placeholder as the secret.
// `ze config dump --strip` writes it for a ze:sensitive leaf, and the guard read
// ze:bcrypt alone, so loading that dump replaced the secret with 17 bytes of C
// comment. The read half and the write half answer one predicate now.
func TestRejectMaskedSecretLeavesCoversTheSameLeavesAsTheMask(t *testing.T) {
	schema := maskTestSchema()

	tree := maskTreeWithUser(t, validBcryptHash)
	aliceOf(tree).Set("api-secret", SecretDataPlaceholder)

	err := RejectMaskedSecretLeaves(tree, schema)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "api-secret", "a masked ze:sensitive leaf must be named")

	aliceOf(tree).Set("api-secret", "topsecret")
	assert.NoError(t, RejectMaskedSecretLeaves(tree, schema))
}

// VALIDATES: ChangedSecretPaths names a secret leaf whose value moved between
// two trees, and names nothing else.
// PREVENTS: a masked compare stating something false. Both sides render the same
// placeholder, so a diff of the two masked texts is empty and the verb answered
// "(no changes)" over a rotated password. The operator must learn that the leaf
// moved, and neither value.
func TestChangedSecretPathsNamesARotatedSecret(t *testing.T) {
	schema := maskTestSchema()
	base := maskTreeWithUser(t, validBcryptHash)
	work := maskTreeWithUser(t, validBcryptHash)
	aliceOf(work).Set("api-secret", "rotated-secret")

	assert.Equal(t, []string{"system.authentication.user.alice.api-secret"},
		ChangedSecretPaths(base, work, schema))

	// The two masked texts are equal, which is the hole this closes.
	assert.Equal(t,
		Serialize(MaskSecrets(base, schema), schema),
		Serialize(MaskSecrets(work, schema), schema),
		"the mask must hide the change, or this test proves nothing")
}

// VALIDATES: ChangedSecretPaths stays silent on what the text diff already shows.
// PREVENTS: a second report of the same change. An added or removed secret line
// is visible in the masked text, because an empty value renders no placeholder.
func TestChangedSecretPathsReportsOnlyWhatTheMaskHides(t *testing.T) {
	schema := maskTestSchema()
	base := maskTreeWithUser(t, validBcryptHash)

	assert.Empty(t, ChangedSecretPaths(base, maskTreeWithUser(t, validBcryptHash), schema),
		"two equal trees hold no changed secret")

	plain := maskTreeWithUser(t, validBcryptHash)
	aliceOf(plain).Set("shell", "/bin/zsh")
	assert.Empty(t, ChangedSecretPaths(base, plain, schema),
		"a plain leaf is the text diff's business")

	unset := maskTreeWithUser(t, "")
	assert.Empty(t, ChangedSecretPaths(unset, base, schema),
		"a secret set on one side alone already reads as an added line")

	assert.Nil(t, ChangedSecretPaths(base, nil, schema))
	assert.Nil(t, ChangedSecretPaths(base, base, nil))
}

// VALIDATES: ChangedSecretPathsSubtree answers paths relative to its node.
// PREVENTS: a compare at a context path reporting a leaf by its root path, or
// reporting a change from outside the section the operator asked about.
func TestChangedSecretPathsSubtreeIsRelativeToItsNode(t *testing.T) {
	schema := maskTestSchema()
	base := maskTreeWithUser(t, validBcryptHash)
	work := maskTreeWithUser(t, validBcryptHash)
	aliceOf(work).Set("password", "$2a$10$0123456789012345678901uvwxyzABCDEFGHIJKLMNOPQRSTUV")

	node := schema.Get("system")
	require.NotNil(t, node)

	assert.Equal(t, []string{"authentication.user.alice.password"},
		ChangedSecretPathsSubtree(base.GetContainer("system"), work.GetContainer("system"), schema, node))
	assert.Nil(t, ChangedSecretPathsSubtree(base, work, schema, nil))
}

func maskPINSchema(inputFirst bool) *Schema {
	schema := NewSchema()
	hash := Leaf(TypeString)
	hash.Bcrypt = true
	input := Leaf(TypeString)
	input.Ephemeral = true
	input.Sensitive = true
	if inputFirst {
		schema.Define("plaintext-pin", input)
		schema.Define("pin", hash)
	} else {
		schema.Define("pin", hash)
		schema.Define("plaintext-pin", input)
	}
	return schema
}

// The candidate keeps the input for commit. Both display walkers show the
// canonical credential, including deactivation, regardless of field order.
func TestMaskSecretsProjectsPendingBcryptInput(t *testing.T) {
	for _, tc := range []struct {
		name       string
		inputFirst bool
		oldHash    string
	}{
		{"input before hash", true, validBcryptHash},
		{"hash before input", false, validBcryptHash},
		{"input alone", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := maskPINSchema(tc.inputFirst)
			candidate := NewTree()
			if tc.inputFirst {
				candidate.Set("plaintext-pin", "typed-pin")
			}
			if tc.oldHash != "" {
				candidate.Set("pin", tc.oldHash)
			}
			candidate.Set("plaintext-pin", "typed-pin")
			candidate.SetLeafInactive("plaintext-pin", true)
			candidate.SetStoredSecret("plaintext-pin", "encoded-input")

			projected := MaskSecrets(candidate, schema)
			inPlace := candidate.Clone()
			MaskSecretsInPlace(inPlace, schema)
			for _, masked := range []*Tree{projected, inPlace} {
				value, present := masked.Get("pin")
				require.True(t, present)
				assert.Equal(t, SecretDataPlaceholder, value)
				assert.Equal(t, tc.oldHash == "", masked.IsLeafInactive("pin"))
				_, present = masked.Get("plaintext-pin")
				assert.False(t, present)
				assert.False(t, masked.IsLeafInactive("plaintext-pin"))
				_, stored := masked.StoredSecret("plaintext-pin")
				assert.False(t, stored)
			}
			for _, source := range []*Tree{candidate, MaskBcrypt(candidate, schema, DisplayEncode)} {
				input, present := source.Get("plaintext-pin")
				require.True(t, present)
				assert.Equal(t, "typed-pin", input)
				assert.True(t, source.IsLeafInactive("plaintext-pin"))
			}
			hash, _ := candidate.Get("pin")
			assert.Equal(t, tc.oldHash, hash)
		})
	}
}

func TestChangedSecretPathsUsesPendingBcryptInput(t *testing.T) {
	schema := maskPINSchema(false)
	base := NewTree()
	base.Set("pin", validBcryptHash)
	base.SetLeafInactive("pin", true)
	work := base.Clone()
	work.Set("plaintext-pin", "replacement")
	assert.Equal(t, []string{"pin"}, ChangedSecretPaths(base, work, schema))
	assert.False(t, MaskSecrets(work, schema).IsLeafInactive("pin"))
	work.SetLeafInactive("plaintext-pin", true)
	assert.True(t, MaskSecrets(work, schema).IsLeafInactive("pin"))
	work.SetLeafInactive("pin", false)
	assert.Empty(t, ChangedSecretPaths(base, work, schema))
	work.SetLeafInactive("plaintext-pin", false)

	base.Set("plaintext-pin", "replacement")
	assert.Empty(t, ChangedSecretPaths(base, work, schema))
	work.Set("plaintext-pin", "another")
	assert.Equal(t, []string{"pin"}, ChangedSecretPaths(base, work, schema))

	empty := NewTree()
	empty.Set("plaintext-pin", "")
	masked := MaskSecrets(empty, schema)
	_, present := masked.Get("pin")
	assert.False(t, present)
	_, present = masked.Get("plaintext-pin")
	assert.False(t, present)
	assert.Empty(t, ChangedSecretPaths(empty, work, schema))
}

// VALIDATES: LeafHoldsSecret reads ze:sensitive and ze:bcrypt, and nothing else.
// PREVENTS: the predicate drifting to ze:ephemeral, which answers whether a value
// is persisted. A non-secret ephemeral leaf would then render the placeholder,
// and its paired write guard would drop what the operator typed there.
func TestLeafHoldsSecretReadsTheTwoSecretExtensions(t *testing.T) {
	sensitive := Leaf(TypeString)
	sensitive.Sensitive = true
	bcrypt := Leaf(TypeString)
	bcrypt.Bcrypt = true
	ephemeral := Leaf(TypeString)
	ephemeral.Ephemeral = true

	assert.True(t, LeafHoldsSecret(sensitive))
	assert.True(t, LeafHoldsSecret(bcrypt))
	assert.False(t, LeafHoldsSecret(ephemeral), "ze:ephemeral says nothing about secrecy")
	assert.False(t, LeafHoldsSecret(Leaf(TypeString)))
	assert.False(t, LeafHoldsSecret(nil), "an unresolved node holds no secret")
}

// VALIDATES: AC-8 of spec-config-set-never-echoes-a-secret. DisplayValueAtPath
// answers the placeholder when it cannot tell whether the path names a secret:
// a nil schema, an empty path, or a token path the schema does not resolve.
// The method drives the function itself, because TestDisplayTreeAtPathFailsClosed
// covers only the tree-shaped sibling.
// PREVENTS: the acknowledgement mask failing open, the way
// Editor.DisplayTreeAtPath once did, and echoing the operator's raw value when
// the schema is absent. The opposite polarity rows (a resolved plain leaf
// echoes, an empty value stays empty) stop a mask that hides everything from
// satisfying the test alone.
func TestDisplayValueAtPathFailsClosed(t *testing.T) {
	const cleartext = "hunter2-cleartext"
	schema := maskTestSchema()
	secretPath := []string{"system", "authentication", "user", "alice", "api-secret"}
	plainPath := []string{"system", "authentication", "user", "alice", "shell"}

	cases := []struct {
		name   string
		schema *Schema
		path   []string
		value  string
		want   string
	}{
		{"nil schema", nil, secretPath, cleartext, SecretDataPlaceholder},
		{"nil schema over a path that would be plain", nil, plainPath, cleartext, SecretDataPlaceholder},
		{"empty path", schema, nil, cleartext, SecretDataPlaceholder},
		{"unresolved path", schema, []string{"system", "no-such-leaf"}, cleartext, SecretDataPlaceholder},
		{"resolved secret leaf", schema, secretPath, cleartext, SecretDataPlaceholder},
		{"resolved plain leaf echoes", schema, plainPath, cleartext, cleartext},
		{"empty value stays empty under a nil schema", nil, secretPath, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DisplayValueAtPath(tc.schema, tc.path, tc.value)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestDisplayCommandSkipsSchemaForOperationalCommands proves that masking
// non-set operational commands never resolves or locks the global YANG schema.
//
// VALIDATES: high-frequency plugin RPCs (such as adj-rib-in eligibility checks
// during peer-up replay) bypass YANGSchema() and its DefaultLoader/registry
// lookup when accounted through DisplayCommand.
// PREVENTS: a regression that runs registry.All() reflection cloning on every
// operational command dispatch, stalling route-reflector replay for seconds.
func TestDisplayCommandSkipsSchemaForOperationalCommands(t *testing.T) {
	restore := yang.ResetBusParticipantTargetsForTest()
	t.Cleanup(restore)

	var providerCalls atomic.Int32
	yang.SetBusParticipantTargetsProvider(func() []string {
		providerCalls.Add(1)
		return nil
	})

	cmd := `request bgp adj-rib-in eligibility {"queries":[{"msg-id":42}]}`
	assert.Equal(t, cmd, DisplayCommand(cmd))
	assert.Equal(t, "show bgp summary", DisplayCommand("show bgp summary"))
	assert.Equal(t, int32(0), providerCalls.Load(), "operational commands must not consult YANGSchema")

	// Control: a set command must still consult YANGSchema.
	_ = DisplayCommand("set system host-name router1")
	assert.GreaterOrEqual(t, providerCalls.Load(), int32(1), "set commands must still consult YANGSchema")
}
