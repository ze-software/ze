---
kind: note
level:
stage:
rationale: ai/rationale/testing.md
---
**The affected population is not the edited population.** New tests match the new contract and pass by construction; the tests written against the old contract live outside `git diff --name-status` and are what catch regressions. Derive and run them before claiming done:
- **Search both old and new payload keys** — searching only removed keys misses branches that already read the newly added key for a different producer.
- **For wire changes, census real producer/consumer sites** (including unchanged and non-Go carriers), citing search scope, terms, and a known control; source-read digests prove freshness, not coverage.
- **Re-validate every repository user** of a changed default, refusal, enforcement, or output format: run `TestRepositoryConfigsValidate` (`internal/component/config/cli/validate_corpus_test.go`) when config validation tightens, and search/run affected `.ci` tests, fixtures, benchmarks, `needs-linux` suites, interop checkers, pinned digests, and docs.
