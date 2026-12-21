// Design: docs/architecture/testing/ci-workflows.md -- docker-peers container seed prerequisite
// Related: docker_peers_userns_test.go -- sibling pin on the docker-peers job

package workflowcheck

import (
	"strings"
	"testing"
)

// TestDockerPeersSeedsContainerImagesBeforeItsTests pins the evidence
// nightly's docker-peers job to fetching and verifying cache/container-seed
// before it runs `./le test integration docker-peers`. TestRegistryInteropRedis
// pushes the pinned Redis seed from cache/container-seed/redis into the local
// Distribution container and fails loudly when the seed is absent.
//
// VALIDATES: AC-5 of spec-container-9-registry-interop: evidence-nightly.yml
// job docker-peers restores cache/container-seed keyed on
// hashFiles('test/interop-container/*.pin'), runs ./le test container-seed fetch,
// and saves on cache miss before ./le test integration docker-peers.
// PREVENTS: nightly docker-peers failing on a missing Redis OCI layout seed.
func TestDockerPeersSeedsContainerImagesBeforeItsTests(t *testing.T) {
	const name = "evidence-nightly.yml"
	for _, job := range jobBlocks(t, name) {
		if job.name != "docker-peers" {
			continue
		}
		body := stripComments(job.body)
		tests := strings.Index(body, "./le test integration docker-peers")
		if tests < 0 {
			t.Fatalf("%s job docker-peers no longer runs ./le test integration docker-peers", name)
		}
		restore := strings.Index(body, "actions/cache/restore@")
		if restore < 0 {
			t.Fatalf("%s job docker-peers does not restore cache/container-seed", name)
		}
		if !strings.Contains(body, "path: cache/container-seed") {
			t.Fatalf("%s job docker-peers cache step does not target path: cache/container-seed", name)
		}
		if !strings.Contains(body, "hashFiles('test/interop-container/*.pin')") {
			t.Fatalf("%s job docker-peers cache key does not hash test/interop-container/*.pin", name)
		}
		fetch := strings.Index(body, "./le test container-seed fetch")
		if fetch < 0 {
			t.Fatalf("%s job docker-peers does not run ./le test container-seed fetch", name)
		}
		save := strings.Index(body, "actions/cache/save@")
		if save < 0 {
			t.Fatalf("%s job docker-peers does not save cache/container-seed on cache miss", name)
		}
		if !strings.Contains(body, "id: container-seed-cache") {
			t.Fatalf("%s job docker-peers restore step lacks id: container-seed-cache", name)
		}
		if !strings.Contains(body, "if: steps.container-seed-cache.outputs.cache-hit != 'true'") {
			t.Fatalf("%s job docker-peers save step lacks cache-miss guard", name)
		}
		if restore > fetch || fetch > save || save > tests {
			t.Fatalf("%s job docker-peers orders seed steps wrongly (restore=%d fetch=%d save=%d tests=%d)",
				name, restore, fetch, save, tests)
		}
		return
	}
	t.Fatalf("%s has no docker-peers job", name)
}
