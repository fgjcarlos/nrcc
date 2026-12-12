package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja/parser"
)

func TestLocalLibraryServiceRegisterReplaceListAndRemove(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJS(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	coordinator := NewApplyCoordinator(NewApplyService(config, nil))
	service := NewLocalLibraryService(dir, config, coordinator, func() bool { return false })
	first := writeLocalLibrarySource(t, "module.exports = 'first';\n")
	if err := service.Register(context.Background(), "sample", first, ""); err != nil {
		t.Fatalf("Register: %v", err)
	}
	listed, err := service.List()
	if err != nil || len(listed) != 1 || listed[0].Alias != "sample" || listed[0].EntryPoint != "library.js" || listed[0].Size == 0 || listed[0].UpdatedAt.IsZero() {
		t.Fatalf("List = %+v, %v", listed, err)
	}
	manifest, _, err := service.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	oldDirectory := manifest.Libraries["sample"].Directory
	oldPath := filepath.Join(dir, "lib", oldDirectory, filepath.FromSlash(listed[0].EntryPoint))
	oldData, err := os.ReadFile(oldPath) // #nosec G304 -- t.TempDir() path
	if err != nil || string(oldData) != "module.exports = 'first';\n" {
		t.Fatalf("registered entry = %q, err=%v", oldData, err)
	}
	second := writeLocalLibrarySource(t, "module.exports = 'second';\n")
	if err := service.Register(context.Background(), "sample", second, ""); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	listed, err = service.List()
	if err != nil || len(listed) != 1 {
		t.Fatalf("List after replace = %+v, %v", listed, err)
	}
	manifest, _, err = service.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	newDirectory := manifest.Libraries["sample"].Directory
	settings, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || strings.Contains(string(settings), oldPath) || !strings.Contains(string(settings), newDirectory) {
		t.Fatalf("settings after replacement = %s, err=%v", settings, err)
	}
	if _, err := parser.ParseFile(nil, settingsPath, string(settings), 0); err != nil {
		t.Fatalf("settings syntax: %v\n%s", err, settings)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("replaced generation still exists: %v", err)
	}
	if err := service.Remove(context.Background(), "sample"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	listed, err = service.List()
	if err != nil || len(listed) != 0 {
		t.Fatalf("List after remove = %+v, %v", listed, err)
	}
	settings, err = os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || strings.Contains(string(settings), "nrcc:local-library") || strings.Contains(string(settings), "require(\""+filepath.Join(dir, "lib")) {
		t.Fatalf("remove left managed require: %s, err=%v", settings, err)
	}
}

func TestLocalLibraryServiceKeepsOtherOwnedAliasesAcrossLifecycle(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	settings := `module.exports = {
  uiPort: 1880,
  httpAdminRoot: "/",
  httpNodeRoot: "/api",
  functionGlobalContext: { operator: true },
}`
	if err := os.WriteFile(settingsPath, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	service := NewLocalLibraryService(dir, config, NewApplyCoordinator(NewApplyService(config, nil)), func() bool { return false })
	register := func(alias, source string) error {
		return service.Register(context.Background(), alias, writeLocalLibrarySource(t, source), "")
	}
	if err := register("first", "module.exports = 'first-v1';\n"); err != nil {
		t.Fatalf("add first: %v", err)
	}
	if err := register("second", "module.exports = 'second-v1';\n"); err != nil {
		t.Fatalf("add second: %v", err)
	}
	before, _, err := service.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	secondEntry := filepath.Join(dir, "lib", before.Libraries["second"].Directory, filepath.FromSlash(before.Libraries["second"].EntryPoint))
	oldFirstEntry := filepath.Join(dir, "lib", before.Libraries["first"].Directory, filepath.FromSlash(before.Libraries["first"].EntryPoint))
	if err := register("first", "module.exports = 'first-v2';\n"); err != nil {
		t.Fatalf("replace first: %v", err)
	}
	afterReplace, _, err := service.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	if afterReplace.Libraries["second"] != before.Libraries["second"] || afterReplace.Libraries["first"].Directory == before.Libraries["first"].Directory {
		t.Fatalf("replace changed wrong ownership records: before=%+v after=%+v", before.Libraries, afterReplace.Libraries)
	}
	if _, err := os.Stat(secondEntry); err != nil {
		t.Fatalf("second generation removed during first replacement: %v", err)
	}
	if _, err := os.Stat(oldFirstEntry); !os.IsNotExist(err) {
		t.Fatalf("replaced first generation was not removed: %v", err)
	}
	newFirstEntry := filepath.Join(dir, "lib", afterReplace.Libraries["first"].Directory, filepath.FromSlash(afterReplace.Libraries["first"].EntryPoint))
	if data, err := os.ReadFile(newFirstEntry); err != nil || string(data) != "module.exports = 'first-v2';\n" { // #nosec G304 -- t.TempDir() path
		t.Fatalf("new first generation = %q, err=%v", data, err)
	}
	settingsAfterReplace, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || !strings.Contains(string(settingsAfterReplace), afterReplace.Libraries["first"].Directory) || !strings.Contains(string(settingsAfterReplace), before.Libraries["second"].Directory) {
		t.Fatalf("replacement settings lost one alias: %s, err=%v", settingsAfterReplace, err)
	}
	if err := service.Remove(context.Background(), "first"); err != nil {
		t.Fatalf("remove first: %v", err)
	}
	afterRemove, _, err := service.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRemove.Libraries) != 1 || afterRemove.Libraries["second"] != before.Libraries["second"] {
		t.Fatalf("remove first changed unrelated ownership: %+v", afterRemove.Libraries)
	}
	if _, err := os.Stat(newFirstEntry); !os.IsNotExist(err) {
		t.Fatalf("removed first generation remains: %v", err)
	}
	settingsAfterRemove, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || strings.Contains(string(settingsAfterRemove), `"first":`) || !strings.Contains(string(settingsAfterRemove), `"second": require(`) || !strings.Contains(string(settingsAfterRemove), "operator: true") {
		t.Fatalf("remove first changed unrelated settings: %s, err=%v", settingsAfterRemove, err)
	}
	collisionBefore := string(settingsAfterRemove)
	if err := register("operator", "module.exports = 'collision';\n"); err == nil {
		t.Fatal("operator alias collision accepted")
	}
	collisionAfter, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || string(collisionAfter) != collisionBefore {
		t.Fatalf("rejected collision changed settings: %s, err=%v", collisionAfter, err)
	}
	final, _, err := service.readManifest()
	if err != nil || len(final.Libraries) != 1 || final.Libraries["second"] != before.Libraries["second"] {
		t.Fatalf("rejected collision changed ownership: %+v, %v", final.Libraries, err)
	}
	if _, err := os.Stat(secondEntry); err != nil {
		t.Fatalf("rejected collision damaged second generation: %v", err)
	}
}

func TestLocalLibraryServiceFallsBackWhenRuntimeAdapterIsUnsupported(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJS(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	coordinator := NewRuntimeApplyCoordinator(NewApplyService(config, nil), nil)
	service := NewLocalLibraryService(dir, config, coordinator, func() bool { return true })
	source := writeLocalLibrarySource(t, "module.exports = 1;\n")
	if err := service.Register(context.Background(), "sample", source, ""); err != nil {
		t.Fatalf("Register without runtime adapter: %v", err)
	}
	settings, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || !strings.Contains(string(settings), "nrcc:local-library") {
		t.Fatalf("settings fallback failed: %s, err=%v", settings, err)
	}
	if listed, err := service.List(); err != nil || len(listed) != 1 {
		t.Fatalf("List after fallback = %+v, %v", listed, err)
	}
}

func TestLocalLibraryServiceRejectsCollisionWithoutWriting(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	settings := `module.exports = {
  uiPort: 1880,
  httpAdminRoot: "/",
  httpNodeRoot: "/api",
  functionGlobalContext: { os: true },
}`
	if err := os.WriteFile(settingsPath, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	service := NewLocalLibraryService(dir, config, NewApplyCoordinator(NewApplyService(config, nil)), func() bool { return false })
	source := writeLocalLibrarySource(t, "module.exports = 1;\n")
	if err := service.Register(context.Background(), "os", source, ""); err == nil {
		t.Fatal("colliding alias was accepted")
	}
	got, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || string(got) != settings {
		t.Fatalf("collision changed settings.js: %q, err=%v", got, err)
	}
	listed, err := service.List()
	if err != nil || len(listed) != 0 {
		t.Fatalf("collision changed library list: %+v, %v", listed, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib")); !os.IsNotExist(err) {
		t.Fatalf("collision created managed data: %v", err)
	}
}

type localLibraryReadinessAdapter struct {
	failNextReady bool
	restartCalls  int
	onRestart     func()
}

func (*localLibraryReadinessAdapter) Name() string { return "local-library-test" }
func (a *localLibraryReadinessAdapter) Restart(ctx context.Context) error {
	a.restartCalls++
	if a.onRestart != nil {
		a.onRestart()
	}
	return ctx.Err()
}
func (a *localLibraryReadinessAdapter) Ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.failNextReady {
		a.failNextReady = false
		return ErrReadinessNotReady
	}
	return nil
}

func TestLocalLibraryServiceReadinessFailurePreservesPreviousGeneration(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJS(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	adapter := &localLibraryReadinessAdapter{}
	coordinator := NewRuntimeApplyCoordinator(NewApplyService(config, nil), func(ApplyRequest) (ApplyAdapter, error) { return adapter, nil })
	service := NewLocalLibraryService(dir, config, coordinator, func() bool { return true })
	first := writeLocalLibrarySource(t, "module.exports = 'first';\n")
	if err := service.Register(context.Background(), "sample", first, ""); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil {
		t.Fatal(err)
	}
	listed, err := service.List()
	if err != nil {
		t.Fatal(err)
	}
	manifest, _, err := service.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	oldDirectory := manifest.Libraries["sample"].Directory
	oldPath := filepath.Join(dir, "lib", oldDirectory, filepath.FromSlash(listed[0].EntryPoint))
	adapter.failNextReady = true
	second := writeLocalLibrarySource(t, "module.exports = 'second';\n")
	if err := service.Register(context.Background(), "sample", second, ""); !errors.Is(err, ErrReadinessNotReady) {
		t.Fatalf("replacement error = %v, want readiness failure", err)
	}
	after, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || string(after) != string(before) {
		t.Fatalf("settings changed on readiness failure: %q, err=%v", after, err)
	}
	listed, err = service.List()
	if err != nil || len(listed) != 1 {
		t.Fatalf("ownership changed on readiness failure: %+v, %v", listed, err)
	}
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("old generation lost on readiness failure: %v", err)
	}
	generations, err := os.ReadDir(filepath.Join(dir, "lib", "sample"))
	if err != nil || len(generations) != 1 || generations[0].Name() != filepath.Base(oldDirectory) {
		t.Fatalf("failed replacement left generation residue: %v, %v", generations, err)
	}
}

func TestLocalLibraryServiceFailedRestartPreservesPreviousGenerationAndSettings(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJS(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	adapter := &fakeAdapter{name: "runtime"}
	coordinator := NewRuntimeApplyCoordinator(NewApplyService(config, nil), func(ApplyRequest) (ApplyAdapter, error) { return adapter, nil })
	service := NewLocalLibraryService(dir, config, coordinator, func() bool { return true })
	first := writeLocalLibrarySource(t, "module.exports = 'first';\n")
	adapter.restartErr = nil
	if err := service.Register(context.Background(), "sample", first, ""); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil {
		t.Fatal(err)
	}
	listed, _ := service.List()
	manifest, _, err := service.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(dir, "lib", manifest.Libraries["sample"].Directory, filepath.FromSlash(listed[0].EntryPoint))
	adapter.restartErr = os.ErrInvalid
	second := writeLocalLibrarySource(t, "module.exports = 'second';\n")
	if err := service.Register(context.Background(), "sample", second, ""); err == nil {
		t.Fatal("replacement succeeded despite restart failure")
	}
	after, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || string(after) != string(before) {
		t.Fatalf("settings changed on failed restart: %q, err=%v", after, err)
	}
	listed, err = service.List()
	if err != nil || len(listed) != 1 {
		t.Fatalf("old ownership lost on failed restart: %+v, %v", listed, err)
	}
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("old generation lost on failed restart: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("library list contains orphan: %+v", listed)
	}
}

func TestLocalLibraryServicePackageExposureRegisterReplaceAndRemove(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJS(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	service := NewLocalLibraryService(dir, config, NewApplyCoordinator(NewApplyService(config, nil)), func() bool { return false })
	source := writePackageLibrarySource(t, "1.0.0", "module.exports = 'first';\n")
	if err := service.RegisterWithOptions(context.Background(), "sample", source, "", LocalLibraryOptions{ExposePackage: true}); err != nil {
		t.Fatalf("RegisterWithOptions: %v", err)
	}
	assertLocalLibraryPackageState(t, dir, "sample", "1.0.0", true)
	first, _, err := service.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	oldGeneration := first.Libraries["sample"].Directory

	source = writePackageLibrarySource(t, "2.0.0", "module.exports = 'second';\n")
	if err := service.RegisterWithOptions(context.Background(), "sample", source, "", LocalLibraryOptions{ExposePackage: true}); err != nil {
		t.Fatalf("replace package: %v", err)
	}
	assertLocalLibraryPackageState(t, dir, "sample", "2.0.0", true)
	if _, err := os.Stat(filepath.Join(dir, "lib", filepath.FromSlash(oldGeneration))); !os.IsNotExist(err) {
		t.Fatalf("replaced generation still exists: %v", err)
	}
	if err := service.Remove(context.Background(), "sample"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	assertLocalLibraryPackageState(t, dir, "sample", "", false)
}

func TestLocalLibraryServicePackageExposureRestoresBeforeRuntimeRollbackRestart(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJS(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	adapter := &localLibraryReadinessAdapter{}
	coordinator := NewRuntimeApplyCoordinator(NewApplyService(config, nil), func(ApplyRequest) (ApplyAdapter, error) { return adapter, nil })
	service := NewLocalLibraryService(dir, config, coordinator, func() bool { return true })
	first := writePackageLibrarySource(t, "1.0.0", "module.exports = 'first';\n")
	if err := service.RegisterWithOptions(context.Background(), "sample", first, "", LocalLibraryOptions{ExposePackage: true}); err != nil {
		t.Fatal(err)
	}
	firstManifest, _, err := service.readManifest()
	if err != nil {
		t.Fatal(err)
	}
	oldGeneration := firstManifest.Libraries["sample"].Directory
	adapter.onRestart = func() {
		if adapter.restartCalls <= 2 {
			return
		}
		link, err := os.Readlink(filepath.Join(dir, "node_modules", "sample"))
		if err != nil {
			t.Errorf("recovery restart link: %v", err)
			return
		}
		data, err := os.ReadFile(filepath.Join(dir, "node_modules", link, "package.json")) // #nosec G304 -- t.TempDir() path
		if err != nil || !strings.Contains(string(data), `"version":"1.0.0"`) {
			t.Errorf("recovery restart observed package %s, err=%v", data, err)
		}
	}
	adapter.failNextReady = true
	second := writePackageLibrarySource(t, "2.0.0", "module.exports = 'second';\n")
	if err := service.RegisterWithOptions(context.Background(), "sample", second, "", LocalLibraryOptions{ExposePackage: true}); !errors.Is(err, ErrReadinessNotReady) {
		t.Fatalf("replacement error = %v, want readiness failure", err)
	}
	assertLocalLibraryPackageState(t, dir, "sample", "1.0.0", true)
	current, _, err := service.readManifest()
	if err != nil || current.Libraries["sample"].Directory != oldGeneration {
		t.Fatalf("manifest after rollback = %+v, %v; want old generation %q", current, err, oldGeneration)
	}
	generations, err := os.ReadDir(filepath.Join(dir, "lib", "sample"))
	if err != nil || len(generations) != 1 || generations[0].Name() != filepath.Base(oldGeneration) {
		t.Fatalf("rollback generations = %v, %v", generations, err)
	}
}

func TestLocalLibraryServicePackageExposureRestoresWhenRuntimeApplyRejectsBeforeRestart(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	settings := validSettingsJS(t)
	if err := os.WriteFile(settingsPath, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	coordinator := NewRuntimeApplyCoordinator(NewApplyService(config, nil), func(ApplyRequest) (ApplyAdapter, error) {
		return nil, errors.New("runtime authority rejected")
	})
	service := NewLocalLibraryService(dir, config, coordinator, func() bool { return true })
	source := writePackageLibrarySource(t, "1.0.0", "module.exports = 1;\n")
	if err := service.RegisterWithOptions(context.Background(), "sample", source, "", LocalLibraryOptions{ExposePackage: true}); err == nil {
		t.Fatal("runtime rejection was ignored")
	}
	gotSettings, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || string(gotSettings) != settings {
		t.Fatalf("settings after rejected apply = %q, %v", gotSettings, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "package.json")); !os.IsNotExist(err) {
		t.Fatalf("package manifest remained after rejected apply: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "node_modules", "sample")); !os.IsNotExist(err) {
		t.Fatalf("module link remained after rejected apply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib", "sample")); !os.IsNotExist(err) {
		t.Fatalf("generation remained after rejected apply: %v", err)
	}
}

func TestLocalLibraryServicePackageExposurePreservesCandidateOnPendingMarkerCleanupFailure(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJS(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	adapter := &localLibraryMarkerCleanupFailureAdapter{markerPath: applyPendingMarkerPath(settingsPath)}
	coordinator := NewRuntimeApplyCoordinator(NewApplyService(config, nil), func(ApplyRequest) (ApplyAdapter, error) { return adapter, nil })
	service := NewLocalLibraryService(dir, config, coordinator, func() bool { return true })
	first := writePackageLibrarySource(t, "1.0.0", "module.exports = 'first';\n")
	if err := service.RegisterWithOptions(context.Background(), "sample", first, "", LocalLibraryOptions{ExposePackage: true}); err != nil {
		t.Fatal(err)
	}
	adapter.failMarkerCleanup = true
	second := writePackageLibrarySource(t, "2.0.0", "module.exports = 'second';\n")
	if err := service.RegisterWithOptions(context.Background(), "sample", second, "", LocalLibraryOptions{ExposePackage: true}); err == nil || !strings.Contains(err.Error(), "remove pending apply marker") {
		t.Fatalf("replacement error = %v; want pending marker cleanup failure", err)
	}
	assertLocalLibraryPackageState(t, dir, "sample", "2.0.0", true)
	manifest, _, err := service.readManifest()
	if err != nil || manifest.Libraries["sample"].PackageVersion != "2.0.0" {
		t.Fatalf("candidate ownership after marker failure = %+v, %v", manifest, err)
	}
	settings, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || !strings.Contains(string(settings), manifest.Libraries["sample"].Directory) {
		t.Fatalf("candidate settings after marker failure = %s, %v", settings, err)
	}
	generations, err := os.ReadDir(filepath.Join(dir, "lib", "sample"))
	if err != nil || len(generations) != 2 {
		t.Fatalf("generations after marker failure = %v, %v; want candidate and rollback target retained", generations, err)
	}
}

type localLibraryMarkerCleanupFailureAdapter struct {
	markerPath        string
	failMarkerCleanup bool
}

func (*localLibraryMarkerCleanupFailureAdapter) Name() string                  { return "local-library-marker-test" }
func (*localLibraryMarkerCleanupFailureAdapter) Restart(context.Context) error { return nil }
func (a *localLibraryMarkerCleanupFailureAdapter) Ready(context.Context) error {
	if !a.failMarkerCleanup {
		return nil
	}
	a.failMarkerCleanup = false
	if err := os.Remove(a.markerPath); err != nil {
		return err
	}
	if err := os.Mkdir(a.markerPath, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(a.markerPath, "sentinel"), []byte("pending"), 0o600)
}

func TestLocalLibraryServicePackageExposurePreservesOtherDependencies(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJS(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	original := `{"name":"operator","dependencies":{"kept":"^2.0.0"},"custom":{"keep":true}}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	service := NewLocalLibraryService(dir, config, NewApplyCoordinator(NewApplyService(config, nil)), func() bool { return false })
	source := writePackageLibrarySource(t, "1.0.0", "module.exports = 1;\n")
	if err := service.RegisterWithOptions(context.Background(), "sample", source, "", LocalLibraryOptions{ExposePackage: true}); err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	data, err := os.ReadFile(filepath.Join(dir, "package.json")) // #nosec G304 -- t.TempDir() path
	if err != nil || json.Unmarshal(data, &got) != nil {
		t.Fatalf("read updated package.json: %v", err)
	}
	var dependencies map[string]string
	if err := json.Unmarshal(got["dependencies"], &dependencies); err != nil || dependencies["kept"] != "^2.0.0" || dependencies["sample"] == "" {
		t.Fatalf("updated dependencies = %v, %v", dependencies, err)
	}
	if string(got["custom"]) != `{"keep":true}` {
		t.Fatalf("unrelated package.json field changed: %s", got["custom"])
	}
	if err := service.Remove(context.Background(), "sample"); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(dir, "package.json")) // #nosec G304 -- t.TempDir() path
	if err != nil || json.Unmarshal(data, &got) != nil {
		t.Fatalf("read package.json after remove: %v", err)
	}
	if string(got["dependencies"]) != `{"kept":"^2.0.0"}` || string(got["custom"]) != `{"keep":true}` {
		t.Fatalf("remove changed unrelated package data: %s", data)
	}
}

func TestLocalLibraryServicePackageExposureRejectsConflictingModuleWithoutWrites(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.js")
	settings := validSettingsJS(t)
	if err := os.WriteFile(settingsPath, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "sample"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	service := NewLocalLibraryService(dir, config, NewApplyCoordinator(NewApplyService(config, nil)), func() bool { return false })
	source := writePackageLibrarySource(t, "1.0.0", "module.exports = 1;\n")
	if err := service.RegisterWithOptions(context.Background(), "sample", source, "", LocalLibraryOptions{ExposePackage: true}); err == nil {
		t.Fatal("existing unowned module accepted")
	}
	gotSettings, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
	if err != nil || string(gotSettings) != settings {
		t.Fatalf("rejected registration changed settings: %q, %v", gotSettings, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "package.json")); !os.IsNotExist(err) {
		t.Fatalf("rejected registration changed root package manifest: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "lib", "sample")); err == nil && len(entries) != 0 {
		t.Fatalf("rejected registration left generation files: %v", entries)
	} else if err != nil && !os.IsNotExist(err) {
		t.Fatalf("inspect rejected generation path: %v", err)
	}
}

func TestLocalLibraryServicePackageExposureRejectsBuiltinAndPackageDependencyCollisions(t *testing.T) {
	for _, tc := range []struct {
		name        string
		rootPackage string
	}{
		{name: "fs"},
		{name: "sample", rootPackage: `{"name":"operator","dependencies":{"sample":"^3.0.0"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubHostCommands(t)
			dir := t.TempDir()
			settingsPath := filepath.Join(dir, "settings.js")
			settings := validSettingsJS(t)
			if err := os.WriteFile(settingsPath, []byte(settings), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.rootPackage != "" {
				if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(tc.rootPackage), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			source := t.TempDir()
			if err := os.WriteFile(filepath.Join(source, "package.json"), []byte(`{"name":"`+tc.name+`","version":"1.0.0"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(source, "index.js"), []byte("module.exports = 1;\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			config := NewIsolatedConfigService(dir)
			service := NewLocalLibraryService(dir, config, NewApplyCoordinator(NewApplyService(config, nil)), func() bool { return false })
			if err := service.RegisterWithOptions(context.Background(), "sample", source, "", LocalLibraryOptions{ExposePackage: true}); err == nil {
				t.Fatal("reserved or conflicting package name accepted")
			}
			gotSettings, err := os.ReadFile(settingsPath) // #nosec G304 -- t.TempDir() path
			if err != nil || string(gotSettings) != settings {
				t.Fatalf("rejected registration changed settings: %q, %v", gotSettings, err)
			}
			manifest, _, err := service.readManifest()
			if err != nil || len(manifest.Libraries) != 0 {
				t.Fatalf("rejected registration changed ownership: %+v, %v", manifest, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "lib", "sample")); !os.IsNotExist(err) {
				t.Fatalf("rejected registration left a generation: %v", err)
			}
		})
	}
}

func writePackageLibrarySource(t *testing.T, version, entry string) string {
	t.Helper()
	source := filepath.Join(t.TempDir(), "package-source")
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "package.json"), []byte(`{"name":"sample","version":"`+version+`","scripts":{"install":"node -e \\\"throw new Error('must not run')\\\""}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "index.js"), []byte(entry), 0o600); err != nil {
		t.Fatal(err)
	}
	return source
}

func assertLocalLibraryPackageState(t *testing.T, root, packageName, version string, exists bool) {
	t.Helper()
	var manifest struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	data, err := os.ReadFile(filepath.Join(root, "package.json")) // #nosec G304 -- t.TempDir() path
	if exists {
		if err != nil || json.Unmarshal(data, &manifest) != nil || !strings.HasPrefix(manifest.Dependencies[packageName], "file:lib/") {
			t.Fatalf("root package dependencies = %s, err=%v", data, err)
		}
		modulePath := filepath.Join(root, "node_modules", filepath.FromSlash(packageName))
		target, err := os.Readlink(modulePath)
		if err != nil || !strings.Contains(filepath.ToSlash(target), ".nrcc-package") {
			t.Fatalf("module link = %q, err=%v", target, err)
		}
		adapterManifest, err := os.ReadFile(filepath.Join(filepath.Dir(modulePath), target, "package.json")) // #nosec G304 -- t.TempDir() path
		if err != nil || !strings.Contains(string(adapterManifest), `"version":"`+version+`"`) {
			t.Fatalf("adapter manifest = %s, err=%v", adapterManifest, err)
		}
		return
	}
	if err == nil {
		if json.Unmarshal(data, &manifest) != nil || manifest.Dependencies[packageName] != "" {
			t.Fatalf("root package dependency remains after remove: %s", data)
		}
	} else if !os.IsNotExist(err) {
		t.Fatalf("read root package.json after remove: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "node_modules", filepath.FromSlash(packageName))); !os.IsNotExist(err) {
		t.Fatalf("module link remains after remove: %v", err)
	}
}

func writeLocalLibrarySource(t *testing.T, source string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library.js")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRemoveCandidateGenerationRequiresContainedRelativePath(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "lib")
	if err := os.MkdirAll(filepath.Join(root, "alias", "gen-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "alias", "gen-1", "index.js"), []byte("module.exports = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(base, "outside", "gen-1", "keep.js")
	if err := os.MkdirAll(filepath.Dir(outsideFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, relative := range []string{filepath.Join("..", "outside"), filepath.Join("..", "outside", "gen-1"), "..", ".", "./", "", filepath.Join("alias", "..")} {
		if err := removeCandidateGeneration(root, relative); !errors.Is(err, errLocalLibraryEscape) {
			t.Fatalf("relative %q: err = %v, want local-library escape rejection", relative, err)
		}
	}
	if _, err := os.Stat(outsideFile); err != nil {
		t.Fatalf("rejected removal deleted data outside the root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "alias", "gen-1", "index.js")); err != nil {
		t.Fatalf("rejected removal deleted data inside the root: %v", err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		t.Fatalf("rejected removal touched the library root: info=%v err=%v", info, err)
	}

	if err := removeCandidateGeneration(root, "alias/gen-1"); err != nil {
		t.Fatalf("contained generation removal: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "alias")); !os.IsNotExist(err) {
		t.Fatalf("empty alias directory survived: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("contained removal deleted the library root: %v", err)
	}
}

func TestRemoveCandidateGenerationRefusesSymlinkedParentEscape(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "lib")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(outside, "gen-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outside, "gen-1", "keep.js")
	if err := os.WriteFile(outsideFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	if err := removeCandidateGeneration(root, "alias/gen-1"); err == nil {
		t.Fatal("removal followed a symlinked parent out of the library root")
	}
	if _, err := os.Stat(outsideFile); err != nil {
		t.Fatalf("removal escaped the library root: %v", err)
	}
}

func TestRemoveCandidateGenerationMissingRootIsNoop(t *testing.T) {
	if err := removeCandidateGeneration(filepath.Join(t.TempDir(), "lib"), "alias/gen-1"); err != nil {
		t.Fatalf("missing library root: %v", err)
	}
}

func TestLocalLibraryServiceRejectsEscapingManifestEntriesWithoutSideEffects(t *testing.T) {
	for _, tc := range []struct{ name, directory, entry string }{
		{"root-self directory", ".", "index.js"},
		{"empty directory", "", "index.js"},
		{"parent traversal directory", "../outside", "index.js"},
		{"nested traversal directory", "sample/../../outside", "index.js"},
		{"absolute directory", "/tmp/outside", "index.js"},
		{"backslash directory", `sample\..\..\outside`, "index.js"},
		{"traversal entry point", "sample/gen-1", "../outside.js"},
		{"absolute entry point", "sample/gen-1", "/tmp/outside.js"},
		{"backslash entry point", "sample/gen-1", `..\..\outside.js`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			libRoot := filepath.Join(dataDir, "lib")
			if err := os.MkdirAll(libRoot, 0o700); err != nil {
				t.Fatal(err)
			}
			outsideFile := filepath.Join(dataDir, "outside", "keep.js")
			if err := os.MkdirAll(filepath.Dir(outsideFile), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(outsideFile, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			original, err := json.Marshal(localLibraryManifest{Libraries: map[string]localLibraryRecord{
				"sample": {Alias: "sample", EntryPoint: tc.entry, Directory: tc.directory, Size: 1, UpdatedAt: time.Now().UTC()},
			}})
			if err != nil {
				t.Fatal(err)
			}
			manifestPath := filepath.Join(libRoot, "libraries.json")
			if err := os.WriteFile(manifestPath, original, 0o600); err != nil {
				t.Fatal(err)
			}

			service := NewLocalLibraryService(dataDir, nil, nil, nil)
			if _, err := service.List(); err == nil || !strings.Contains(err.Error(), "unsafe entry") {
				t.Fatalf("List = %v, want unsafe manifest entry rejection", err)
			}
			if got, err := os.ReadFile(manifestPath); err != nil || string(got) != string(original) { // #nosec G304 -- t.TempDir() path
				t.Fatalf("rejected manifest was rewritten: %q, err=%v", got, err)
			}
			if got, err := os.ReadFile(outsideFile); err != nil || string(got) != "keep" { // #nosec G304 -- t.TempDir() path
				t.Fatalf("rejected manifest touched data outside the library root: %q, err=%v", got, err)
			}
		})
	}

	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "lib"), 0o700); err != nil {
		t.Fatal(err)
	}
	nested, err := json.Marshal(localLibraryManifest{Libraries: map[string]localLibraryRecord{
		"sample": {Alias: "sample", EntryPoint: "lib/deep/nested.js", Directory: "sample/gen-1", Size: 1, UpdatedAt: time.Now().UTC()},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "lib", "libraries.json"), nested, 0o600); err != nil {
		t.Fatal(err)
	}
	listed, err := NewLocalLibraryService(dataDir, nil, nil, nil).List()
	if err != nil || len(listed) != 1 || listed[0].EntryPoint != "lib/deep/nested.js" {
		t.Fatalf("nested manifest entry = %+v, err=%v", listed, err)
	}
}
