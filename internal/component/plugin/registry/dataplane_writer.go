// Design: docs/architecture/plugin/plugin-system.md -- data-plane writer resolution
// Related: registry.go -- PluginForDataPlane, NeedsDataPlane, the declarations it reads
// Related: gated_plugins.go -- GatedDataPlaneWriter, the compiled-out writer
// Related: ../server/startup_autoload.go -- appendDataPlaneWriterWithReason, the boot and reload refusal
// Related: ../doctor/check_dataplane_writer.go -- the doctor check reporting the same refusal

package registry

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

// JudgeDataPlaneWriter decides whether the engine should add a data-plane
// writer for a configuration holding producers and chosenFIB on dataPlane.
//
// Rules:
//  1. If no plugin in producers declares NeedsDataPlane, no writer is needed.
//  2. If any plugin in chosenFIB declares ProgramsFIB, the operator has
//     already chosen their FIB plugin(s), so the engine adds none.
//  3. Otherwise, DataPlaneWriter answers the writer for the first producer
//     in producers that declares NeedsDataPlane on dataPlane, or the refusal.
//
// Boot (Server.getConfigPathAutoLoaded), reload (Server.judgeReloadWriters),
// and `ze doctor` (doctor.dataPlaneWriterRows) all call this one judgement so
// they agree on every candidate.
func JudgeDataPlaneWriter(producers, chosenFIB []string, dataPlane string) (string, error) {
	producerIndex := slices.IndexFunc(producers, NeedsDataPlane)
	if producerIndex < 0 {
		return "", nil
	}
	if slices.ContainsFunc(chosenFIB, ProgramsFIB) {
		return "", nil
	}
	return DataPlaneWriter(producers[producerIndex], dataPlane)
}

// HeldNeedProducers answers the producers that names pull through a held
// ConfigNeed and that own what the need asks about: the path of the need stands
// below a root that the producer receives (ConfigSectionRoots). A need that
// loads the owner of a block in a network instance, or of a routing table, is
// one: that block is the producer's own configuration, as its top-level block
// is, so its routes need a writer.
//
// A producer pulled for the setting of another feature is left out. It runs,
// and the choice of the writer does not count it when names start, as it does
// not count any other dependency.
//
// Every place that chooses the writer for plugins that start, or says which one
// boot loads, MUST ask this: boot (Server.getConfigPathAutoLoaded), a reload and
// its undo (server.computeWillRunProducers), the offline answers
// (server.EvaluateImpliedEndpoints, doctor.checkDataPlaneWriter, the doctor
// check of fib-dummy) and the kernel checks (kernelcap.pluginsThatWillRun).
//
// An error is a hard dependency that names cannot resolve, which refuses boot.
func HeldNeedProducers(names []string, needHolds NeedHolds) ([]string, error) {
	closure, err := DependencyClosure(names, nil, needHolds)
	if err != nil {
		return nil, err
	}
	mu.RLock()
	defer mu.RUnlock()
	var producers []string
	for _, name := range closure {
		reg := plugins[name]
		if reg == nil {
			continue
		}
		for _, need := range reg.ConfigNeeds {
			if !need.PullsProvider() {
				continue
			}
			provider := plugins[need.Providers[0]]
			if provider == nil {
				continue
			}
			if !provider.NeedsDataPlane {
				continue
			}
			if slices.Contains(producers, provider.Name) {
				continue
			}
			if !provider.receivesPath(need.Path) {
				continue
			}
			if needHolds(reg.Name, need) {
				producers = append(producers, provider.Name)
			}
		}
	}
	return producers, nil
}

// receivesPath reports whether path is a root that r receives, or stands below
// one. Both write "*" for the entry of a list.
func (r *Registration) receivesPath(path []string) bool {
	return slices.ContainsFunc(r.ConfigSectionRoots(), func(root string) bool {
		if root == AnyEntry {
			return true
		}
		segments := strings.Split(strings.Trim(root, "/"), "/")
		if len(segments) > len(path) {
			return false
		}
		return slices.Equal(segments, path[:len(segments)])
	})
}

// DataPlaneWriter answers the plugin that programs dataPlane for producer, a
// selected plugin whose routes reach forwarding only through a data-plane
// writer (Registration.NeedsDataPlane), or the refusal: an
// UnloadedDependencyError naming the build tags when this build compiled the
// writer out, else an operator error naming the data plane and the fix.
//
// It is the one judgement both the boot and reload selection
// (appendDataPlaneWriterWithReason) and `ze doctor` (doctor-plugin-no-dataplane-writer)
// make, so the doctor row says what the daemon would refuse, in its words.
// The caller decides first that a writer is needed: a NeedsDataPlane producer
// is selected and no plugin that ProgramsFIB is chosen.
func DataPlaneWriter(producer, dataPlane string) (string, error) {
	if writer, ok := PluginForDataPlane(dataPlane); ok {
		return writer, nil
	}
	if gatedWriter, gated := GatedDataPlaneWriter(dataPlane); gated {
		return "", fmt.Errorf("data plane %q: %w", dataPlane, UnloadedDependencyError(producer, gatedWriter))
	}
	return "", opererr.New(
		"no forwarding plugin programs data plane \""+dataPlane+"\"",
		"the requested routes cannot reach forwarding; startup or reload is refused before their plugins start",
		"remove the configuration that loads \""+producer+"\", or select an interface backend with a forwarding plugin")
}
