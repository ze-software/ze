# Local Go Tests, Fuzzing, and gomu

This page covers package tests in Go and ways to examine their coverage and assertions. Named `_test.go` cases establish expected results, fuzz targets try more inputs, and gomu changes the code to see whether the tests detect a mistake. Race runs check for unsafe concurrent access.

<!-- source: internal/le/test/unit/actions.go -- actionsFor, allRunner -->
<!-- source: internal/le/test/fuzz/actions.go -- runList, runSweep -->
<!-- source: .gomuignore -- gomu exclusions -->
<!-- source: internal/le/test/mutation/actions.go -- combineAnswer, recordHistoryAnswer -->
<!-- source: internal/le/test/mutation/combine.go -- Combine -->
<!-- source: internal/le/test/mutation/history.go -- recordHistory -->

## The local test loop

Start with a normal Go test. It names the behavior and fixes the expected result. If the input space is too large for a few named cases, add a fuzz target for the same behavior. If the code is covered but the assertion may still be weak, run gomu and see whether a deliberate code change survives.

<table>
<thead><tr><th>Mode</th><th>Question</th><th>Command</th></tr></thead>
<tbody>
<tr><td>Example test</td><td>Does this named input produce the exact expected behavior?</td><td><code>go test -race -run TestName ./path/...</code></td></tr>
<tr><td>Fuzz target</td><td>Does the same rule hold for generated inputs and saved corpus entries?</td><td><code>FUZZ=FuzzParseNLRIs PKG=./internal/component/bgp/wireu/ TIME=30s ./le test fuzz run</code></td></tr>
<tr><td>gomu mutation run</td><td>Would the tests fail if the implementation made a small wrong decision?</td><td><code>go run github.com/sivchari/gomu/cmd/gomu run --incremental --base-branch=main --fail-on-gate=false</code></td></tr>
<tr><td>Race run</td><td>Does the behavior still hold when goroutines are scheduled differently?</td><td><code>./le test unit all</code></td></tr>
<tr><td>Coverage report</td><td>Which branches ran without a strong assertion attached?</td><td><code>go test -coverprofile coverage.out ./path/...</code></td></tr>
</tbody>
</table>

Fuzzing needs an assertion that should hold across its generated inputs. Mutation testing needs assertions that distinguish correct behavior from the deliberate mistake. A named example test is a useful starting point for both.

## Example tests

A normal unit test is the right tool when the behavior sits inside one package or a small group of production types. Good targets are wire encoders, parsers, state machines, validation helpers, route selection, command formatting, and error paths. If the behavior only exists after a daemon starts, a browser renders, or the Linux kernel answers, use `.ci`, `.wb`, `.et`, or QEMU instead.

<table>
<thead><tr><th>Scope</th><th>Command</th><th>When to use it</th></tr></thead>
<tbody>
<tr><td>One test</td><td><code>go test -race -run TestName ./path/...</code></td><td>Fast edit loop for one named behavior.</td></tr>
<tr><td>BGP group</td><td><code>./le test unit bgp</code></td><td>Wire, FSM, peer, and BGP component changes.</td></tr>
<tr><td>Core group</td><td><code>./le test unit core</code></td><td>Core libraries and shared infrastructure.</td></tr>
<tr><td>Plugin group</td><td><code>./le test unit plugins</code></td><td>Runtime plugin logic and plugin boundaries.</td></tr>
<tr><td>Config group</td><td><code>./le test unit config</code></td><td>YANG, config parsing, validation, and rendering.</td></tr>
<tr><td>CLI group</td><td><code>./le test unit cli</code></td><td>Command parsing and user-visible formatting.</td></tr>
<tr><td>Whole checkout</td><td><code>./le test unit all</code></td><td>Run every package, then the groups whose build tags hide their tests from that run.</td></tr>
</tbody>
</table>

## Fuzz targets are still tests

A Go fuzz target is a test function with generated inputs. It should start from useful seed cases, call the same parser or decoder a normal unit test would call, and assert a stable rule. For Ze, good fuzz targets are BGP attributes, communities, capabilities, AS paths, L2TP control packets, TACACS packets, and other parsers that must survive malformed external input.

```bash
./le test fuzz run
FUZZ=FuzzParseNLRIs PKG=./internal/component/bgp/wireu/ TIME=30s ./le test fuzz run
```

Keep the target deterministic and small. Be strict about accepted errors and round trips. When fuzzing finds a crash or semantic bug, keep the corpus entry. That saved input becomes the named regression case that explains the failure.

## gomu checks assertion strength

gomu is the mutation-testing tool Ze uses to test the tests. It changes Go code in small ways and reruns the same test suite. If the tests fail, the mutation is killed. If the tests still pass, the mutation survived. A survived mutation usually means the changed code was equivalent or the test did not check the decision tightly enough.

```bash
go run github.com/sivchari/gomu/cmd/gomu run --incremental --base-branch=main --fail-on-gate=false
go run github.com/sivchari/gomu/cmd/gomu run --incremental=false --fail-on-gate=false ./internal/core/textbuf/
go run github.com/sivchari/gomu/cmd/gomu run --incremental=false --fail-on-gate=false
./le test mutation record report mutation-report.json
```

Fuzzing and mutation testing expose different weaknesses. Fuzzing may find an input the author overlooked, while gomu may show that an existing assertion accepts an incorrect result. Using both helps reviewers examine what the tests actually establish.

<table>
<thead><tr><th>gomu result</th><th>Meaning</th><th>Response</th></tr></thead>
<tbody>
<tr><td>Killed</td><td>The test suite noticed the changed behavior.</td><td>No action needed.</td></tr>
<tr><td>Survived</td><td>The tests still passed after a code mutation.</td><td>Add a stronger assertion, add a functional test, or classify the mutation as equivalent.</td></tr>
<tr><td>Timed out</td><td>The package or test is too slow for the current mutation settings.</td><td>Test a smaller package or skip mutation testing where it provides no useful result.</td></tr>
</tbody>
</table>

gomu runs through `go run`, so no separate install is needed. `.gomuignore` excludes paths where mutation testing produces misleading results or is not useful. Full mutation runs are slower than unit tests and do not determine whether a release passes, but a change that the tests fail to detect still needs review.

## Choosing the test

<table>
<thead><tr><th>Change</th><th>Starting test</th><th>Strengthen it with</th></tr></thead>
<tbody>
<tr><td>Pure parser or encoder</td><td>Normal test with exact input and output.</td><td>Fuzz target for malformed inputs and gomu for assertion strength.</td></tr>
<tr><td>State machine or route decision</td><td>Normal test for transition or selected result.</td><td>Race run if goroutines are involved.</td></tr>
<tr><td>Error handling</td><td>Normal test that checks the error type and message.</td><td>gomu if changing a condition could silently pass.</td></tr>
<tr><td>Malformed external input</td><td>Fuzz target seeded with known examples.</td><td>Corpus regression when a failure is found.</td></tr>
<tr><td>Process or UI behavior</td><td>Functional transcript.</td><td>Normal tests for the helper functions used by the process or interface.</td></tr>
</tbody>
</table>
