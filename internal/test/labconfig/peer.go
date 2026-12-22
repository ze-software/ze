// Design: docs/architecture/testing/interop.md -- which scenario files belong to another router
// Related: ../../le/interoplab/bgp/prepare_teraplane.go -- the BGP lab mounts the file named here
// Related: ../../component/config/cli/validate_corpus_test.go -- the config sweep leaves the file out

package labconfig

// TeraplaneConfigFile is the scenario file the BGP lab mounts as Teraplane's
// configuration. Its grammar opens on `system { ... }`, a root Ze has too, so
// no reader can tell from the text that it is not a Ze config.
const TeraplaneConfigFile = "teraplane.conf"
