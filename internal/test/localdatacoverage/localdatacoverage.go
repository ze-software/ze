package localdatacoverage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/test/externalyang"

	// The help plugin is hand-wired outside plugin/all (it imports
	// cli/client, which cycles with plugin/all), so this binary links it here.
	_ "github.com/ze-software/ze/internal/plugins/help"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The two schema views this coverage walk names in its command, its evidence
// and its expected-shape table.
const (
	commandShowSchemaEvents   = "show schema events"
	commandShowSchemaHandlers = "show schema handlers"
)

// envKeyCLIFormat is the env row this walk reads, sets and clears.
const envKeyCLIFormat = "ze.cli.format"

// envConfigDirDotted is the runner's spelling of ZE_CONFIG_DIR.
const envConfigDirDotted = "ze.config.dir"

// pluginNameRIB is the plugin three commands below look for by name. It carries
// no feature tag, so it is in every build, and a binary without it is a binary
// this walk was never run against.
const pluginNameRIB = "rib"

// coverageHeldClient is the managed client whose held configuration the
// workspace store keeps for the two divergence views.
const coverageHeldClient = "coverage-01"

const CompletionMarker = "OK: 76/76 local-data commands and local one-shot save"

// Marker returns the terminal-delimited evidence emitted after a local command
// has successfully run and answered JSON.
func Marker(evidence string) string {
	return "COVERED: " + evidence + " [done]"
}

type Invocation struct {
	Command  string
	Evidence string
}

// Evidence returns the complete executable command/evidence population. Dynamic
// paths use printf-shaped templates so the command still begins with the exact
// registered local-data path.
func Evidence() []Invocation {
	return []Invocation{
		{Command: "show config dump %s | json compact", Evidence: "show config dump"},
		{Command: "show config diff pipe-local.conf pipe-local-other.conf | json compact", Evidence: "show config diff"},
		{Command: "show config validation pipe-local.conf | json compact", Evidence: "show config validation"},
		{Command: "show config history pipe-local.conf | json compact", Evidence: "show config history"},
		{Command: "show config list | json compact", Evidence: "show config list"},
		{Command: "show schema list | json compact", Evidence: "show schema list"},
		{Command: "show schema methods | json compact", Evidence: "show schema methods"},
		{Command: "show schema events | count | json compact", Evidence: commandShowSchemaEvents},
		{Command: "show schema handlers | count | json compact", Evidence: commandShowSchemaHandlers},
		{Command: "show schema protocol | json compact", Evidence: "show schema protocol"},
		{Command: "show data list --path %s | json compact", Evidence: "show data list"},
		{Command: "show data registered | json compact", Evidence: "show data registered"},
		{Command: "show data check --path %s | json compact", Evidence: "show data check"},
		{Command: "show fleet | json compact", Evidence: "show fleet"},
		{Command: "show fleet divergence list | json compact", Evidence: "show fleet divergence list"},
		{Command: "show fleet divergence | limit name " + coverageHeldClient + " | json compact", Evidence: "show fleet divergence"},
		{Command: "show yang tree --commands | json compact", Evidence: "show yang tree"},
		{Command: "show yang tree --config | json compact", Evidence: "show yang tree"},
		{Command: "show yang completion --min-prefix 2 | json compact", Evidence: "show yang completion"},
		{Command: "show env list | json compact", Evidence: "show env list"},
		{Command: "show env get | limit name ze.cli.format | json compact", Evidence: "show env get"},
		{Command: "show env registered | json compact", Evidence: "show env registered"},
		{Command: "show plugin list | json compact", Evidence: "show plugin list"},
		{Command: "show plugin declarations | json compact", Evidence: "show plugin declarations"},
		{Command: "show plugin declarations config %s | json compact", Evidence: "show plugin declarations config"},
		{Command: "show plugin conformance run cat<%s | json compact", Evidence: "show plugin conformance run"},
		{Command: "show config cat | limit id pipe-local.conf | json compact", Evidence: "show config cat"},
		{Command: "show config fmt %s | json compact", Evidence: "show config fmt"},
		{Command: "show config graph %s | json compact", Evidence: "show config graph"},
		{Command: "show data cat --path %s | limit key meta/instance/name | json compact", Evidence: "show data cat"},
		{Command: "show yang doc --list | json compact", Evidence: "show yang doc"},
		{Command: "help command peer | json compact", Evidence: "help command"},
		{Command: "help ai cli | json compact", Evidence: "help ai"},
		{Command: "set debug module coverage.local flag f | json compact", Evidence: "set debug module"},
		{Command: "set debug timeout 90s | json compact", Evidence: "set debug timeout"},
		{Command: "set debug profile name p1 | json compact", Evidence: "set debug profile name"},
		{Command: "show debug profile | json compact", Evidence: "show debug profile"},
		{Command: "show debug profile | limit name default | json compact", Evidence: "show debug profile"},
		{Command: "set debug active name p1 | json compact", Evidence: "set debug active name"},
		{Command: "delete debug module coverage.local | json compact", Evidence: "delete debug module"},
		{Command: "delete debug profile name p1 | json compact", Evidence: "delete debug profile name"},
		{Command: "clear debug | json compact", Evidence: "clear debug"},
		{Command: "show diagnostic config-parse | json compact", Evidence: "show diagnostic"},
		{Command: "show skills | json compact", Evidence: "show skills"},
		{Command: "show skill | limit name ze | json compact", Evidence: "show skill"},
		{Command: "request wireguard keypair | json compact", Evidence: "request wireguard keypair"},
		{Command: "request support archive module version --output %s | json compact", Evidence: "request support archive"},
		{Command: "show bgp encode route 10.0.0.0/24 next-hop 192.168.1.1 | json compact", Evidence: "show bgp encode"},
		{Command: "show bgp decode %s | json compact", Evidence: "show bgp decode"},
		{Command: "doctor kernel-capabilities | json compact", Evidence: "doctor"},
		{Command: "show config activate file %s content %s | json compact", Evidence: "show config activate"},
		{Command: "show config deactivate file %s content %s | json compact", Evidence: "show config deactivate"},
		{Command: "show config environment-validation | json compact", Evidence: "show config environment-validation"},
		{Command: "show config fix-plan file %s | json compact", Evidence: "show config fix-plan"},
		{Command: "show config migrate file %s | json compact", Evidence: "show config migrate"},
		{Command: "show config replace file %s content %s | json compact", Evidence: "show config replace"},
		{Command: "show config set file %s content %s | json compact", Evidence: "show config set"},
		{Command: "show config source file %s | json compact", Evidence: "show config source"},
		{Command: "show config supplied activate content %s | json compact", Evidence: "show config supplied activate"},
		{Command: "show config supplied completion content %s context bgp | json compact", Evidence: "show config supplied completion"},
		{Command: "show config supplied deactivate content %s | json compact", Evidence: "show config supplied deactivate"},
		{Command: "show config supplied diff content %s | json compact", Evidence: "show config supplied diff"},
		{Command: "show config supplied dump content %s name caller-upload.conf | json compact", Evidence: "show config supplied dump"},
		{Command: "show config supplied fix-plan content %s name standalone-invalid.conf | json compact", Evidence: "show config supplied fix-plan"},
		{Command: "show config supplied fmt content %s name caller-upload.conf | json compact", Evidence: "show config supplied fmt"},
		{Command: "show config supplied graph content %s name caller-upload.conf | json compact", Evidence: "show config supplied graph"},
		{Command: "show config supplied migrate content %s name standalone-inspect.conf | json compact", Evidence: "show config supplied migrate"},
		{Command: "show config supplied replace content %s | json compact", Evidence: "show config supplied replace"},
		{Command: "show config supplied set content %s | json compact", Evidence: "show config supplied set"},
		{Command: "show config supplied source content %s name standalone-inspect.conf | json compact", Evidence: "show config supplied source"},
		{Command: "show config supplied validation content %s name caller-upload.conf | json compact", Evidence: "show config supplied validation"},
		{Command: "show data encode content %s capacity 20 | json compact", Evidence: "show data encode"},
		{Command: "show exabgp migration config content %s name caller-input.conf | json compact", Evidence: "show exabgp migration config"},
		{Command: "show exabgp migration environment content %s name caller-input.conf | json compact", Evidence: "show exabgp migration environment"},
		{Command: "show secret encode content %s | json compact", Evidence: "show secret encode"},
		{Command: "show secret decode content %s | json compact", Evidence: "show secret decode"},
		{Command: "thanks | json compact", Evidence: "thanks"},
		{Command: "thanks licence | limit name github.com/miekg/dns | json compact", Evidence: "thanks licence"},
	}
}

type commandResult struct {
	stdout []byte
	stderr []byte
}

func run(argv ...string) (commandResult, error) {
	return runEnvironment(os.Environ(), argv...)
}

func runEnvironment(environment []string, argv ...string) (commandResult, error) {
	command := exec.CommandContext(context.Background(), argv[0], argv[1:]...) // #nosec G204 -- this compiled test helper owns every executable and argument.
	command.Env = environment
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	return commandResult{stdout: stdout.Bytes(), stderr: stderr.Bytes()}, err
}

func require(condition bool, format string, args ...any) error {
	if condition {
		return nil
	}
	return fmt.Errorf(format, args...)
}

func writeFixture(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

func seedData(key, source string, args ...string) error {
	argv := append([]string{"ze", "data"}, args...)
	argv = append(argv, "write", key, source)
	result, err := run(argv...)
	if err != nil {
		return fmt.Errorf("runtime-store fixture %s: %w: %s%s", key, err, result.stdout, result.stderr)
	}
	return nil
}

// localAnswer is what one local command wrote through its pipe: the decoded
// JSON, the process exit code, and the raw streams a failure reports.
type localAnswer struct {
	payload any
	code    int
	result  commandResult
}

// localJSON runs one local command through a real pipe and answers its decoded
// JSON. An exit other than 0 is a failure.
func localJSON(command, evidence string, output io.Writer) (any, error) {
	answer, err := runLocalJSON(command, evidence)
	if err != nil {
		return nil, err
	}
	if answer.code != 0 {
		return nil, fmt.Errorf("%s exited %d, want 0: %s%s", command, answer.code, answer.result.stdout, answer.result.stderr)
	}
	if err := writeEvidence(output, evidence); err != nil {
		return nil, err
	}
	return answer.payload, nil
}

// runLocalJSON runs one local command through a real pipe and answers its JSON
// with its exit code. The caller MUST judge the code, then call writeEvidence.
// A command that never ran, was killed, or wrote no JSON is an error.
func runLocalJSON(command, evidence string) (localAnswer, error) {
	if evidence == "" || (command != evidence && !strings.HasPrefix(command, evidence+" ")) {
		return localAnswer{}, fmt.Errorf("invalid evidence %q for %q", evidence, command)
	}
	if !strings.Contains(command, "| ") {
		return localAnswer{}, fmt.Errorf("local command has no real pipe: %s", command)
	}
	result, err := run("ze", "cli", "-c", command)
	answer := localAnswer{result: result}
	if err != nil {
		exit, exited := errors.AsType[*exec.ExitError](err)
		if !exited {
			return localAnswer{}, fmt.Errorf("%s: %w: %s%s", command, err, result.stdout, result.stderr)
		}
		answer.code = exit.ExitCode()
		// A signal ended it, so it gave no verdict.
		if answer.code < 0 {
			return localAnswer{}, fmt.Errorf("%s: %w: %s%s", command, err, result.stdout, result.stderr)
		}
	}
	if err := json.Unmarshal(result.stdout, &answer.payload); err != nil {
		return localAnswer{}, fmt.Errorf("%s exited %d and did not answer JSON: %w: %s%s", command, answer.code, err, result.stdout, result.stderr)
	}
	return answer, nil
}

// writeEvidence records that a local command ran and its answer was accepted.
func writeEvidence(output io.Writer, evidence string) error {
	if _, err := fmt.Fprintln(output, Marker(evidence)); err != nil {
		return fmt.Errorf("write coverage evidence: %w", err)
	}
	return nil
}

func object(payload any) (map[string]any, bool) {
	value, ok := payload.(map[string]any)
	return value, ok
}

func rowObject(value any) (map[string]any, error) {
	row, ok := object(value)
	if !ok || row == nil {
		return nil, fmt.Errorf("row is not an object: %#v", value)
	}
	return row, nil
}

func validateRows(values []any, label string) error {
	for index, value := range values {
		if _, err := rowObject(value); err != nil {
			return fmt.Errorf("%s row %d: %w", label, index, err)
		}
	}
	return nil
}

func rows(payload any, key string) ([]any, error) {
	selected := payload
	if document, ok := object(payload); ok {
		selected = document[key]
	}
	values, ok := selected.([]any)
	if !ok {
		return nil, fmt.Errorf("%s is not a row list: %#v", key, selected)
	}
	if err := validateRows(values, key); err != nil {
		return nil, err
	}
	return values, nil
}

func exactObject(payload any, label string, keys ...string) (map[string]any, error) {
	document, ok := object(payload)
	if !ok {
		return nil, fmt.Errorf("%s is not an object: %#v", label, payload)
	}
	if len(document) != len(keys) {
		return nil, fmt.Errorf("%s fields = %v, want exactly %v", label, mapsKeys(document), keys)
	}
	for _, key := range keys {
		if _, exists := document[key]; !exists {
			return nil, fmt.Errorf("%s is missing %q: %#v", label, key, document)
		}
	}
	return document, nil
}

func mapsKeys(document map[string]any) []string {
	keys := make([]string, 0, len(document))
	for key := range document {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func validateCountDocument(payload any, expected int) error {
	document, err := exactObject(payload, "count document", "count", "pipe")
	if err != nil {
		return err
	}
	pipe, ok := document["pipe"].([]any)
	if !ok || len(pipe) != 1 {
		return fmt.Errorf("count pipe is not a one-step array: %#v", document["pipe"])
	}
	step, err := exactObject(pipe[0], "count pipe step", "op")
	if err != nil {
		return err
	}
	if document["count"] != float64(expected) || step["op"] != "count" {
		return fmt.Errorf("count metadata disagrees with %d rows: %#v", expected, payload)
	}
	return nil
}

func validateProtocolDocument(payload any) error {
	document, err := exactObject(payload, "schema protocol", "protocol", "version")
	if err != nil {
		return err
	}
	if document["protocol"] != "Hub Architecture" || document["version"] != "1.0" {
		return fmt.Errorf("schema protocol changed payload: %#v", payload)
	}
	return nil
}
func nested(document map[string]any, keys ...string) any {
	var value any = document
	for _, key := range keys {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[key]
	}
	return value
}

func anyRow(values []any, predicate func(map[string]any) bool) (bool, error) {
	if err := validateRows(values, "row list"); err != nil {
		return false, err
	}
	for _, value := range values {
		row, err := rowObject(value)
		if err != nil {
			return false, err
		}
		if predicate(row) {
			return true, nil
		}
	}
	return false, nil
}

func requireAnyRow(values []any, predicate func(map[string]any) bool, format string, args ...any) error {
	matched, err := anyRow(values, predicate)
	if err != nil {
		return err
	}
	return require(matched, format, args...)
}

func treeNodes(values []any) ([]map[string]any, error) {
	nodes := make([]map[string]any, 0, len(values))
	for _, value := range values {
		node, err := rowObject(value)
		if err != nil {
			return nil, fmt.Errorf("YANG tree: %w", err)
		}
		nodes = append(nodes, node)
		childrenValue, present := node["children"]
		if !present {
			continue
		}
		children, ok := childrenValue.([]any)
		if !ok {
			return nil, fmt.Errorf("YANG tree children are not an array: %#v", childrenValue)
		}
		descendants, err := treeNodes(children)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, descendants...)
	}
	return nodes, nil
}

func collisionAffected(values []any) (int, error) {
	total := 0
	for _, value := range values {
		row, err := rowObject(value)
		if err != nil {
			return 0, fmt.Errorf("completion collision: %w", err)
		}
		if maximum, _ := row["max-chars"].(float64); maximum < 2 {
			return 0, fmt.Errorf("completion ignored --min-prefix 2: %#v", row)
		}
		siblings, ok := row["siblings"].([]any)
		if !ok {
			return 0, fmt.Errorf("completion collision siblings are not an array: %#v", row)
		}
		for index, value := range siblings {
			sibling, err := rowObject(value)
			if err != nil {
				return 0, fmt.Errorf("completion collision sibling %d: %w", index, err)
			}
			name, ok := sibling["name"].(string)
			if !ok || name == "" {
				return 0, fmt.Errorf("completion collision sibling %d has no nonempty name: %#v", index, sibling)
			}
		}
		total += len(siblings)
	}
	return total, nil
}

var runMu sync.Mutex

// Run executes the complete local-data scenario in private cleanup-owned state.
func Run(output io.Writer) error {
	return inPrivateWorkspace(func(work string) error {
		return runScenario(output, work)
	})
}

func inPrivateWorkspace(scenario func(string) error) (result error) {
	runMu.Lock()
	defer runMu.Unlock()
	previousDirectory, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("record working directory: %w", err)
	}
	previousConfigDirectory, configDirectoryWasSet := os.LookupEnv("ZE_CONFIG_DIR")
	work, err := os.MkdirTemp("", "ze-local-data-coverage-")
	if err != nil {
		return fmt.Errorf("create private workspace: %w", err)
	}
	// os.Getwd falls back to the getcwd(2) syscall, which always answers the
	// kernel's canonical path. On macOS that resolves /var/folders/... to
	// /private/var/folders/..., so work must already be canonical here or
	// every comparison against a later os.Getwd() inside scenario disagrees
	// with the value this function handed out.
	work, err = filepath.EvalSymlinks(work)
	if err != nil {
		return fmt.Errorf("resolve private workspace: %w", err)
	}
	defer func() {
		var cleanupErrors []error
		if err := os.Chdir(previousDirectory); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("restore working directory: %w", err))
		}
		if configDirectoryWasSet {
			if err := os.Setenv("ZE_CONFIG_DIR", previousConfigDirectory); err != nil {
				cleanupErrors = append(cleanupErrors, fmt.Errorf("restore ZE_CONFIG_DIR: %w", err))
			}
		} else if err := os.Unsetenv("ZE_CONFIG_DIR"); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("restore ZE_CONFIG_DIR: %w", err))
		}
		if err := os.RemoveAll(work); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("remove private workspace: %w", err))
		}
		result = errors.Join(append([]error{result}, cleanupErrors...)...)
	}()
	if err := os.Chdir(work); err != nil {
		return fmt.Errorf("enter private workspace: %w", err)
	}
	if err := os.Setenv("ZE_CONFIG_DIR", work); err != nil {
		return fmt.Errorf("set ZE_CONFIG_DIR: %w", err)
	}
	// The runner exports the dotted spelling of the same variable for every
	// step (internal/test/runner/runner_exec.go, clientEnv), and setting both
	// ze.config.dir and ZE_CONFIG_DIR triggers doctor-env-key-overlap in
	// show config environment-validation; unsetting ze.config.dir leaves
	// ZE_CONFIG_DIR as the sole config-directory variable pointing at work
	// and restores any caller value on exit.
	previousDotted, dottedWasSet := os.LookupEnv(envConfigDirDotted)
	if err := os.Unsetenv(envConfigDirDotted); err != nil {
		return fmt.Errorf("unset %s: %w", envConfigDirDotted, err)
	}
	defer func() {
		var err error
		if dottedWasSet {
			err = os.Setenv(envConfigDirDotted, previousDotted)
		} else {
			err = os.Unsetenv(envConfigDirDotted)
		}
		if err != nil {
			result = errors.Join(result, fmt.Errorf("restore %s: %w", envConfigDirDotted, err))
		}
	}()
	// A data command never creates a live store (storage-1, owner decision 1:
	// storage.Create is called by ze init and ze start alone), so the
	// workspace holds one before the runtime-store keys are seeded.
	store, err := storage.Create(work)
	if err != nil {
		return fmt.Errorf("create the workspace live store: %w", err)
	}
	if err := store.Close(); err != nil {
		return fmt.Errorf("release the workspace live store: %w", err)
	}
	return scenario(work)
}

// blobContent runs a command whose answer is a command.Blob through
// `| json compact` and answers the text the envelope carried. The fixtures
// are text, so an encoding other than utf-8 is a defect in the answer.
func blobContent(command, evidence string, output io.Writer) (string, error) {
	payload, err := localJSON(command, evidence, output)
	if err != nil {
		return "", err
	}
	document, err := exactObject(payload, evidence, "blob")
	if err != nil {
		return "", err
	}
	return blobText(payload, document, evidence)
}

// pipedBlobContent runs a command whose answer is a command.Blob narrowed by
// one operation the command declares, through `| json compact`, and answers
// the text. The engine records a command-owned operation as a chain step
// (collectPipeMeta, internal/component/command/pipe.go), so the envelope holds
// exactly the blob and a pipe of that one step, op and argument as given.
func pipedBlobContent(command, evidence, op, argument string, output io.Writer) (string, error) {
	payload, err := localJSON(command, evidence, output)
	if err != nil {
		return "", err
	}
	document, err := exactObject(payload, evidence, "blob", "pipe")
	if err != nil {
		return "", err
	}
	pipe, isList := document["pipe"].([]any)
	if !isList || len(pipe) != 1 {
		return "", fmt.Errorf("%s pipe is not a one-step array: %#v", evidence, document["pipe"])
	}
	step, err := exactObject(pipe[0], evidence+" pipe step", "op", "arg")
	if err != nil {
		return "", err
	}
	if step["op"] != op || step["arg"] != argument {
		return "", fmt.Errorf("%s pipe step = %#v, want op %q with arg %q", evidence, step, op, argument)
	}
	return blobText(payload, document, evidence)
}

// blobText answers the utf-8 text of the blob in document, the envelope of
// payload.
func blobText(payload any, document map[string]any, evidence string) (string, error) {
	wire, err := exactObject(document["blob"], evidence+" blob", "content", "encoding")
	if err != nil {
		return "", err
	}
	if wire["encoding"] != "utf-8" {
		return "", fmt.Errorf("%s answered encoding %v for a text fixture: %#v", evidence, wire["encoding"], payload)
	}
	content, isText := wire["content"].(string)
	if !isText {
		return "", fmt.Errorf("%s answered no text content: %#v", evidence, payload)
	}
	return content, nil
}

// runBlobCommands covers the six commands that answer text or bytes as they
// are, and the help catalog beside them. Each content is checked against the
// fixture it was read from, so an answer of the wrong file, or of nothing, is
// refused.
func runBlobCommands(output io.Writer, configPath, blobPath string) error {
	stored, err := os.ReadFile(configPath) //nolint:gosec // G304: the fixture this scenario wrote
	if err != nil {
		return err
	}
	content, err := pipedBlobContent("show config cat | limit id pipe-local.conf | json compact",
		"show config cat", "limit", "id pipe-local.conf", output)
	if err != nil {
		return err
	}
	if err := require(content == string(stored), "show config cat answered %q, want the stored %q", content, stored); err != nil {
		return err
	}

	content, err = blobContent(fmt.Sprintf("show config fmt %s | json compact", configPath), "show config fmt", output)
	if err != nil {
		return err
	}
	if err := require(strings.Contains(content, "router-id 203.0.113.253") && strings.HasSuffix(content, "\n"),
		"show config fmt did not answer the formatted fixture: %q", content); err != nil {
		return err
	}

	content, err = blobContent(fmt.Sprintf("show config graph %s | json compact", configPath), "show config graph", output)
	if err != nil {
		return err
	}
	var graph map[string]any
	if err := json.Unmarshal([]byte(content), &graph); err != nil {
		return fmt.Errorf("show config graph content is not a JSON object: %w: %q", err, content)
	}

	content, err = pipedBlobContent(
		"show data cat --path "+blobPath+" | limit key meta/instance/name | json compact",
		"show data cat", "limit", "key meta/instance/name", output)
	if err != nil {
		return err
	}
	if err := require(content == "router-a", "show data cat answered %q, want the seeded router-a", content); err != nil {
		return err
	}

	content, err = blobContent("show yang doc --list | json compact", "show yang doc", output)
	if err != nil {
		return err
	}
	if err := require(strings.Contains(content, "show "), "show yang doc --list listed no command: %q", content); err != nil {
		return err
	}

	// The two help answers are generated from this binary's registries, so
	// the check is that each is the answer asked for: the catalog rows
	// filtered to peer, and the reference's cli section.
	if err := checkHelpCatalog(output); err != nil {
		return err
	}
	return checkHelpReference(output)
}

// checkHelpReference covers `help ai`, which answers its reference as data:
// `help ai cli` answers `{"command-reference":{...}}` narrowed to the cli
// section, so it holds the CLI commands and no rpc.
func checkHelpReference(output io.Writer) error {
	payload, err := localJSON("help ai cli | json compact", "help ai", output)
	if err != nil {
		return err
	}
	envelope, isObject := object(payload)
	if err := require(isObject, "help ai cli answered no object: %#v", payload); err != nil {
		return err
	}
	reference, isReference := object(envelope["command-reference"])
	if err := require(isReference, "help ai cli answered no command-reference: %#v", payload); err != nil {
		return err
	}
	commands, isList := reference["commands"].([]any)
	if err := require(isList && len(commands) > 0, "help ai cli answered no CLI command: %#v", reference); err != nil {
		return err
	}
	_, holdsRPCs := reference["rpcs"]
	return require(!holdsRPCs, "help ai cli answered rpcs, which only the api and dispatch sections carry: %#v", reference)
}

// checkHelpCatalog covers `help command`, which answers its catalog as rows:
// every row the filter kept holds the filter word in its path or summary.
//
// The handler answers `{"command-catalog":[...]}`, and the `| json` pipe
// unwraps a map of one key holding an array (command.applyJSON,
// unwrapSingleKeyArray), so what an operator reads is the row list itself.
// The check requires that list: the envelope key never reaches this route.
func checkHelpCatalog(output io.Writer) error {
	payload, err := localJSON("help command peer | json compact", "help command", output)
	if err != nil {
		return err
	}
	rows, isList := payload.([]any)
	if err := require(isList && len(rows) > 0, "help command peer answered no catalog rows: %#v", payload); err != nil {
		return err
	}
	for _, row := range rows {
		entry, isEntry := object(row)
		if !isEntry {
			return fmt.Errorf("help command peer answered a row that is not an object: %#v", row)
		}
		path, _ := entry["path"].(string)
		summary, _ := entry["short-help"].(string)
		text := strings.ToLower(path + " " + summary)
		if err := require(strings.Contains(text, "peer"), "help command peer kept a row without peer: %#v", entry); err != nil {
			return err
		}
	}
	return nil
}

func runScenario(output io.Writer, work string) error {

	configPath := filepath.Join(work, "pipe-local.conf")
	if err := writeFixture(configPath, "environment {\n    cli {\n        format {\n            default table;\n        }\n    }\n}\nbgp {\n    router-id 203.0.113.253;\n    session { asn { local 65000; } }\n}\n"); err != nil {
		return err
	}
	if err := writeFixture(configPath+".draft", "set environment cli format default json\n"); err != nil {
		return err
	}
	// The diff needs a second configuration that differs inside bgp{}: the
	// command resolves the BGP tree, so a difference anywhere else is invisible
	// to it. Both files carry the mandatory bgp values (router-id, session asn
	// local), so the difference is the router-id value.
	otherPath := filepath.Join(work, "pipe-local-other.conf")
	if err := writeFixture(otherPath, "bgp {\n    router-id 10.0.0.1;\n    session { asn { local 65000; } }\n}\n"); err != nil {
		return err
	}
	resolvedConfigPath, err := filepath.EvalSymlinks(configPath)
	if err != nil {
		return fmt.Errorf("resolve config fixture path: %w", err)
	}
	if err := seedData("file/active/pipe-local.conf", configPath); err != nil {
		return err
	}
	if err := seedData("file/active/pipe-local.conf.draft", configPath+".draft"); err != nil {
		return err
	}
	blobInput := filepath.Join(work, "router-name.txt")
	blobPath := filepath.Join(work, "pipe-local.zefs")
	if err := writeFixture(blobInput, "router-a"); err != nil {
		return err
	}
	if err := seedData("meta/instance/name", blobInput, "--path", blobPath); err != nil {
		return err
	}

	if err := runBlobCommands(output, configPath, blobPath); err != nil {
		return err
	}
	if err := runDebugCommands(output); err != nil {
		return err
	}
	if err := runToolCommands(output, work); err != nil {
		return err
	}
	if err := runBGPToolCommands(output); err != nil {
		return err
	}
	if err := runDoctorCommand(output); err != nil {
		return err
	}
	if err := runStandaloneCommands(output, work); err != nil {
		return err
	}

	payload, err := localJSON(fmt.Sprintf("show config dump %s | json compact", configPath), "show config dump", output)
	if err != nil {
		return err
	}
	document, _ := object(payload)
	if err := require(nested(document, "environment", "cli", "format", "default") == "table", "config dump lost environment cli format default table: %#v", payload); err != nil {
		return err
	}

	payload, err = localJSON(
		"show config diff pipe-local.conf pipe-local-other.conf | json compact", "show config diff", output)
	if err != nil {
		return err
	}
	document, err = exactObject(payload, "config diff", "added", "changed", "removed")
	if err != nil {
		return err
	}
	changed, _ := document["changed"].(map[string]any)
	routerID, _ := changed["router-id"].(map[string]any)
	if err := require(routerID["old"] == "203.0.113.253" && routerID["new"] == "10.0.0.1",
		"config diff lost the router-id the second config changes: %#v", payload); err != nil {
		return err
	}

	payload, err = localJSON("show config validation pipe-local.conf | json compact", "show config validation", output)
	if err != nil {
		return err
	}
	document, _ = object(payload)
	if err := require(document["valid"] == true && document["path"] == "pipe-local.conf",
		"show config validation did not answer a verdict for the file it read: %#v", payload); err != nil {
		return err
	}

	payload, err = localJSON("show config history pipe-local.conf | json compact", "show config history", output)
	if err != nil {
		return err
	}
	values, err := rows(payload, "revisions")
	if err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		return row["revision"] == "draft" && row["state"] == "editing in progress"
	}, "config history lost the draft row: %#v", values); err != nil {
		return err
	}

	payload, err = localJSON("show config list | json compact", "show config list", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "configs")
	if err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		return row["source"] == "fs" && row["path"] == resolvedConfigPath
	}, "config list lost its filesystem row: %#v", values); err != nil {
		return err
	}

	payload, err = localJSON("show schema list | json compact", "show schema list", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "schemas")
	if err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		return row["module"] == "ze-fib-conf" && row["namespace"] == "ze.fib.conf"
	}, "schema list lost stripped-core ze-fib-conf: %#v", values); err != nil {
		return err
	}

	payload, err = localJSON("show schema methods | json compact", "show schema methods", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "methods")
	if err != nil {
		return err
	}
	invalidMethod, err := anyRow(values, func(row map[string]any) bool {
		return row["method"] == nil || row["method"] == "" || row["module"] == nil || row["module"] == ""
	})
	if err != nil {
		return err
	}
	if err := require(len(values) > 0 && !invalidMethod, "schema methods did not return method/module rows: %#v", values); err != nil {
		return err
	}

	for _, one := range []struct{ command, evidence, key string }{
		{commandShowSchemaEvents, commandShowSchemaEvents, "events"},
		{commandShowSchemaHandlers, commandShowSchemaHandlers, "handlers"},
	} {
		raw, runErr := localJSON(one.command+" | json compact", one.evidence, output)
		if runErr != nil {
			return runErr
		}
		entries, rowsErr := rows(raw, one.key)
		if rowsErr != nil {
			return rowsErr
		}
		payload, err = localJSON(one.command+" | count | json compact", one.evidence, output)
		if err != nil {
			return err
		}
		if err := validateCountDocument(payload, len(entries)); err != nil {
			return fmt.Errorf("%s: %w", one.evidence, err)
		}
	}
	payload, err = localJSON("show schema protocol | json compact", "show schema protocol", output)
	if err != nil {
		return err
	}
	if err := validateProtocolDocument(payload); err != nil {
		return err
	}

	payload, err = localJSON(fmt.Sprintf("show data list --path %s | json compact", blobPath), "show data list", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "keys")
	if err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		return row["key"] == "meta/instance/name"
	}, "data list lost the written key: %#v", values); err != nil {
		return err
	}
	payload, err = localJSON("show data registered | json compact", "show data registered", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "patterns")
	if err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		return row["pattern"] == "meta/instance/name" && row["description"] == "Router instance name"
	}, "data registered lost the instance-name contract: %#v", values); err != nil {
		return err
	}
	payload, err = localJSON("show data check --path "+blobPath+" | json compact", "show data check", output)
	if err != nil {
		return err
	}
	verdict, isVerdict := payload.(map[string]any)
	if err := require(isVerdict, "data check answered %T, want the verdict document", payload); err != nil {
		return err
	}
	if err := require(verdict["corrupt-entries"] == float64(0) && verdict["history-checked"] == true,
		"data check did not answer a clean verdict for the seeded store: %#v", verdict); err != nil {
		return err
	}
	if err := require(verdict["entries"] != float64(0), "data check counted no entry in the seeded store: %#v", verdict); err != nil {
		return err
	}
	// No daemon runs in the private workspace, so the answer is the store's
	// alone and says so: the workspace store holds no managed flag.
	payload, err = localJSON("show fleet | json compact", "show fleet", output)
	if err != nil {
		return err
	}
	fleet, isFleet := payload.(map[string]any)
	if err := require(isFleet, "fleet status answered %T, want the status document", payload); err != nil {
		return err
	}
	if err := require(fleet["managed"] == false && fleet["frozen"] == false && fleet["diverged"] == false,
		"fleet status did not answer an unmanaged device for the workspace store: %#v", fleet); err != nil {
		return err
	}
	if err := require(fleet["daemon-answered"] == false && fleet["client"] == "no-daemon",
		"fleet status did not say that no daemon answered: %#v", fleet); err != nil {
		return err
	}

	if err := runDivergenceCommands(output, work); err != nil {
		return err
	}

	if err := runThanksCommands(output); err != nil {
		return err
	}

	commandTree, err := localJSON("show yang tree --commands | json compact", "show yang tree", output)
	if err != nil {
		return err
	}
	configTree, err := localJSON("show yang tree --config | json compact", "show yang tree", output)
	if err != nil {
		return err
	}
	commandValues, ok := commandTree.([]any)
	if !ok {
		return fmt.Errorf("yang command tree is not a list: %#v", commandTree)
	}
	configValues, ok := configTree.([]any)
	if !ok {
		return fmt.Errorf("yang config tree is not a list: %#v", configTree)
	}
	commandNodes, err := treeNodes(commandValues)
	if err != nil {
		return fmt.Errorf("yang command tree: %w", err)
	}
	configNodes, err := treeNodes(configValues)
	if err != nil {
		return fmt.Errorf("yang config tree: %w", err)
	}
	if err := require(len(commandNodes) > 0 && !slices.ContainsFunc(commandNodes, func(node map[string]any) bool { return node["source"] == "config" }), "yang --commands leaked a config-only node"); err != nil {
		return err
	}
	if err := require(len(configNodes) > 0 && !slices.ContainsFunc(configNodes, func(node map[string]any) bool { return node["source"] == "command" }), "yang --config leaked a command-only node"); err != nil {
		return err
	}
	commandBytes, _ := json.Marshal(commandTree)
	configBytes, _ := json.Marshal(configTree)
	if err := require(!bytes.Equal(commandBytes, configBytes), "the two YANG filters selected the same tree"); err != nil {
		return err
	}

	payload, err = localJSON("show yang completion --min-prefix 2 | json compact", "show yang completion", output)
	if err != nil {
		return err
	}
	document, _ = object(payload)
	values, err = rows(payload, "collisions")
	if err != nil {
		return err
	}
	totalAffected, err := collisionAffected(values)
	if err != nil {
		return err
	}
	summary, _ := document["summary"].(map[string]any)
	if err := require(len(values) > 0 && summary["total-groups"] == float64(len(values)) && summary["total-affected"] == float64(totalAffected), "completion summary disagrees with its rows: %#v", payload); err != nil {
		return err
	}

	payload, err = localJSON("show env list | json compact", "show env list", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "variables")
	if err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		_, current := row["current"]
		return row["key"] == envKeyCLIFormat && current
	}, "env list lost ze.cli.format effective data"); err != nil {
		return err
	}
	payload, err = localJSON("show env get | limit name ze.cli.format | json compact", "show env get", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "variables")
	if err != nil {
		return err
	}
	var selected map[string]any
	if len(values) == 1 {
		selected, err = rowObject(values[0])
		if err != nil {
			return err
		}
	}
	current, hasCurrent := selected["current"]
	if err := require(selected["key"] == envKeyCLIFormat && hasCurrent, "env get returned the wrong row: %#v (current=%#v)", values, current); err != nil {
		return err
	}
	payload, err = localJSON("show env registered | json compact", "show env registered", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "variables")
	if err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		_, current := row["current"]
		return row["key"] == envKeyCLIFormat && !current
	}, "env registered leaked or lost declaration data"); err != nil {
		return err
	}

	payload, err = localJSON("show plugin list | json compact", "show plugin list", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "plugins")
	if err != nil {
		return err
	}
	// The system RIB plugin is in every build: it carries no feature tag, so a
	// binary without it is a binary this walk was never run against.
	if err := requireAnyRow(values, func(row map[string]any) bool {
		description, ok := row["description"].(string)
		return row["name"] == pluginNameRIB && ok && description != ""
	}, "show plugin list lost the system RIB row or its description"); err != nil {
		return err
	}
	// Every row carries the setup outcome its plugin's own init() recorded, so
	// a plugin that recorded nothing reads as "unknown" rather than as a row
	// with an empty cell. An empty or "invalid" outcome is the silence this
	// join exists to remove, so it fails the walk.
	for _, value := range values {
		row, rowErr := rowObject(value)
		if rowErr != nil {
			return rowErr
		}
		name, hasName := row["name"].(string)
		outcome, hasOutcome := row["outcome"].(string)
		if err := require(hasName && name != "", "show plugin list row has no name: %#v", value); err != nil {
			return err
		}
		if err := require(hasOutcome && outcome != "" && outcome != "invalid",
			"show plugin list row %q carries outcome %#v", name, row["outcome"]); err != nil {
			return err
		}
	}

	payload, err = localJSON("show plugin declarations | json compact", "show plugin declarations", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "declarations")
	if err != nil {
		return err
	}
	// With no config file named, every row comes from a compiled-in
	// registration, so the RIB row the list above found is here too and reads
	// as internal.
	if err := requireAnyRow(values, func(row map[string]any) bool {
		return row["name"] == pluginNameRIB && row["kind"] == "internal"
	}, "show plugin declarations lost the system RIB row: %#v", values); err != nil {
		return err
	}
	// The state is what says whether an empty declaration means the plugin
	// declares nothing, so a row that carries a command and does not read
	// "declared" is the ambiguity that field exists to remove. At least one row
	// carries a declaration: a binary whose registrations never reached the
	// answer returns rows that all read "declared-none", and every one of them
	// is a well-formed row.
	declaredCommands := 0
	for _, value := range values {
		row, rowErr := rowObject(value)
		if rowErr != nil {
			return rowErr
		}
		name, hasName := row["name"].(string)
		if err := require(hasName && name != "", "show plugin declarations row has no name: %#v", value); err != nil {
			return err
		}
		commands, _ := row["commands"].([]any)
		pipes, _ := row["pipes"].([]any)
		if len(commands) == 0 && len(pipes) == 0 {
			if err := require(row["state"] == "declared-none",
				"show plugin declarations row %q declares nothing under state %#v", name, row["state"]); err != nil {
				return err
			}
			continue
		}
		if err := require(row["state"] == "declared",
			"show plugin declarations row %q declares %d commands and %d pipes under state %#v",
			name, len(commands), len(pipes), row["state"]); err != nil {
			return err
		}
		declaredCommands += len(commands)
	}
	if err := require(declaredCommands > 0, "no row carried a command: the compiled-in declarations did not reach the answer"); err != nil {
		return err
	}

	// One external plugin whose run command names no binary. The row it
	// produces is one no compiled-in registration can answer, so a command that
	// ignored the path fails here instead of passing on the in-tree rows.
	//
	// `ze cli -c` answers this command in its own process, with no daemon, and
	// the config reader runs the program there in declare mode: the row says it
	// could not be started and why (declarationRowOf,
	// internal/component/plugin/declarations.go).
	pluginConfigPath := filepath.Join(work, "pipe-local-plugin.conf")
	if err := writeFixture(pluginConfigPath, "bus {\n    endpoint pipe-local-absent {\n        external {\n            run \"/no/such/ze-plugin\"\n        }\n        encoding json\n    }\n}\n"); err != nil {
		return err
	}
	payload, err = localJSON(
		"show plugin declarations config "+pluginConfigPath+" | json compact",
		"show plugin declarations config", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "declarations")
	if err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		reason, hasReason := row["reason"].(string)
		return row["name"] == "pipe-local-absent" && row["kind"] == "external" &&
			row["state"] == "unstartable" && hasReason && reason != ""
	}, "show plugin declarations config lost the external plugin the file declares, or did not say its program could not be started: %#v", values); err != nil {
		return err
	}
	// The config form answers the plugins this binary carries as well as the
	// ones the file names, so the row the command above found is still here.
	if err := requireAnyRow(values, func(row map[string]any) bool {
		return row["name"] == pluginNameRIB
	}, "show plugin declarations config dropped the compiled-in rows: %#v", values); err != nil {
		return err
	}

	// The program the checker starts is `cat` reading a file that holds the
	// declaration line the protocol's own writer produces. `ze cli -c` splits
	// a command on white space, so the run string is one word: the shell reads
	// `cat<file` as cat with its input redirected.
	// The command is the path of a ze:command node of the module the
	// declaration brings, or the commands-are-nodes row would fail.
	commands := []rpc.CommandDecl{{Name: "show pipe-local answer"}}
	module := externalyang.FixtureCommands("pipe-local", commands, map[string]externalyang.FixtureNode{
		"show pipe-local answer": {Summary: "Show the answer."},
	})
	var declarationLine bytes.Buffer
	if err := rpc.WriteDeclaration(&declarationLine, &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        commands,
		Schemas:         []rpc.SchemaDecl{{Module: module.Name, Namespace: module.Namespace, YANGText: module.Text}},
	}); err != nil {
		return fmt.Errorf("write the conformance declaration: %w", err)
	}
	declarationPath := filepath.Join(work, "pipe-local-declaration.line")
	if err := writeFixture(declarationPath, declarationLine.String()); err != nil {
		return err
	}
	// localJSON refuses an exit other than 0, so an answer here already says
	// no row failed. The rows below say the program was really started and its
	// declaration really judged, and that a behavior nobody judged stays a row.
	payload, err = localJSON(
		"show plugin conformance run cat<"+declarationPath+" | json compact",
		"show plugin conformance run", output)
	if err != nil {
		return err
	}
	values, err = rows(payload, "checks")
	if err != nil {
		return err
	}
	for _, check := range []string{"program-starts", "declaration-line", "protocol-version"} {
		if err := requireAnyRow(values, func(row map[string]any) bool {
			return row["check"] == check && row["verdict"] == "pass"
		}, "show plugin conformance run did not pass the check %s for a conforming program: %#v", check, values); err != nil {
			return err
		}
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		reason, hasReason := row["reason"].(string)
		return row["check"] == "schema" && row["verdict"] == "not-judged" && hasReason && reason != ""
	}, "show plugin conformance run lost the row of a behavior it does not judge: %#v", values); err != nil {
		return err
	}

	savePath := filepath.Join(work, "local-save.ndjson")
	result, err := run("ze", "cli", "-c", "show env get | limit name ze.cli.format | ndjson | save "+savePath)
	if err != nil {
		return fmt.Errorf("local save: %w: %s%s", err, result.stdout, result.stderr)
	}
	saved, err := os.ReadFile(savePath) //nolint:gosec // G304: savePath is the scratch file this function just told ze to write
	if err != nil {
		return err
	}
	if err := require(bytes.Equal(saved, result.stdout), "local save bytes differ: file=%q shown=%q", saved, result.stdout); err != nil {
		return err
	}
	info, err := os.Stat(savePath)
	if err != nil {
		return err
	}
	if err := require(info.Mode().Perm() == 0o600, "local save mode=%04o, want 0600", info.Mode().Perm()); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(output, CompletionMarker); err != nil {
		return fmt.Errorf("write coverage completion: %w", err)
	}
	return nil
}

// runThanksCommands covers the two credits commands. The work asserted is
// github.com/miekg/dns, the module spec-thanks-third-party-credits AC-1 names
// as linked by the shipped ze: the list holds its row with a recorded licence,
// and the licence document narrowed to it by the declared `limit name`
// operation holds its copyright line, copied from
// vendor/github.com/miekg/dns/LICENSE.
// The `| json` pipe unwraps the list's one key, so the rows arrive as the
// list itself.
func runThanksCommands(output io.Writer) error {
	payload, err := localJSON("thanks | json compact", "thanks", output)
	if err != nil {
		return err
	}
	values, isList := payload.([]any)
	if err := require(isList && len(values) > 0, "thanks answered no rows: %#v", payload); err != nil {
		return err
	}
	if err := validateRows(values, "thanks"); err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		licence, hasLicence := row["licence"].(string)
		return row["name"] == "github.com/miekg/dns" && hasLicence && licence != "" && licence != "not recorded"
	}, "thanks lost the row of github.com/miekg/dns or its licence: %#v", values); err != nil {
		return err
	}
	content, err := pipedBlobContent("thanks licence | limit name github.com/miekg/dns | json compact", "thanks licence",
		"limit", "name github.com/miekg/dns", output)
	if err != nil {
		return err
	}
	return require(strings.Contains(content, "Copyright (c) 2009, The Go Authors. Extensions copyright (c) 2011, Miek Gieben."),
		"thanks licence | limit name github.com/miekg/dns answered no copyright line of the work: %q", content)
}

// runDivergenceCommands seeds the workspace store with the configuration a hub
// serves coverageHeldClient and the copy that client holds, whose edit added a
// secret, and runs both divergence views over it. The workspace has no
// configuration of its own, so no server block declares the client: the list
// reports the copy as orphaned. Neither answer carries the secret.
func runDivergenceCommands(output io.Writer, work string) error {
	const secret = "coverage-held-token-of-32-characters"
	served := "environment {\n    cli {\n        format {\n            default table;\n        }\n    }\n}\n"
	held := "environment {\n    cli {\n        format {\n            default table;\n        }\n    }\n" +
		"    api-server {\n        token \"" + secret + "\";\n    }\n}\n"
	record, err := json.Marshal(struct {
		Version    string    `json:"version"`
		Config     []byte    `json:"config"`
		ReceivedAt time.Time `json:"received-at"`
	}{fleet.VersionHash([]byte(held)), []byte(held), time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)})
	if err != nil {
		return fmt.Errorf("encode the held configuration fixture: %w", err)
	}
	recordPath := filepath.Join(work, "held-record.json")
	servedPath := filepath.Join(work, "served-client.conf")
	if err := writeFixture(recordPath, string(record)); err != nil {
		return err
	}
	if err := writeFixture(servedPath, served); err != nil {
		return err
	}
	if err := seedData(managedhub.HeldRecordKey(coverageHeldClient), recordPath); err != nil {
		return err
	}
	if err := seedData("file/active/"+managedhub.ClientConfigKey(coverageHeldClient), servedPath); err != nil {
		return err
	}

	payload, err := localJSON("show fleet divergence list | json compact", "show fleet divergence list", output)
	if err != nil {
		return err
	}
	values, err := rows(payload, "clients")
	if err != nil {
		return err
	}
	if err := requireAnyRow(values, func(row map[string]any) bool {
		return row["client"] == coverageHeldClient && row["declared"] == false &&
			row["device-version"] == fleet.VersionHash([]byte(held)) && row["hub-version"] == fleet.VersionHash([]byte(served))
	}, "divergence list lost the orphaned held copy: %#v", values); err != nil {
		return err
	}

	command := "show fleet divergence | limit name " + coverageHeldClient + " | json compact"
	payload, err = localJSON(command, "show fleet divergence", output)
	if err != nil {
		return err
	}
	detail, isDetail := object(payload)
	if err := require(isDetail && detail["client"] == coverageHeldClient && detail["diff-available"] == true &&
		detail["change-count"] == float64(1),
		"divergence show did not answer the one change of the held copy: %#v", payload); err != nil {
		return err
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode the divergence show: %w", err)
	}
	return require(!strings.Contains(string(encoded), secret) && strings.Contains(string(encoded), config.SecretDataPlaceholder),
		"divergence show did not mask the held secret: %s", encoded)
}
