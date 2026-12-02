// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: sources.go -- exact source bytes shared by compilation and hashing.

package yangglue

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/le/derived"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	compiledFileName  = "compiled.go"
	registerFileName  = "register.go"
	corePackageName   = "coreyang"
	schemaPackageName = "yang"
)

type compiledTarget struct {
	directory   string
	packageName string
}

type compiledOutput struct {
	target       compiledTarget
	modules      []*model.Module
	dependencies []string
}

// WriteCompiled validates the whole source snapshot before publishing any of
// its compiled Go or hashes. The checkout's derived-artifact lock serializes
// writers from the snapshot through publication of the manifest, which is
// written after the Go files. This entry is called by generation commands.
func WriteCompiled(root string) (WriteReport, error) {
	var report WriteReport
	err := derived.WithLock(root, func() error {
		var err error
		report, err = writeCompiled(root)
		return err
	})
	return report, err
}

func writeCompiled(root string) (WriteReport, error) {
	files, dirs, err := deriveCompiled(root)
	if err != nil {
		return WriteReport{}, err
	}
	obsolete, err := obsoleteCacheFiles(root, files)
	if err != nil {
		return WriteReport{}, err
	}
	return publishCompiled(root, files, dirs, obsolete)
}

func publishCompiled(root string, files []glue, dirs int, obsolete []string) (WriteReport, error) {
	report := WriteReport{Dirs: dirs}
	var changed []derived.File
	for _, file := range files {
		current, err := os.ReadFile(file.path) //nolint:gosec // the generator owns its derived paths
		if err == nil {
			if bytes.Equal(current, file.want) {
				continue
			}
			if filepath.Base(file.path) == registerFileName {
				if !bytes.HasPrefix(current, []byte(generatedHeader)) {
					if err := verifyGeneratedRegistration(root, file.path); err != nil {
						return WriteReport{}, err
					}
				}
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return WriteReport{}, err
		}
		if err := os.MkdirAll(filepath.Dir(file.path), 0o750); err != nil {
			return WriteReport{}, err
		}
		changed = append(changed, derived.File{Path: file.path, Content: file.want})
		report.Written = append(report.Written, relativeTo(root, file.path))
	}
	for _, path := range obsolete {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			return WriteReport{}, fmt.Errorf("remove obsolete compiled YANG %s: %w", path, err)
		}
	}
	if err := derived.WriteAtomicAll(changed); err != nil {
		return WriteReport{}, err
	}
	return report, nil
}

// CheckCompiled checks the generated Go and manifest bytes without writing.
func CheckCompiled(root string) (CheckReport, error) {
	files, dirs, err := deriveCompiled(root)
	if err != nil {
		return CheckReport{}, err
	}
	inventory, err := discoverSourceInventory(root)
	if err != nil {
		return CheckReport{}, err
	}
	actual, err := compiledArtifacts(root, inventory)
	if err != nil {
		return CheckReport{}, err
	}
	report := checkGlue(root, files, dirs)
	obsolete := extraCompiledArtifacts(compiledOutputPaths(root, files), actual)
	report.Stale = append(report.Stale, obsolete...)
	slices.Sort(report.Stale)
	report.Stale = slices.Compact(report.Stale)
	return report, nil
}

func deriveCompiled(root string) ([]glue, int, error) {
	snapshot, sourceErr := readSourceSnapshot(root)
	if snapshot == nil {
		return nil, 0, sourceErr
	}
	inputs, closureErr := compileInputs(snapshot)
	if err := errors.Join(sourceErr, closureErr); err != nil {
		return nil, 0, err
	}
	if len(snapshot.files()) == 0 {
		return nil, 0, nil
	}
	compilerInputs, err := compilerInputDigests(root)
	if err != nil {
		return nil, 0, err
	}
	modulePath, err := lepath.Module(root)
	if err != nil {
		return nil, 0, err
	}
	files, dirs, err := renderCompiledGo(root, modulePath, snapshot, inputs)
	if err != nil {
		return nil, 0, err
	}
	currentCompilerInputs, err := compilerInputDigests(root)
	if err != nil {
		return nil, 0, err
	}
	if changed := changedSourcePaths(compilerInputs, currentCompilerInputs); len(changed) != 0 {
		return nil, 0, fmt.Errorf("YANG compiler inputs changed during generation: %s", strings.Join(changed, ", "))
	}
	manifest, err := renderCompiledManifest(snapshot, inputs, compilerInputs, compiledArtifactHashes(root, files))
	if err != nil {
		return nil, 0, err
	}
	files = append(files, glue{path: filepath.Join(root, compiledManifestPath), want: manifest})
	return files, dirs, nil
}

func renderCompiledGo(root, modulePath string, snapshot *sourceSnapshot, inputs map[string][]*sourceFile) ([]glue, int, error) {
	targets := compiledTargets(root, snapshot)
	modules, err := compileDaemonModules(snapshot)
	if err != nil {
		return nil, 0, err
	}
	outputs, err := collectCompiledOutputs(root, modulePath, modules, targets, inputs)
	if err != nil {
		return nil, 0, err
	}
	var files []glue
	dirs := len(outputs)
	for _, output := range outputs {
		data, err := renderCompiledSource(output.target.packageName, modulePath, output.modules)
		if err != nil {
			return nil, 0, err
		}
		registration, err := renderCompiledRegistration(output.target.packageName, modulePath, output.modules, output.dependencies)
		if err != nil {
			return nil, 0, err
		}
		files = append(files,
			glue{path: filepath.Join(output.target.directory, compiledFileName), want: data},
			glue{path: filepath.Join(output.target.directory, registerFileName), want: registration},
		)
	}
	if snapshot.migration != nil {
		migration, err := renderCompiledMigration(root, modulePath, snapshot, targets, inputs)
		if err != nil {
			return nil, 0, err
		}
		files = append(files, migration...)
		dirs++
	}
	return files, dirs, nil
}

func compiledTargets(root string, snapshot *sourceSnapshot) map[string]compiledTarget {
	targets := make(map[string]compiledTarget)
	for _, pkg := range snapshot.packages {
		for _, source := range pkg.files {
			targets[source.path] = compiledTarget{directory: pkg.path, packageName: schemaPackageName}
		}
	}
	core := coreSchemaPackagePath(root)
	for _, source := range snapshot.bootstrap {
		targets[source.path] = compiledTarget{directory: core, packageName: corePackageName}
	}
	if snapshot.migration != nil {
		directory := migrationPackagePath(root)
		targets[snapshot.migration.path] = compiledTarget{directory: directory, packageName: schemaPackageName}
	}
	return targets
}

// compileInputs closes each root over only its selected imports and includes.
// The inventory supplies the same paths and bytes to the resolver below.
func compileInputs(snapshot *sourceSnapshot) (map[string][]*sourceFile, error) {
	inputs := make(map[string][]*sourceFile)
	var failures []error
	for _, source := range snapshot.files() {
		for _, declaration := range source.declarations {
			if declaration.ref.kind != sourceKindModule {
				continue
			}
			closure, err := snapshot.closure(source)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", declaration.location, err))
				continue
			}
			if _, exists := inputs[declaration.ref.name]; exists {
				failures = append(failures, fmt.Errorf("%s: YANG module %q has more than one source declaration", declaration.location, declaration.ref.name))
				continue
			}
			inputs[declaration.ref.name] = closure
		}
	}
	if err := errors.Join(failures...); err != nil {
		return nil, err
	}
	return inputs, nil
}

func compileDaemonModules(snapshot *sourceSnapshot) ([]*model.Module, error) {
	files := snapshot.files()
	files = slices.DeleteFunc(files, func(file *sourceFile) bool { return file == snapshot.migration })
	targets := builtinBusParticipantTargets(func(name string) bool {
		return len(snapshot.index[sourceName{kind: sourceKindModule, name: name}]) != 0
	})
	modules, resolved, err := compileFiles(files, targets...)
	if err != nil {
		return nil, err
	}
	if err := config.CheckYANGSchema(resolved); err != nil {
		return nil, err
	}
	return modules, nil
}

func compileFiles(sources []*sourceFile, participantTargets ...string) ([]*model.Module, *configyang.Resolved, error) {
	loader := compiler.NewLoader()
	var failures []error
	for _, source := range sources {
		if err := loader.AddModuleFromText(source.path, source.text); err != nil {
			failures = append(failures, err)
		}
	}
	modules, linked, err := loader.CompileWithBusParticipants(participantTargets)
	if err != nil {
		failures = append(failures, err)
	}
	if err := errors.Join(failures...); err != nil {
		return nil, nil, err
	}
	return modules, linked, nil
}

func collectCompiledOutputs(root, modulePath string, modules []*model.Module, targets map[string]compiledTarget, inputs map[string][]*sourceFile) ([]*compiledOutput, error) {
	byDirectory := make(map[string]*compiledOutput)
	for _, module := range modules {
		target, err := targetForCompiledModule(module, targets)
		if err != nil {
			return nil, err
		}
		output := byDirectory[target.directory]
		if output == nil {
			output = &compiledOutput{target: target}
			byDirectory[target.directory] = output
		}
		output.modules = append(output.modules, module)
		for _, source := range inputs[module.Name] {
			dep := targets[source.path]
			if dep.directory == target.directory {
				continue
			}
			if sourceDeclaresModule(source) {
				dependency := modulePath + "/" + relativeTo(root, dep.directory)
				output.dependencies = append(output.dependencies, dependency)
			}
		}
	}
	outputs := make([]*compiledOutput, 0, len(byDirectory))
	for _, output := range byDirectory {
		slices.Sort(output.dependencies)
		output.dependencies = slices.Compact(output.dependencies)
		outputs = append(outputs, output)
	}
	slices.SortFunc(outputs, func(a, b *compiledOutput) int {
		return strings.Compare(a.target.directory, b.target.directory)
	})
	return outputs, nil
}

func sourceDeclaresModule(source *sourceFile) bool {
	for _, declaration := range source.declarations {
		if declaration.ref.kind == sourceKindModule {
			return true
		}
	}
	return false
}

func targetForCompiledModule(module *model.Module, targets map[string]compiledTarget) (compiledTarget, error) {
	if len(module.Sources) == 0 {
		return compiledTarget{}, fmt.Errorf("compiled module %q has no source file", module.Name)
	}
	target, found := targets[module.Sources[0].File]
	if !found {
		return compiledTarget{}, fmt.Errorf("compiled module %q has no output directory for %s", module.Name, module.Sources[0].File)
	}
	return target, nil
}
