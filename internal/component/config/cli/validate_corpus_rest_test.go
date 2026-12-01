//go:build ze_bgp && ze_rest

// Design: docs/architecture/testing/runner-architecture.md -- config corpus login services.
package cli_test

import _ "github.com/ze-software/ze/internal/component/api/rest" // daemon REST login registration
