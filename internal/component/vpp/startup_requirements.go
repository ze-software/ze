// Design: docs/research/vpp-deployment-reference.md -- startup configuration transactions
// Related: startup_lifecycle.go -- installs a candidate that starts the same VPP without a restart
// Related: startup_runtime.go -- the live message check both users of these requirements run

package vpp

import (
	"context"
	"reflect"
	"slices"
	"sync"
)

// startupRequirements holds the settings whose plugin messages the VPP of one
// manager must answer for. The lifecycle replaces them while that manager runs,
// and the manager reads them each time it connects to a VPP.
//
// mu is held across a whole check, so a replacement and the check of a
// restarted VPP follow one another: a VPP is never accepted for settings that
// were replaced during its check. Safe for concurrent use.
type startupRequirements struct {
	mu        sync.Mutex
	settings  *VPPSettings
	connector *Connector // the connector of the last check, nil before the first
	// absent are the enabled plugins that the VPP in use is known to lack, which only an
	// adopted VPP can. Their messages are not asked for.
	absent []string
}

func newStartupRequirements(settings *VPPSettings) *startupRequirements {
	return &startupRequirements{settings: settings}
}

// check asks the VPP behind connector for the messages of the current settings.
// It MUST complete before the manager publishes readiness.
func (r *startupRequirements) check(ctx context.Context, connector *Connector) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.connector = connector
	return r.settings.withoutPlugins(r.absent).checkStartupRuntime(ctx, connector)
}

// setAbsent records which enabled plugins the VPP in use lacks. It MUST be called for
// each VPP before check.
func (r *startupRequirements) setAbsent(plugins []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.absent = plugins
}

// absentPlugins answers a list that nobody changes.
func (r *startupRequirements) absentPlugins() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.absent
}

// needsAnotherVPP says whether candidate cannot do without a plugin that the VPP in use
// lacks. startsSameVPP cannot see that, because another feature can have asked for the
// same plugin before.
func (r *startupRequirements) needsAnotherVPP(candidate *VPPSettings) bool {
	return len(candidate.neededPlugins(r.absentPlugins())) != 0
}

// adopt replaces the settings once the running VPP answers for the messages of
// candidate. On an error the previous settings stay in force. The caller MUST
// have established with startsSameVPP and needsAnotherVPP that candidate needs no other
// process.
func (r *startupRequirements) adopt(ctx context.Context, candidate *VPPSettings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := candidate.withoutPlugins(r.absent).checkStartupRuntime(ctx, r.connector); err != nil {
		return err
	}
	r.settings = candidate
	return nil
}

// holdsLinks reports whether the currently adopted settings declare any
// startup feature that holds VPP links admin down.
func (r *startupRequirements) holdsLinks() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.settings.HoldsLinks()
}

// startsSameVPP answers whether a VPP started for one of the settings is the
// VPP the other asks for: the vpp block is equal, and the selected features
// load the same plugins with the same sections. Which feature asks for a plugin
// is no part of the answer, because VPP loads a plugin once for all of them.
func startsSameVPP(running, candidate *VPPSettings) bool {
	runningBlock, candidateBlock := *running, *candidate
	runningBlock.PluginDir, candidateBlock.PluginDir = "", ""
	runningBlock.startup, candidateBlock.startup = nil, nil
	// Stats group selection and poll interval hot-reload in place without
	// changing startup.conf or restarting VPP. SegmentSize, SocketPath, and
	// PerNodeCounters still feed startup.conf statseg and remain compared.
	runningBlock.Stats.Groups, candidateBlock.Stats.Groups = nil, nil
	runningBlock.Stats.GroupsExplicit, candidateBlock.Stats.GroupsExplicit = false, false
	runningBlock.Stats.ExplicitStats, candidateBlock.Stats.ExplicitStats = false, false
	runningBlock.Stats.PollInterval, candidateBlock.Stats.PollInterval = 0, 0
	// Recovery timers apply only inside the manager supervisor loop and do not
	// alter startup.conf or require restarting the VPP child.
	runningBlock.Recovery, candidateBlock.Recovery = RecoverySettings{}, RecoverySettings{}
	if !reflect.DeepEqual(runningBlock, candidateBlock) {
		return false
	}
	runningPlugins, runningSections := startupOutput(running.startup)
	candidatePlugins, candidateSections := startupOutput(candidate.startup)
	if !slices.Equal(runningPlugins, candidatePlugins) {
		return false
	}
	return reflect.DeepEqual(runningSections, candidateSections)
}

// startupOutput answers what the features write to startup.conf, in an order
// that does not depend on their names: each plugin once, and the flags of each
// section. GenerateStartupConf refuses a section that two features declare.
func startupOutput(features []startupFeature) (plugins []string, sections map[string][]string) {
	sections = make(map[string][]string)
	for _, feature := range features {
		plugins = append(plugins, feature.plugin)
		if feature.section != "" {
			sections[feature.section] = append(sections[feature.section], feature.flags...)
		}
	}
	slices.Sort(plugins)
	return slices.Compact(plugins), sections
}
