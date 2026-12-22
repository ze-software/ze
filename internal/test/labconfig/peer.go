// Design: docs/architecture/testing/interop.md -- which scenario files belong to another router
// Related: ../../le/interoplab/bgp/prepare_teraplane.go -- the BGP lab mounts the file named here
// Related: ../../component/config/cli/validate_corpus_test.go -- the config sweep leaves the file out

package labconfig

import "path/filepath"

// TeraplaneConfigFile is the scenario file the BGP lab mounts as Teraplane's
// configuration. Its grammar opens on `system { ... }`, a root Ze has too, so
// no reader can tell from the text that it is not a Ze config.
const TeraplaneConfigFile = "teraplane.conf"

// scenarioDir holds the scenarios of the lab that runs Teraplane.
const scenarioDir = "test/interop/scenarios"

// PeerDaemon answers the router other than Ze that reads the scenario file at
// path, under the repository root, and false for every other file. It names
// only a router whose config opens on a root Ze has too: the sweep's own shape
// rule tells the others apart.
func PeerDaemon(root, path string) (string, bool) {
	if filepath.Base(path) != TeraplaneConfigFile {
		return "", false
	}
	if filepath.Dir(filepath.Dir(filepath.Clean(path))) != filepath.Join(root, filepath.FromSlash(scenarioDir)) {
		return "", false
	}
	return "Teraplane", true
}
