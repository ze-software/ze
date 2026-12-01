//go:build ze_bgp && ze_mcp

// Design: docs/architecture/testing/runner-architecture.md -- config corpus login services.
package cli_test

import _ "github.com/ze-software/ze/internal/component/mcp" // daemon MCP login registration
