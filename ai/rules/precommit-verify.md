# Pre-Commit Verification

**When:** before running tests to judge a change, before any `./le verify` command, or before committing Go
**Severity:** blocking

## Directives

**A build or a test here reads the working tree, which holds every session's uncommitted files, so it can pass on code the commit does not carry.** The usual case is a consumer committed while the file that defines the symbol it newly uses stays uncommitted. Two checks read what git holds instead: `./le commit create` compiles the packages the commit reaches, tests included, on this host, and CI compiles the whole pushed tree in every flavor. An export or a copy of HEAD made by hand repeats those two, so a commit MUST NOT wait for one.
**A red from either is cleared by committing the producer, never by reverting the consumer.** What to test before the commit, and why no agent runs `./le verify`, is `ai/META-DECISIONS.md`, "Ze is pre-release". The design of the two checks is `docs/architecture/testing/tracked-build-gate.md`.
