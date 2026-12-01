//go:build ze_bgp && ze_ssh

// Design: docs/architecture/testing/runner-architecture.md -- config corpus login services.
package cli_test

import _ "github.com/ze-software/ze/internal/component/ssh" // daemon SSH login registration
