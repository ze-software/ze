//go:build ze_bgp

// Design: docs/architecture/testing/interop.md -- the command module each compiled process helper brings

package bgp

import "testing"

// TestBGPProcessHelperCommandsAreNodes proves the Stage 1 declaration of each
// command-serving process helper that builds only with ze_bgp is one the
// daemon accepts. Method: the judgement of requireHelperCommandsAreNodes, over
// the registration the helper's run function passes to the SDK. These helpers
// live apart from TestProcessHelperCommandsAreNodes because of their tag.
//
// VALIDATES: request interop atomic-release, request interop srv6-release and
// show interop srv6-policy are each the path of a ze:command node of the
// module their helper brings, and each node is reached by its command.
// PREVENTS: a helper refused at Stage 1, which stops ze in the
// bgp-atomic-policy-admission-frr or bgp-srv6-next-hop-identity-frr lab before
// the policy is ever asked.
func TestBGPProcessHelperCommandsAreNodes(t *testing.T) {
	t.Run("atomic-policy", func(t *testing.T) {
		registration := atomicPolicyRegistration()
		requireHelperCommandsAreNodes(t, "atomic-policy", &registration)
	})
	t.Run("srv6-policy", func(t *testing.T) {
		registration := srv6IdentityRegistration()
		requireHelperCommandsAreNodes(t, "srv6-policy", &registration)
	})
}
