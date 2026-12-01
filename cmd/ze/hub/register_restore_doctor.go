// Design: docs/architecture/storage-backends.md -- retained filter restore recovery.
// Related: main.go -- recovery occurs before loading the configuration and its filters.

package hub

import (
	"errors"
	"io/fs"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

const codeDoctorFilterRestorePending = "doctor-filter-restore-pending"

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeDoctorFilterRestorePending,
		Title:       "A selected configuration restore requires recovery",
		Description: "Ze retained recovery data because its selected configuration or filter inputs could not be confirmed as a complete policy. On the next start it resolves the saved publication against the installed active version before starting the filters.",
		Examples:    []string{"ze doctor", "ze show doctor", "ze start"},
	}); err != nil {
		panic("BUG: filter restore doctor code registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name: "storage-filter-restore", Phase: diagnostic.DoctorPhasePreConfig,
		Component: "storage", Dependencies: []string{"storage"}, Platforms: []string{diagnostic.DoctorPlatformAny},
		Codes: []string{codeDoctorFilterRestorePending}, Check: checkFilterRestoreOnDisk,
	}); err != nil {
		panic("BUG: filter restore doctor check registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name: "storage-filter-restore-runtime", Phase: diagnostic.DoctorPhaseRuntime,
		Component: "storage", Dependencies: []string{"storage"}, Platforms: []string{diagnostic.DoctorPlatformAny},
		Codes: []string{codeDoctorFilterRestorePending}, Check: checkFilterRestoreRuntime,
	}); err != nil {
		panic("BUG: filter restore runtime doctor registration failed: " + err.Error())
	}
}

func checkFilterRestoreOnDisk(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if ctx.Store == nil {
		return nil
	}
	_, err := ctx.Store.ReadKey(zefs.KeyConfigRestoreIntent.Key())
	return filterRestoreFinding(!errors.Is(err, fs.ErrNotExist), err, ctx.ConfigDir)
}

func checkFilterRestoreRuntime(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	_, found, err := statestore.Read(zefs.KeyConfigRestoreIntent.Key())
	if errors.Is(err, statestore.ErrUnavailable) {
		return nil
	}
	return filterRestoreFinding(found || err != nil, err, "")
}

func filterRestoreFinding(pending bool, err error, path string) []diagnostic.Diagnostic {
	if !pending {
		return nil
	}
	row := diagnostic.Diagnostic{
		Code: codeDoctorFilterRestorePending, Severity: diagnostic.SeverityError, Path: path,
		Message: "A filter restore could not be confirmed. Ze must recover the selected configuration and its filter inputs before it can use them.",
		Fix:     "ze start",
	}
	if err != nil {
		row.Actual = err.Error()
	}
	return []diagnostic.Diagnostic{row}
}
