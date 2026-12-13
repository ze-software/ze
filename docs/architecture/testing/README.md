# Testing Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for the `.ci` functional runner, interop labs, QEMU testing, verification freshness, and test health.

| Document | Summary |
|----------|---------|
| [ci-format.md](ci-format.md) | `.ci` functional test file format, embedded files, options, and expectations |
| [ci-workflows.md](ci-workflows.md) | GitHub Actions workflow mapping for which job runs each test suite |
| [interop.md](interop.md) | Live Docker daemon interop tests and ExaBGP wire-format validation |
| [qemu-integration.md](qemu-integration.md) | Linux-syscall integration testing in QEMU guests |
| [runner-architecture.md](runner-architecture.md) | Discovery, scheduling, execution, and reporting in the functional test runner |
| [smoke-run.md](smoke-run.md) | Plugin smoke runs verifying each shipped plugin reaches `Running` |
| [test-health.md](test-health.md) | Test-health reporting and mutation sensitivity ratchets |
| [TEST-RELAX-AUDIT.md](TEST-RELAX-AUDIT.md) | Audit of `test-relax:` tokens across Go tests and functional suites |
| [tracked-build-gate.md](tracked-build-gate.md) | Compiling the git-tracked snapshot to catch uncommitted producer dependencies |
| [verify-freshness-scope.md](verify-freshness-scope.md) | Commit verification certificates, per-path manifests, and staleness checks |
