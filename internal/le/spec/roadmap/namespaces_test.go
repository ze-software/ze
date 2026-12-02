// Design: docs/contributing/spec-workflow.md -- immutable roadmap contract.
// Related: roadmap_test.go -- the tests that Dispatch the registered commands.

package roadmap_test

import (
	// The tests in roadmap_test.go Dispatch registered commands, and Dispatch
	// refuses a namespace without a summary. The dependencies register areas
	// under repo and under the namespaces below: internal/le/spec links
	// `doc consistency`, internal/le/spec/status links internal/le/job and with
	// it `repo feature-tags`, and internal/le/repo links areas under the rest.
	// So the repo and site areas and each namespace package are linked, as the
	// composition root links them. This is an external test package because
	// internal/le/repo reaches this package through internal/le/rfc, so the
	// in-package tests cannot import it without an import cycle.
	_ "github.com/ze-software/ze/internal/le/ai"
	_ "github.com/ze-software/ze/internal/le/arch"
	_ "github.com/ze-software/ze/internal/le/build"
	_ "github.com/ze-software/ze/internal/le/cli"
	_ "github.com/ze-software/ze/internal/le/doc"
	_ "github.com/ze-software/ze/internal/le/go"
	_ "github.com/ze-software/ze/internal/le/plugin"
	_ "github.com/ze-software/ze/internal/le/repo"
	_ "github.com/ze-software/ze/internal/le/setup/docker"
	_ "github.com/ze-software/ze/internal/le/site"
	_ "github.com/ze-software/ze/internal/le/spec"
	_ "github.com/ze-software/ze/internal/le/test"
	_ "github.com/ze-software/ze/internal/le/web"
	_ "github.com/ze-software/ze/internal/le/yang"
)
