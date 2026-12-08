package testdeployment

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// fixtureComposeProof is a proof over a recording Docker client, with its
// project files set as Run sets them.
func fixtureComposeProof(t *testing.T, recorder *argvRecorder, image string, breakVolume bool) *composeProof {
	t.Helper()
	proof, err := newComposeProof("/checkout", interoplab.NewFixtureDocker(recorder), image, breakVolume, false, nil)
	if err != nil {
		t.Fatalf("newComposeProof: %v", err)
	}
	proof.project.Files = []string{"/checkout/deploy/docker/compose.yaml", "/checkout/tmp/evidence/compose-x/override.yaml"}
	return proof
}

// VALIDATES: the override changes only what a shared daemon forces: the image
// reference, the published ports (one loopback SSH port the daemon picks), and
// owner labels; the counterfactual alone drops the volume mount.
// PREVENTS: a proof that publishes the fixed 179 and 2222 another session holds,
// or a counterfactual that silently still mounts the store.
func TestComposeOverrideReplacesOnlyImagePortsAndLabels(t *testing.T) {
	proof := fixtureComposeProof(t, &argvRecorder{}, "", false)
	text, err := proof.override()
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	for _, want := range []string{
		`image: "ze-compose-proof:` + proof.project.Name + `"`,
		"pull_policy: never",
		"ports: !override\n      - \"127.0.0.1::2222/tcp\"\n",
		`"ze.lab.kind": "container"`,
		`"ze.lab.kind": "network"`,
		"\nvolumes:\n  ze-data:\n    labels:\n",
		`"ze.lab.kind": "volume"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("override lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "179/tcp") || strings.Contains(text, "179:179") {
		t.Errorf("override publishes port 179:\n%s", text)
	}
	if strings.Contains(text, "\n    volumes:") {
		t.Errorf("override touches volumes outside the counterfactual:\n%s", text)
	}

	broken := fixtureComposeProof(t, &argvRecorder{}, "", true)
	text, err = broken.override()
	if err != nil {
		t.Fatalf("counterfactual override: %v", err)
	}
	if !strings.Contains(text, "    volumes: !reset []\n") {
		t.Errorf("counterfactual override keeps the volume mount:\n%s", text)
	}
	if strings.Contains(text, "\nvolumes:") || strings.Contains(text, `"ze.lab.kind": "volume"`) {
		t.Errorf("counterfactual override labels a volume it mounts nowhere:\n%s", text)
	}
}

// composeStepNames answers the names of a proof's journey, in order.
func composeStepNames(proof *composeProof) []string {
	steps := proof.steps()
	names := make([]string, 0, len(steps))
	for _, step := range steps {
		names = append(names, step.name)
	}
	return names
}

// VALIDATES: the journey's steps run in the guide's order, and break-commit
// inserts its overwrite between remove-container and second-start alone, so
// every step before second-login is the ordinary journey.
// PREVENTS: a commit counterfactual that fails before the persistence
// assertion, which is what left second-login never seen red.
func TestComposeStepOrder(t *testing.T) {
	journey := []string{"build", "init", "import", "first-start", "first-login", "edit-commit",
		"remove-container", "second-start", "second-login"}
	if got := composeStepNames(fixtureComposeProof(t, &argvRecorder{}, "", false)); !slices.Equal(got, journey) {
		t.Errorf("steps = %v, want %v", got, journey)
	}
	broken := fixtureComposeProof(t, &argvRecorder{}, "", false)
	broken.breakCommit = true
	want := []string{"build", "init", "import", "first-start", "first-login", "edit-commit",
		"remove-container", "break-commit", "second-start", "second-login"}
	if got := composeStepNames(broken); !slices.Equal(got, want) {
		t.Errorf("break-commit steps = %v, want %v", got, want)
	}
}

// VALIDATES: break-commit's overwrite is the guide's `run --rm -T ze config
// import --yes --name ze.conf -`, which replaces the stored ze.conf whole.
// PREVENTS: an overwrite that targets another config, so the committed change
// survives and the counterfactual passes.
func TestComposeBreakCommitReimportsTheSeed(t *testing.T) {
	recorder := &argvRecorder{}
	proof, err := newComposeProof(filepath.Join("..", "..", "..", ".."), interoplab.NewFixtureDocker(recorder), "img", false, true, nil)
	if err != nil {
		t.Fatalf("newComposeProof: %v", err)
	}
	proof.project.Files = []string{"/checkout/deploy/docker/compose.yaml"}
	if _, err := proof.overwriteCommit(t.Context(), &ComposeReport{}); err != nil {
		t.Fatalf("overwriteCommit: %v", err)
	}
	if len(recorder.commands) != 1 {
		t.Fatalf("overwrite ran %d commands, want 1: %v", len(recorder.commands), recorder.commands)
	}
	got := strings.Join(recorder.commands[0], " ")
	if !strings.HasSuffix(got, " run --rm --no-TTY ze config import --yes --name ze.conf -") {
		t.Errorf("overwrite argv = %q", got)
	}
}

// VALIDATES: a store volume an earlier run left is named in the report with
// what it holds and its removal command, and nothing is removed.
// PREVENTS: a killed run's credential hash and host key outliving it unseen,
// or a proof that deletes an operator's store on its own.
func TestComposeNamesEarlierRunsVolumes(t *testing.T) {
	const earlier = "ze-compose-ab12cd34_ze-data"
	recorder := earlierVolumeRecorder(t, earlier, "ze-compose-ab12cd34")
	proof := fixtureComposeProof(t, recorder, "img", false)
	report := ComposeReport{}
	proof.noticeEarlierVolumes(t.Context(), &report)
	if len(report.EarlierVolumes) != 1 {
		t.Fatalf("earlier volumes = %v, want one notice", report.EarlierVolumes)
	}
	for _, want := range []string{earlier, "interrupted earlier run", "hashed operator credential", "SSH host key", "Fix: `docker volume rm " + earlier + "`"} {
		if !strings.Contains(report.EarlierVolumes[0], want) {
			t.Errorf("notice %q lacks %q", report.EarlierVolumes[0], want)
		}
	}
	for _, argv := range recorder.commands {
		if slices.Contains(argv, "rm") {
			t.Errorf("the notice removed something: %v", argv)
		}
	}
}

// earlierVolumeRecorder answers the marker listing with volume, its inspect
// with the fixture owner's labels for project (an owner the fixture judge
// finds gone), and every other listing with nothing.
func earlierVolumeRecorder(t *testing.T, volume, project string) *argvRecorder {
	t.Helper()
	labels, err := json.Marshal(interoplab.FixtureComposeVolumeLabels(project))
	if err != nil {
		t.Fatalf("marshal labels: %v", err)
	}
	return &argvRecorder{answer: func(argv []string) (interoplab.ProcessResult, error) {
		joined := strings.Join(argv, " ")
		switch {
		case joined == "docker volume ls --quiet --filter label=ze.lab=1":
			return interoplab.ProcessResult{Stdout: volume + "\n"}, nil
		case strings.HasPrefix(joined, "docker volume inspect"):
			return interoplab.ProcessResult{Stdout: string(labels) + "\n"}, nil
		}
		return interoplab.ProcessResult{}, nil
	}}
}

// VALIDATES: a volume that may belong to a proof running now is named with
// no removal command.
// PREVENTS: a notice whose fix deletes a concurrent run's unmounted store
// between its down and its second up.
func TestComposeMaybeLiveVolumeNamesNoRemoval(t *testing.T) {
	notice := composeEarlierVolumeNotice(interoplab.ComposeProofVolume{
		Name: "ze-compose-ab12cd34_ze-data", State: interoplab.ComposeVolumeMaybeLive, Reason: "its owner is running",
	})
	if strings.Contains(notice, "docker volume rm") || strings.Contains(notice, "Fix:") {
		t.Errorf("a possibly live volume's notice names a removal: %q", notice)
	}
	if !strings.Contains(notice, "may belong to a Compose proof running now") || !strings.Contains(notice, "its owner is running") {
		t.Errorf("notice %q does not say the volume may be in use, and why", notice)
	}
}

// VALIDATES: break-volume with break-commit is refused with the usage code,
// and each alone, or neither, is admitted.
// PREVENTS: a combined run whose import failure hides the commit
// counterfactual, read as proof that second-login can go red.
func TestComposeRefusesCombinedCounterfactuals(t *testing.T) {
	if code := refuseCombinedCounterfactuals(true, true); code != composeUsageExit {
		t.Errorf("combined switches answered %d, want %d", code, composeUsageExit)
	}
	for _, alone := range [][2]bool{{false, false}, {true, false}, {false, true}} {
		if code := refuseCombinedCounterfactuals(alone[0], alone[1]); code != 0 {
			t.Errorf("switches %v answered %d, want 0", alone, code)
		}
	}
}

// VALIDATES: a supplied image runs under its own reference and is never built.
func TestComposeOverrideRunsTheSuppliedImage(t *testing.T) {
	const image = "sha256:89bb701df87656a0c9901e3377b4d19b08fa3c5c46d21f180ebce60a47d23391"
	proof := fixtureComposeProof(t, &argvRecorder{}, image, false)
	text, err := proof.override()
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	if !strings.Contains(text, `image: "`+image+`"`) {
		t.Errorf("override does not run %s:\n%s", image, text)
	}
	if proof.builtImage() != "" {
		t.Errorf("builtImage = %q for a supplied image, want none", proof.builtImage())
	}
	recorder := &argvRecorder{}
	proof = fixtureComposeProof(t, recorder, image, false)
	if _, err := proof.build(t.Context(), &ComposeReport{}); err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(recorder.commands) != 0 {
		t.Errorf("a supplied image ran docker: %v", recorder.commands)
	}
}

// VALIDATES: teardown removes the project's containers, network and volume by
// project name, then the image a tree build tagged, and lists what the project
// label still names. A supplied image is never removed.
// PREVENTS: a teardown that prunes, removes another run's objects, or deletes
// the preview image it was handed.
func TestComposeTeardownRemovesOnlyWhatTheRunCreated(t *testing.T) {
	for _, supplied := range []string{"", "ze-preview-deployment:preview-x"} {
		recorder := &argvRecorder{}
		proof := fixtureComposeProof(t, recorder, supplied, false)
		report := ComposeReport{}
		proof.teardown(t.Context(), &report)
		if len(report.LeftBehind) != 0 {
			t.Errorf("image %q: left behind %v with a clean daemon", supplied, report.LeftBehind)
		}
		joined := make([]string, 0, len(recorder.commands))
		for _, argv := range recorder.commands {
			joined = append(joined, strings.Join(argv, " "))
		}
		prefix := "docker compose --project-name " + proof.project.Name +
			" --file /checkout/deploy/docker/compose.yaml --file /checkout/tmp/evidence/compose-x/override.yaml"
		if joined[0] != prefix+" down --remove-orphans --volumes" {
			t.Errorf("first teardown command = %q", joined[0])
		}
		removesImage := slices.ContainsFunc(joined, func(line string) bool { return strings.HasPrefix(line, "docker image rm") })
		if supplied == "" && !slices.Contains(joined, "docker image rm ze-compose-proof:"+proof.project.Name) {
			t.Errorf("a tree build's image is not removed: %v", joined)
		}
		if supplied != "" && removesImage {
			t.Errorf("the supplied image is removed: %v", joined)
		}
		for _, object := range []string{"docker ps --all", "docker volume ls", "docker network ls"} {
			want := object + " --quiet --filter label=com.docker.compose.project=" + proof.project.Name
			if !slices.Contains(joined, want) {
				t.Errorf("teardown does not list %q: %v", want, joined)
			}
		}
		for _, line := range joined {
			if strings.Contains(line, "prune") || strings.Contains(line, "--rmi") {
				t.Errorf("teardown ran %q", line)
			}
		}
	}
}

// VALIDATES: an object the project label still names after teardown is named
// with the command that removes it, and fails a run that otherwise passed.
func TestComposeTeardownNamesWhatIsLeftBehind(t *testing.T) {
	recorder := &argvRecorder{answer: func(argv []string) (interoplab.ProcessResult, error) {
		if len(argv) > 2 && argv[1] == "volume" && argv[2] == "ls" {
			return interoplab.ProcessResult{Stdout: "ze-compose-x_ze-data\n"}, nil
		}
		return interoplab.ProcessResult{}, nil
	}}
	proof := fixtureComposeProof(t, recorder, "img", false)
	report := ComposeReport{}
	proof.teardown(t.Context(), &report)
	want := "volume ze-compose-x_ze-data. Fix: `docker volume rm ze-compose-x_ze-data`"
	if !slices.Contains(report.LeftBehind, want) {
		t.Errorf("left behind = %v, want %q", report.LeftBehind, want)
	}
}

// VALIDATES: a supplied image the daemon does not hold is refused before any
// project object exists, with the command that loads a preview export.
func TestComposeRefusesAnAbsentSuppliedImage(t *testing.T) {
	const image = "sha256:absent"
	recorder := &argvRecorder{answer: func(argv []string) (interoplab.ProcessResult, error) {
		return interoplab.ProcessResult{ExitCode: 1, Stderr: "Error: No such image: " + image}, nil
	}}
	proof := fixtureComposeProof(t, recorder, image, false)
	err := proof.requireSuppliedImage(t.Context())
	if err == nil {
		t.Fatal("an absent image was accepted")
	}
	for _, want := range []string{image, "Fix: load the preview export", "docker load --input", "docker tag sha256:<id> ze-local:preview", "image ze-local:preview"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q lacks %q", err, want)
		}
	}
}

// VALIDATES: the one-off runs are the guide's `run --rm` with no terminal, and
// ze init reads its answers from standard input.
func TestComposeInitRunsTheGuideCommand(t *testing.T) {
	recorder := &argvRecorder{}
	proof := fixtureComposeProof(t, recorder, "img", false)
	if _, err := proof.initStore(t.Context(), &ComposeReport{}); err != nil {
		t.Fatalf("initStore: %v", err)
	}
	got := strings.Join(recorder.commands[0], " ")
	if !strings.HasSuffix(got, " run --rm --no-TTY ze init") {
		t.Errorf("init argv = %q", got)
	}
}

// VALIDATES: the project names are run-unique and valid Compose names, and the
// operator password is never the same twice.
func TestComposeProjectsAreRunUnique(t *testing.T) {
	first := fixtureComposeProof(t, &argvRecorder{}, "", false)
	second := fixtureComposeProof(t, &argvRecorder{}, "", false)
	if first.project.Name == second.project.Name {
		t.Errorf("two runs share project %s", first.project.Name)
	}
	if !strings.HasPrefix(first.project.Name, interoplab.ComposeProjectPrefix) {
		t.Errorf("project %s lacks %s, so the orphan cleanup would never sweep its volume",
			first.project.Name, interoplab.ComposeProjectPrefix)
	}
	if first.password == second.password {
		t.Error("two runs share a password")
	}
	if err := interoplab.NewFixtureDocker(&argvRecorder{}).ComposeDown(t.Context(), first.project, true); err != nil {
		t.Errorf("project name %s refused: %v", first.project.Name, err)
	}
	bad := interoplab.ComposeProject{Name: "Ze Compose", Files: []string{"f"}}
	err := interoplab.NewFixtureDocker(&argvRecorder{}).ComposeDown(t.Context(), bad, true)
	if err == nil || !strings.Contains(err.Error(), "use lowercase letters") {
		t.Errorf("an invalid project name answered %v", err)
	}
}

// VALIDATES: the running-configuration oracle reads a leaf, an absent leaf
// and refuses a shape it cannot read rather than answering "absent".
func TestComposeLeafAt(t *testing.T) {
	cases := []struct {
		document string
		value    string
		present  bool
		fails    bool
	}{
		{`{"environment":{"log":{"level":"warn"}}}`, "warn", true, false},
		{`{"environment":{"ssh":{"enabled":true}}}`, "", false, false},
		{`{"environment":"flat"}`, "", false, true},
		{`{"environment":{"log":{"level":3}}}`, "", true, true},
		{`not json`, "", false, true},
	}
	for _, tc := range cases {
		value, present, err := leafAt([]byte(tc.document), composeEditPath)
		if (err != nil) != tc.fails || value != tc.value || present != tc.present {
			t.Errorf("leafAt(%s) = %q, %v, %v", tc.document, value, present, err)
		}
	}
}

// VALIDATES: the verdict line a pass prints is the one AC-5 quotes, and a
// counterfactual failure says it was one.
func TestComposeVerdict(t *testing.T) {
	if got := (ComposeReport{Proven: true}).Verdict(); got != composePassLine {
		t.Errorf("pass verdict = %q", got)
	}
	got := ComposeReport{BreakVolume: true, Reason: "import: no store"}.Verdict()
	if got != "DEPLOYMENT-COMPOSE: FAIL (counterfactual: no volume mounted) import: no store" {
		t.Errorf("fail verdict = %q", got)
	}
	got = ComposeReport{BreakCommit: true, Reason: "second-login: not the committed warn"}.Verdict()
	if got != "DEPLOYMENT-COMPOSE: FAIL (counterfactual: committed change overwritten) second-login: not the committed warn" {
		t.Errorf("break-commit verdict = %q", got)
	}
}

type stubComposeRun struct {
	report ComposeReport
	err    error
}

func (s stubComposeRun) Run(context.Context) (ComposeReport, error) { return s.report, s.err }

// VALIDATES: only a proven run answers 0.
func TestComposeExitCode(t *testing.T) {
	if _, code := runCompose(t.Context(), stubComposeRun{report: ComposeReport{Proven: true}}); code != 0 {
		t.Errorf("proven run answered %d", code)
	}
	if _, code := runCompose(t.Context(), stubComposeRun{report: ComposeReport{Reason: "x"}}); code != 1 {
		t.Errorf("disproved run answered %d", code)
	}
	if _, code := runCompose(t.Context(), stubComposeRun{err: errors.New("no docker")}); code != 1 {
		t.Errorf("unstarted run answered %d", code)
	}
}

// VALIDATES: AC-5's static half. deploy/docker/compose.yaml mounts its named volume at
// the ZE_CONFIG_DIR every step uses, runs bare `start`, publishes the ports the
// Docker guide documents, adds no capability, and lifts the memlock limit; the
// guide's plain-Docker form states the same settings.
// PREVENTS: init and the daemon choosing different store paths (spec R-2), or
// the guide documenting a port, mount or privilege the Compose file lacks.
func TestComposeFileMatchesTheDockerGuide(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	raw, err := os.ReadFile(filepath.Join(root, "deploy", "docker", "compose.yaml"))
	if err != nil {
		t.Fatalf("read compose.yaml: %v", err)
	}
	var file struct {
		Services map[string]struct {
			Hostname    string            `yaml:"hostname"`
			Command     []string          `yaml:"command"`
			Environment map[string]string `yaml:"environment"`
			Ports       []string          `yaml:"ports"`
			Volumes     []string          `yaml:"volumes"`
			CapAdd      []string          `yaml:"cap_add"`
			Privileged  bool              `yaml:"privileged"`
			NetworkMode string            `yaml:"network_mode"`
			Ulimits     map[string]struct {
				Soft int `yaml:"soft"`
				Hard int `yaml:"hard"`
			} `yaml:"ulimits"`
		} `yaml:"services"`
		Volumes map[string]any `yaml:"volumes"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatalf("parse compose.yaml: %v", err)
	}
	service, ok := file.Services[composeService]
	if !ok {
		t.Fatalf("compose.yaml declares no %s service", composeService)
	}
	store := service.Environment["ZE_CONFIG_DIR"]
	if store != "/etc/ze" {
		t.Errorf("ZE_CONFIG_DIR = %q, want /etc/ze", store)
	}
	if !slices.Contains(service.Volumes, "ze-data:"+store) {
		t.Errorf("volumes %v do not mount ze-data at ZE_CONFIG_DIR %s", service.Volumes, store)
	}
	if _, declared := file.Volumes["ze-data"]; !declared {
		t.Error("ze-data is not a top-level named volume")
	}
	if !slices.Equal(service.Command, []string{"start"}) {
		t.Errorf("command = %v, want bare start", service.Command)
	}
	if service.Hostname != "ze" {
		t.Errorf("hostname = %q, want ze (the instance name init keeps)", service.Hostname)
	}
	if !slices.Equal(service.Ports, []string{"179:179", "127.0.0.1:2222:2222"}) {
		t.Errorf("ports = %v, want BGP 179 and loopback SSH 2222", service.Ports)
	}
	if len(service.CapAdd) != 0 || service.Privileged || service.NetworkMode != "" {
		t.Errorf("BGP-only role takes extra privilege: cap_add %v, privileged %v, network_mode %q",
			service.CapAdd, service.Privileged, service.NetworkMode)
	}
	if memlock := service.Ulimits["memlock"]; memlock.Soft != -1 || memlock.Hard != -1 {
		t.Errorf("memlock = %+v, want -1/-1", memlock)
	}

	guide, err := os.ReadFile(filepath.Join(root, "docs", "guide", "docker.md"))
	if err != nil {
		t.Fatalf("read the Docker guide: %v", err)
	}
	for _, want := range []string{
		"-e ZE_CONFIG_DIR=/etc/ze -v ze-data:/etc/ze",
		"--ulimit memlock=-1",
		"-p 179:179 -p 127.0.0.1:2222:2222 ze:local start",
		"Compose publishes SSH on the host's loopback port `2222`, and BGP on port `179`.",
	} {
		if !strings.Contains(string(guide), want) {
			t.Errorf("the Docker guide no longer states %q", want)
		}
	}
}
