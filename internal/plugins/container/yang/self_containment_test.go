// Design: docs/architecture/container/runtime.md -- container command schema ownership.
// Related: ze-container-cmd.yang -- operational command schema owned by the container plugin.

package yang_test

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	containeryang "github.com/ze-software/ze/internal/plugins/container/yang"
)

func extensionValue(node *model.Node, local string) (string, bool) {
	for _, ext := range node.Extensions {
		if ext.Name.Module == "ze-extensions" && ext.Name.Local == local {
			return ext.Argument, true
		}
	}
	return "", false
}

func collectCommands(nodes []*model.Node, prefix string, out map[string]string) {
	for _, node := range nodes {
		path := node.Name
		if prefix != "" {
			path = prefix + "/" + node.Name
		}
		if cmd, ok := extensionValue(node, "command"); ok {
			out[path] = cmd
		}
		collectCommands(node.Children, path, out)
	}
}

func findModelNode(nodes []*model.Node, path []string) *model.Node {
	if len(path) == 0 {
		return nil
	}
	for _, node := range nodes {
		if node.Name != path[0] {
			continue
		}
		if len(path) == 1 {
			return node
		}
		return findModelNode(node.Children, path[1:])
	}
	return nil
}

// TestContainerCmdSchemaOwnsItsCommands is the plugin-owner half of
// plugin self-containment (ai/rules/plugins.md): ze-container-cmd.yang
// declares every container command owned by runtime, image store, network,
// and operator surface, carries no retired show container detail path,
// keeps display/monitor log commands free of path-baked name segments
// (R10/P1/P2), and marks long-running/streaming commands with
// ze:task-support required.
//
// VALIDATES: spec-container-4-operator-surface Table C-1 command ownership.
// PREVENTS: a command dropped from the plugin schema, a retired path-baked
// detail or name segment reappearing, or a missing MCP task-support marker.
func TestContainerCmdSchemaOwnsItsCommands(t *testing.T) {
	commands := make(map[string]string)
	collectCommands(containeryang.ZeContainerCmd.Nodes, "", commands)

	want := map[string]string{
		"show/container/list":                  "ze-container:show-list",
		"show/container/log":                   "ze-container:show-log",
		"monitor/container/log":                "ze-container:monitor-log",
		"show/container/image/list":            "ze-container:show-image-list",
		"show/container/store":                 "ze-container:show-store",
		"show/container/volume/list":           "ze-container:show-volume-list",
		"show/container/network/list":          "ze-container:show-network-list",
		"show/container/interface/list":        "ze-container:show-interface-list",
		"create/container/image/reference":     "ze-container:create-image",
		"update/container/image/name":          "ze-container:update-image",
		"update/container/image/rollback/name": "ze-container:update-image-rollback",
		"delete/container/image/digest":        "ze-container:delete-image",
		"delete/container/image/all":           "ze-container:delete-image-all",
		"delete/container/volume/name":         "ze-container:delete-volume",
		"clear/container/layer/name":           "ze-container:clear-layer",
		"request/container/restart/name":       "ze-container:request-restart",
		"request/container/shell/name":         "ze-container:request-shell",
		"show/container/session/list":          "ze-container:show-session-list",
		"delete/container/session/id":          "ze-container:delete-session",
	}
	for path, wantCmd := range want {
		gotCmd, ok := commands[path]
		if !ok {
			t.Errorf("ze-container-cmd.yang does not declare command path %q (want %q)", path, wantCmd)
			continue
		}
		if gotCmd != wantCmd {
			t.Errorf("command path %q binds %q, want %q", path, gotCmd, wantCmd)
		}
	}

	for path, cmd := range commands {
		if strings.Contains(path, "detail") || strings.Contains(cmd, "detail") {
			t.Errorf("ze-container-cmd.yang must not declare retired detail path %q (%q)", path, cmd)
		}
	}

	for _, forbidden := range [][]string{
		{"show", "container", "detail"},
		{"show", "container", "log", "name"},
		{"monitor", "container", "log", "name"},
	} {
		if node := findModelNode(containeryang.ZeContainerCmd.Nodes, forbidden); node != nil {
			t.Errorf("ze-container-cmd.yang must not declare forbidden node %s", strings.Join(forbidden, "/"))
		}
	}

	for _, taskPath := range [][]string{
		{"create", "container", "image", "reference"},
		{"update", "container", "image", "name"},
		{"monitor", "container", "log"},
	} {
		node := findModelNode(containeryang.ZeContainerCmd.Nodes, taskPath)
		if node == nil {
			t.Fatalf("missing node %s", strings.Join(taskPath, "/"))
		}
		got, ok := extensionValue(node, "task-support")
		if !ok || got != "required" {
			t.Errorf("%s ze:task-support = %q (present=%v), want %q", strings.Join(taskPath, "/"), got, ok, "required")
		}
	}
}
