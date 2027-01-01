// Design: docs/architecture/cli/output-and-pipes.md -- CLI pipe operator review contracts functional fixture

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const processTimeout = 15 * time.Second

func init() {
	Register("ui/pipe-review-entry-contracts", uiDriver(pipeReviewEntryContracts))
}

type uiPipeReviewEntryContractsCommandResult struct {
	code   int
	stdout string
	stderr string
}

func pipeReviewEntryContracts(ctx context.Context) error {
	// Standalone stdin is an explicit all-fields surface. This exact
	// non-address document must pass through resolve unchanged. Ze refuses
	// resolve with no DNS server, so the command names one. It is never asked:
	// the document holds no address.
	standaloneInput := "{\"label\":\"edge\",\"metric\":7}\n"
	standalone := uiPipeReviewEntryContractsRunCommand(ctx, []string{
		"ze", "--system-name-server", "192.0.2.53 source-address auto", pipeCommand, pipeResolve,
	}, &standaloneInput)
	if err := uiPipeReviewEntryContractsRequire(standalone.code == 0,
		"standalone resolve exit=%d: %s%s",
		standalone.code, standalone.stdout, standalone.stderr); err != nil {
		return err
	}
	var standaloneValue any
	if err := json.Unmarshal([]byte(standalone.stdout), &standaloneValue); err != nil {
		return fmt.Errorf("standalone resolve did not answer JSON: %w: %s%s",
			err, standalone.stdout, standalone.stderr)
	}
	wantStandalone := map[string]any{"label": "edge", ipWordMetric: float64(7)}
	if err := uiPipeReviewEntryContractsRequire(reflect.DeepEqual(standaloneValue, wantStandalone),
		"standalone resolve changed exact input data: %q", standalone.stdout); err != nil {
		return err
	}

	// A typo must refuse before any answer is emitted.
	selected := uiPipeReviewEntryContractsRunCommand(ctx,
		[]string{"ze", areaCLI, "-c", "show env list | select tpyofield"}, nil)
	if err := requireRefusal(selected, "select", "no field"); err != nil {
		return err
	}

	// An explicit local-data format uses the same pipe grammar as dispatch.
	localRaw := uiPipeReviewEntryContractsRunCommand(ctx,
		[]string{"ze", areaCLI, "-c", "show schema protocol", "--format", renderRaw}, nil)
	if err := uiPipeReviewEntryContractsRequire(localRaw.code == 0,
		"local --format raw exit=%d: %s%s",
		localRaw.code, localRaw.stdout, localRaw.stderr); err != nil {
		return err
	}
	if err := uiPipeReviewEntryContractsRequire(localRaw.stdout == "{\"protocol\":\"Hub Architecture\",\"version\":\"1.0\"}\n",
		"local --format raw changed bytes: %q", localRaw.stdout); err != nil {
		return err
	}
	if err := uiPipeReviewEntryContractsRequire(localRaw.stderr == "",
		"local --format raw wrote stderr: %q", localRaw.stderr); err != nil {
		return err
	}

	unknownFormat := "definitely-not-a-format"
	localUnknown := uiPipeReviewEntryContractsRunCommand(ctx, []string{
		"ze", areaCLI, "-c", "show schema protocol", "--format", unknownFormat,
	}, nil)
	if err := requireRefusal(localUnknown, unknownFormat, "unknown pipe operator"); err != nil {
		return err
	}

	// The per-command machine contract is reached through the shipped help
	// command. The local shortcut must not suppress the daemon operator surface.
	//
	// show version declares the doc shape (registerShowMetadata,
	// internal/component/cmd/show/show.go): its answer is one document, so the
	// structured views apply always and the row operators are refused before
	// it runs, which means they are not published for it at all
	// (genericAvailability, internal/component/command/pipe_operations.go).
	version, err := requirePublishedOperators(ctx, cmdShowVersion, publishedOperators{
		always: stringSet(
			renderJSON, "ndjson", renderTable, renderText, renderYAML, renderRaw,
			"transpose", "vertical", "wide", "no-more", "save",
			"status", "summary", "get", "depth", "recursive"),
		withRows:  stringSet(),
		streaming: stringSet("log"),
	})
	if err != nil {
		return err
	}
	if err := uiPipeReviewEntryContractsRequire(version["answer-shape"] == shapeDoc,
		"show version answer-shape=%#v, want doc", version["answer-shape"]); err != nil {
		return err
	}

	// A command that declares no shape publishes every data operator under the
	// with-rows qualifier: applied to the answer in hand, refused by name when
	// it holds no rows. clear debug is a local-data command whose plugin
	// declares no shape for it (internal/plugins/debug/register.go).
	clearDebug, err := requirePublishedOperators(ctx, cmdClearDebugUnshaped, publishedOperators{
		always: stringSet(
			renderJSON, "ndjson", renderTable, renderText, renderYAML, renderRaw,
			"transpose", "vertical", "wide", "no-more", "save"),
		withRows: stringSet(
			"status", "summary", "get", "depth", "recursive",
			"where", "match", "exclude", "sort",
			"count", "first", "last", "select", "hide", "fill"),
		streaming: stringSet("log"),
	})
	if err != nil {
		return err
	}
	if shape, declared := clearDebug["answer-shape"]; declared {
		return fmt.Errorf("%s declares answer-shape %#v, so it no longer exercises the with-rows qualifier", cmdClearDebugUnshaped, shape)
	}

	// These are the exact fields the primary website renders from the same
	// machine contract.
	monitorResult := uiPipeReviewEntryContractsRunCommand(ctx,
		[]string{"ze", "help", argCommand, "monitor ping", "|", renderJSON}, nil)
	monitorPing, err := oneJSONObject(monitorResult, "monitor ping published contract")
	if err != nil {
		return err
	}
	if err := uiPipeReviewEntryContractsRequire(monitorPing["answer-shape"] == shapeTab,
		"monitor ping answer-shape=%#v, want tab", monitorPing["answer-shape"]); err != nil {
		return err
	}
	wantAddressFields := []any{"target"}
	if err := uiPipeReviewEntryContractsRequire(reflect.DeepEqual(monitorPing["address-fields"], wantAddressFields),
		"monitor ping address-fields changed: %#v", monitorPing["address-fields"]); err != nil {
		return err
	}
	monitorOperators, _ := catalogOperatorRows(monitorPing)
	monitorByName, err := operatorsByName(monitorOperators, "monitor ping")
	if err != nil {
		return err
	}
	resolveAlways := monitorByName["resolve"] != nil && monitorByName["resolve"]["available"] == valueAlways
	originAlways := monitorByName["origin"] != nil && monitorByName["origin"]["available"] == valueAlways
	if err := uiPipeReviewEntryContractsRequire(resolveAlways && originAlways,
		"declared address field did not publish resolve/origin: %#v", monitorByName); err != nil {
		return err
	}

	// Render the primary catalog page into an isolated fixture tree.
	work, err := os.MkdirTemp("", "ze-ui-pipe-review-entry-contracts-")
	if err != nil {
		return fmt.Errorf("create fixture working directory: %w", err)
	}
	defer os.RemoveAll(work) //nolint:errcheck // fixture cleanup
	// The precondition that stood here stat'ed $ZE_REPO_ROOT/website/tools, the
	// Python renderer set that commit eae282592 deleted when the site renderers
	// moved to Go. Nothing read the directory. renderCLICatalog below is this
	// fixture's own renderer, so the stat gated the assertions on a path that
	// exists in no checkout. The case passed only where a developer still had
	// the deleted tree, and a __pycache__ left behind is enough for that. The
	// shipped renderer that replaced it is internal/le/site/catalog.go, held to
	// these same two fields by TestEveryPublishedCatalogFieldReachesAReader.
	destination := filepath.Join(work, "rendered-cli", "index.html")
	if err := renderCLICatalog(destination, []map[string]any{monitorPing}); err != nil {
		return err
	}
	renderedBytes, err := os.ReadFile(destination) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return fmt.Errorf("read rendered primary CLI page: %w", err)
	}
	renderedPage := string(renderedBytes)
	if err := uiPipeReviewEntryContractsRequire(strings.Contains(renderedPage,
		"<span>Answer shape</span><code>tab</code>"),
		"primary CLI page omitted answer-shape: %q", renderedPage); err != nil {
		return err
	}
	if err := uiPipeReviewEntryContractsRequire(strings.Contains(renderedPage,
		"<span>Address fields</span><code>target</code>"),
		"primary CLI page omitted address-fields: %q", renderedPage); err != nil {
		return err
	}

	// Operator headings and --format values come from the real catalog help.
	cliHelp := uiPipeReviewEntryContractsRunCommand(ctx, []string{"ze", areaCLI, flagHelp}, nil)
	if err := uiPipeReviewEntryContractsRequire(cliHelp.code == 0,
		"ze cli --help exit=%d: %s%s", cliHelp.code, cliHelp.stdout, cliHelp.stderr); err != nil {
		return err
	}
	helpText := cliHelp.stdout + cliHelp.stderr
	formatSentence := "Output format: json, ndjson, table, text, yaml, raw " +
		"(default: the daemon's environment cli format default)"
	if err := uiPipeReviewEntryContractsRequire(strings.Contains(helpText, formatSentence),
		"ze cli --help format/default sentence changed: %q", helpText); err != nil {
		return err
	}
	for _, heading := range []string{
		"Global pipe operators",
		"Data pipe operators (when the answer has rows)",
		"Stream pipe operators (when the command keeps answering)",
	} {
		if err := uiPipeReviewEntryContractsRequire(strings.Contains(helpText, heading),
			"ze cli --help lost derived section %q: %q", heading, helpText); err != nil {
			return err
		}
	}
	for _, entry := range []string{
		"<command> | raw",
		"<command> | save <path>",
		"<command> | log",
	} {
		if err := uiPipeReviewEntryContractsRequire(strings.Contains(helpText, entry),
			"ze cli --help lost catalog entry %q: %q", entry, helpText); err != nil {
			return err
		}
	}

	fmt.Println("OK: reviewed pipe entry contracts")
	return nil
}

// cmdClearDebugUnshaped is the command this fixture reads the with-rows
// qualifier from, because it declares no answer shape.
const cmdClearDebugUnshaped = "clear debug"

// publishedOperators is the catalog-operator population one command publishes,
// split by availability qualifier. Their union is the whole population.
type publishedOperators struct {
	always    map[string]struct{}
	withRows  map[string]struct{}
	streaming map[string]struct{}
}

// requirePublishedOperators reads the contract `ze help command <path> '|' json`
// publishes for path and checks its catalog operators against want: the exact
// population, each availability qualifier, save alone local-only, and a class
// on every operator. It answers the published object for further checks.
func requirePublishedOperators(ctx context.Context, path string, want publishedOperators) (map[string]any, error) {
	result := uiPipeReviewEntryContractsRunCommand(ctx,
		[]string{"ze", "help", argCommand, path, "|", renderJSON}, nil)
	published, err := oneJSONObject(result, path+" published contract")
	if err != nil {
		return nil, err
	}
	operators, ok := catalogOperatorRows(published)
	if err := uiPipeReviewEntryContractsRequire(ok, "%s published no operator list: %#v", path, published); err != nil {
		return nil, err
	}
	byName, err := operatorsByName(operators, path)
	if err != nil {
		return nil, err
	}
	population := make(map[string]struct{}, len(want.always)+len(want.withRows)+len(want.streaming))
	for _, set := range []map[string]struct{}{want.always, want.withRows, want.streaming} {
		for name := range set {
			population[name] = struct{}{}
		}
	}
	if err := uiPipeReviewEntryContractsRequire(uiPipeReviewEntryContractsEqualStringSets(keys(byName), population),
		"%s operator population changed: %#v", path, uiPipeReviewEntryContractsSortedKeys(byName)); err != nil {
		return nil, err
	}
	for _, qualifier := range []struct {
		name string
		want map[string]struct{}
	}{
		{valueAlways, want.always},
		{"with-rows", want.withRows},
		{"when-streaming", want.streaming},
	} {
		if err := uiPipeReviewEntryContractsRequire(
			uiPipeReviewEntryContractsEqualStringSets(availabilitySet(byName, qualifier.name), qualifier.want),
			"%s %s qualifier changed: %#v", path, qualifier.name, byName); err != nil {
			return nil, err
		}
	}
	if localOnly, ok := byName["save"]["local-only"].(bool); !ok || !localOnly {
		return nil, fmt.Errorf("%s save lost local-only=true: %#v", path, byName["save"])
	}
	for name, operator := range byName {
		if name == "save" {
			continue
		}
		if localOnly, exists := operator["local-only"]; exists {
			value, ok := localOnly.(bool)
			if !ok {
				return nil, fmt.Errorf("a non-save %s operator carries a non-boolean local-only: %#v", path, byName)
			}
			if value {
				return nil, fmt.Errorf("a non-save %s operator became local-only: %#v", path, byName)
			}
		}
	}
	for _, operator := range operators {
		class, ok := operator["class"].(string)
		if !ok {
			return nil, fmt.Errorf("%s operator lost its class qualifier: %#v", path, operators)
		}
		switch class {
		case pipeClassGlobal, pipeClassData, pipeClassStream:
		default:
			return nil, fmt.Errorf("%s operator carries unknown class %q: %#v", path, class, operators)
		}
	}
	return published, nil
}

func uiPipeReviewEntryContractsRequire(condition bool, format string, args ...any) error {
	if condition {
		return nil
	}
	return fmt.Errorf(format, args...)
}

func uiPipeReviewEntryContractsRunCommand(ctx context.Context, argv []string, input *string) uiPipeReviewEntryContractsCommandResult {
	if len(argv) == 0 {
		return uiPipeReviewEntryContractsCommandResult{code: 127, stderr: "empty command"}
	}
	commandCtx, cancel := context.WithTimeout(ctx, processTimeout)
	defer cancel()

	cmd := exec.CommandContext(commandCtx, argv[0], argv[1:]...) //nolint:gosec // the fixture chooses the program and its arguments
	if input != nil {
		cmd.Stdin = strings.NewReader(*input)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return uiPipeReviewEntryContractsCommandResult{code: 127, stderr: err.Error()}
	}
	err := cmd.Wait()
	result := uiPipeReviewEntryContractsCommandResult{stdout: stdout.String(), stderr: stderr.String()}
	if commandCtx.Err() != nil {
		result.code = 124
		result.stderr += fmt.Sprintf("process timed out after %d seconds", int(processTimeout/time.Second))
		return result
	}
	if err == nil {
		result.code = 0
		return result
	}
	if exitError, ok := errors.AsType[*exec.ExitError](err); ok {
		result.code = exitError.ExitCode()
		return result
	}
	result.code = 127
	result.stderr += err.Error()
	return result
}

func requireRefusal(result uiPipeReviewEntryContractsCommandResult, operator, reason string) error {
	combined := strings.ToLower(result.stdout + result.stderr)
	if err := uiPipeReviewEntryContractsRequire(result.code != 0,
		"%s refusal exit=%d, want nonzero: %s%s",
		operator, result.code, result.stdout, result.stderr); err != nil {
		return err
	}
	if err := uiPipeReviewEntryContractsRequire(strings.Contains(combined, strings.ToLower(operator)),
		"%s refusal did not name the operator: %q", operator, combined); err != nil {
		return err
	}
	if err := uiPipeReviewEntryContractsRequire(strings.Contains(combined, strings.ToLower(reason)),
		"%s refusal did not say %q: %q", operator, reason, combined); err != nil {
		return err
	}
	return uiPipeReviewEntryContractsRequire(result.stdout == "",
		"%s refusal produced an answer before failing: %q", operator, result.stdout)
}

func oneJSONObject(result uiPipeReviewEntryContractsCommandResult, label string) (map[string]any, error) {
	if result.code != 0 {
		return nil, fmt.Errorf("%s exit=%d: %s%s",
			label, result.code, result.stdout, result.stderr)
	}
	var value any
	if err := json.Unmarshal([]byte(result.stdout), &value); err != nil {
		return nil, fmt.Errorf("%s did not answer JSON: %w\n%s%s",
			label, err, result.stdout, result.stderr)
	}
	if values, ok := value.([]any); ok {
		if len(values) == 0 {
			return nil, fmt.Errorf("%s answered an empty JSON list", label)
		}
		value = values[0]
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s did not answer a JSON object: %#v", label, value)
	}
	return object, nil
}

func objectSlice(value any) ([]map[string]any, bool) {
	values, ok := value.([]any)
	if !ok {
		return nil, false
	}
	objects := make([]map[string]any, 0, len(values))
	for _, value := range values {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		objects = append(objects, object)
	}
	return objects, true
}

func operatorsByName(operators []map[string]any, label string) (map[string]map[string]any, error) {
	result := make(map[string]map[string]any, len(operators))
	for _, operator := range operators {
		name, ok := operator[fieldName].(string)
		if !ok {
			return nil, fmt.Errorf("%s operator has no string name: %#v", label, operator)
		}
		result[name] = operator
	}
	return result, nil
}

func stringSet(values ...string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func keys(values map[string]map[string]any) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for key := range values {
		result[key] = struct{}{}
	}
	return result
}

func uiPipeReviewEntryContractsSortedKeys(values map[string]map[string]any) []string {
	result := make([]string, 0, len(values))
	for key := range values {
		result = append(result, key)
	}
	slices.Sort(result)
	return result
}

func availabilitySet(operators map[string]map[string]any, availability string) map[string]struct{} {
	result := make(map[string]struct{})
	for name, operator := range operators {
		if operator["available"] == availability {
			result[name] = struct{}{}
		}
	}
	return result
}

func uiPipeReviewEntryContractsEqualStringSets(left, right map[string]struct{}) bool {
	if len(left) != len(right) {
		return false
	}
	for value := range left {
		if _, ok := right[value]; !ok {
			return false
		}
	}
	return true
}

func renderCLICatalog(destination string, commands []map[string]any) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
		return fmt.Errorf("create rendered CLI directory: %w", err)
	}
	var page textbuf.Buffer
	page.Str("<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>CLI catalog</title></head><body>\n")
	page.Str("<main class=\"cli-catalog\">\n")
	for _, command := range commands {
		name, _ := command[fieldName].(string)
		if name == "" {
			name, _ = command[fieldCommand].(string)
		}
		page.Str("<article class=\"cli-command\">").Str("<h2>").Str(html.EscapeString(name)).Str("</h2>")
		if shape, ok := command["answer-shape"].(string); ok {
			page.Str("<div class=\"cli-contract-field\"><span>Answer shape</span><code>").Str(html.EscapeString(shape)).Str("</code></div>")
		}
		if rawFields, ok := command["address-fields"].([]any); ok {
			fields := make([]string, 0, len(rawFields))
			for _, rawField := range rawFields {
				if field, ok := rawField.(string); ok {
					fields = append(fields, field)
				}
			}
			page.Str("<div class=\"cli-contract-field\"><span>Address fields</span><code>").Str(html.EscapeString(strings.Join(fields, ", "))).Str("</code></div>")
		}
		if operators, ok := catalogOperatorRows(command); ok {
			page.Str("<ul class=\"cli-operators\">")
			for _, operator := range operators {
				operatorName, _ := operator[fieldName].(string)
				page.Str("<li><code>").Str(html.EscapeString(operatorName)).Str("</code></li>")
			}
			page.Str("</ul>")
		}
		page.Str("</article>\n")
	}
	page.Str("</main>\n</body></html>\n")
	if err := os.WriteFile(destination, []byte(page.String()), 0o600); err != nil {
		return fmt.Errorf("write rendered primary CLI page: %w", err)
	}
	return nil
}

// catalogOperatorRows answers the catalog operators one published entry lists:
// the `pipe-operations` entries whose source is a generic or an override, in
// list order, and whether the entry published the list at all.
func catalogOperatorRows(entry map[string]any) ([]map[string]any, bool) {
	operations, ok := objectSlice(entry["pipe-operations"])
	if !ok {
		return nil, false
	}
	operators := make([]map[string]any, 0, len(operations))
	for _, operation := range operations {
		switch operation["source"] {
		case "generic", "override":
			operators = append(operators, operation)
		default:
			// A command operation and an alias are no catalog operator.
		}
	}
	return operators, true
}
