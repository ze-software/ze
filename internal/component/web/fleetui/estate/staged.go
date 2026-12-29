// Design: docs/architecture/fleet-interface.md -- staged groups and hidden group members from accepted config
// Related: estate.go -- Part, declaredDevices
// Related: ../source_devices.go -- StagedGroups, GroupHasHiddenDevices

package estate

import (
	"context"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	groupRolloutSchemaPath = "bus/hub/group/rollout"
	wordGroup              = "group"
	wordRollout            = "rollout"
)

type stagedViewer interface {
	commandRunner
	AcceptedConfig() *config.Tree
}

// StagedGroups answers the exact names of groups that hold an active
// rollout block in the accepted configuration, at most fleetui.StagedGroupsMax.
// When the running schema has no bus/hub/group/rollout node, it answers an
// operator error wrapping fleetui.ErrStagedRolloutsUnsupported.
func (part Part) StagedGroups(ctx context.Context) ([]string, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	return part.stagedGroupsFor(viewer)
}

func (part Part) stagedGroupsFor(viewer stagedViewer) ([]string, error) {
	schemaLoader := part.schema
	if schemaLoader == nil {
		schemaLoader = config.YANGSchema
	}
	schema, err := schemaLoader()
	if err != nil {
		return nil, stagedRolloutsUnsupported()
	}
	if _, err := schema.Lookup(groupRolloutSchemaPath); err != nil {
		return nil, stagedRolloutsUnsupported()
	}

	return stagedGroupsFrom(viewer.AcceptedConfig())
}

// stagedGroupsFrom reads the active staged group names from accepted tree.
func stagedGroupsFrom(tree *config.Tree) ([]string, error) {
	if tree == nil {
		return nil, noRunningConfigForStagedGroups()
	}

	staged := []string{}
	bus := tree.GetContainer("bus")
	if bus == nil {
		return staged, nil
	}
	hub := bus.GetContainer("hub")
	if hub == nil {
		return staged, nil
	}
	for _, entry := range hub.GetListOrdered(wordGroup) {
		if entry.Value == nil {
			continue
		}
		if entry.Value.IsInactive() {
			continue
		}
		rollout := entry.Value.GetContainer(wordRollout)
		if rollout == nil {
			continue
		}
		if rollout.IsInactive() {
			continue
		}
		if len(staged) == fleetui.StagedGroupsMax {
			return nil, tooManyStagedGroups()
		}
		staged = append(staged, entry.Key)
	}

	return staged, nil
}

// GroupHasHiddenDevices reports whether group (exact case-sensitive) holds at
// least one declared device visible to the viewer AND at least one declared
// device the viewer may not read. When the viewer sees every device of group,
// or reads no device of group, it answers false.
func (part Part) GroupHasHiddenDevices(ctx context.Context, group string) (bool, error) {
	if group == "" {
		return false, nil
	}
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return false, err
	}

	return groupHasHiddenDevicesFor(ctx, viewer, group)
}

func groupHasHiddenDevicesFor(ctx context.Context, viewer stagedViewer, group string) (bool, error) {
	if group == "" {
		return false, nil
	}

	tree := viewer.AcceptedConfig()
	if tree == nil {
		return false, noRunningConfigForStagedGroups()
	}

	devices, err := declaredDevices(ctx, viewer)
	if err != nil {
		return false, err
	}
	visible := make(map[string]struct{}, len(devices))
	for index := range devices {
		visible[devices[index].Name] = struct{}{}
	}

	return groupHasHiddenDevicesFrom(tree, group, visible), nil
}

func groupHasHiddenDevicesFrom(tree *config.Tree, group string, visible map[string]struct{}) bool {
	bus := tree.GetContainer("bus")
	if bus == nil {
		return false
	}
	hub := bus.GetContainer("hub")
	if hub == nil {
		return false
	}

	seenVisible := false
	seenHidden := false
	for _, server := range hub.GetListOrdered(wordServer) {
		if server.Value == nil {
			continue
		}
		if server.Value.IsInactive() {
			continue
		}
		for _, client := range server.Value.GetListOrdered(wordClient) {
			if client.Value == nil {
				continue
			}
			if client.Value.IsInactive() {
				continue
			}
			clientGroup, ok := client.Value.Get(wordGroup)
			if !ok {
				continue
			}
			if client.Value.IsLeafInactive(wordGroup) {
				continue
			}
			if clientGroup != group {
				continue
			}
			if _, canRead := visible[client.Key]; canRead {
				seenVisible = true
			} else {
				seenHidden = true
			}
			if seenVisible && seenHidden {
				return true
			}
		}
	}

	return false
}

func stagedRolloutsUnsupported() error {
	return opererr.Wrap(fleetui.ErrStagedRolloutsUnsupported,
		"Staged rollouts are not in this build.",
		"A commit of the group's configuration already sends it to every device of the group.",
		"commit the group's configuration from the configuration editor")
}

func noRunningConfigForStagedGroups() error {
	return opererr.New("This Ze runs no configuration, so its configuration groups cannot be read.",
		"The staged groups are declared under bus hub in the running configuration.",
		"ze start --web 3443")
}

func tooManyStagedGroups() error {
	problem := textbuf.New().Str("This hub declares more than ").Int(fleetui.StagedGroupsMax).Str(" staged groups.").Slice()

	return opererr.New(problem,
		"The fleet interface reads at most that many staged groups.",
		"ze show config")
}
