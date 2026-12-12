package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func writeInstalledModule(t *testing.T, dataDir, name, version string) {
	t.Helper()
	writeTestFile(t, filepath.Join(dataDir, "node_modules", filepath.FromSlash(name), "package.json"),
		`{"name":"`+name+`","version":"`+version+`"}`)
}

func TestTesseraPackageSpecIsPinnedAndValid(t *testing.T) {
	if err := ValidatePackageName(tesseraPackageSpec); err != nil {
		t.Fatalf("pinned spec %q rejected: %v", tesseraPackageSpec, err)
	}
	if tesseraPackageSpec != tesseraPackageName+"@"+tesseraPackageVersion {
		t.Fatalf("spec %q does not pin %s to an exact version", tesseraPackageSpec, tesseraPackageName)
	}
}

func TestEnsureDefaultPackagesInstallsMissingPackageOnce(t *testing.T) {
	dataDir := t.TempDir()
	var specs []string
	install := func(_ context.Context, spec string) error {
		specs = append(specs, spec)
		writeInstalledModule(t, dataDir, tesseraPackageName, tesseraPackageVersion)
		return nil
	}

	results := EnsureDefaultPackages(context.Background(), dataDir, install)
	if len(specs) != 1 || specs[0] != tesseraPackageSpec {
		t.Fatalf("install specs = %v, want [%s]", specs, tesseraPackageSpec)
	}
	if len(results) != 1 || results[0].Outcome != DefaultPackageInstalled || results[0].Name != tesseraPackageName {
		t.Fatalf("results = %+v, want one installed tessera result", results)
	}

	// A second boot finds the module and does not run npm again.
	results = EnsureDefaultPackages(context.Background(), dataDir, install)
	if len(specs) != 1 {
		t.Fatalf("second boot reinstalled: specs = %v", specs)
	}
	if results[0].Outcome != DefaultPackagePresent {
		t.Fatalf("second boot outcome = %q, want %q", results[0].Outcome, DefaultPackagePresent)
	}
}

func TestEnsureDefaultPackagesLeavesAnOperatorVersionAlone(t *testing.T) {
	dataDir := t.TempDir()
	writeInstalledModule(t, dataDir, tesseraPackageName, "0.1.0")
	install := func(context.Context, string) error { t.Fatal("install ran for a present package"); return nil }

	results := EnsureDefaultPackages(context.Background(), dataDir, install)
	if results[0].Outcome != DefaultPackagePresent {
		t.Fatalf("outcome = %q, want present", results[0].Outcome)
	}
}

func TestEnsureDefaultPackagesHonoursOptOut(t *testing.T) {
	dataDir := t.TempDir()
	if err := setDefaultPackageOptOut(dataDir, tesseraPackageName, true); err != nil {
		t.Fatalf("set opt-out: %v", err)
	}
	install := func(context.Context, string) error { t.Fatal("install ran after an opt-out"); return nil }

	results := EnsureDefaultPackages(context.Background(), dataDir, install)
	if results[0].Outcome != DefaultPackageOptedOut {
		t.Fatalf("outcome = %q, want opted-out", results[0].Outcome)
	}
}

func TestEnsureDefaultPackagesReportsFailureWithoutPanicking(t *testing.T) {
	dataDir := t.TempDir()
	install := func(context.Context, string) error { return errors.New("npm ERR! network ENOTFOUND") }

	results := EnsureDefaultPackages(context.Background(), dataDir, install)
	if results[0].Outcome != DefaultPackageFailed || !strings.Contains(results[0].Error, "ENOTFOUND") {
		t.Fatalf("result = %+v, want failed with the npm error", results[0])
	}
}

func TestEnsureDefaultPackagesFailsWhileARestoreIsPending(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, restoreStagingPrefix+"pending", restoreJournalName), "keep\tflows.json\n")
	install := func(context.Context, string) error { t.Fatal("install ran with a pending restore"); return nil }

	results := EnsureDefaultPackages(context.Background(), dataDir, install)
	if results[0].Outcome != DefaultPackageFailed {
		t.Fatalf("outcome = %q, want failed while the data dir is locked", results[0].Outcome)
	}
}

func TestLibraryServiceDefaultPackagesStatus(t *testing.T) {
	dataDir := t.TempDir()
	writeInstalledModule(t, dataDir, tesseraPackageName, "0.8.0")
	svc := NewLibraryServiceWithPackageManager(dataDir, &stubPM{})
	svc.SetDefaultPackageResults([]DefaultPackageResult{{Name: tesseraPackageName, Outcome: DefaultPackageInstalled}})

	got, err := svc.DefaultPackages()
	if err != nil {
		t.Fatalf("DefaultPackages: %v", err)
	}
	want := model.DefaultPackageInfo{
		Name:             tesseraPackageName,
		PinnedVersion:    tesseraPackageVersion,
		InstalledVersion: "0.8.0",
		LastOutcome:      string(DefaultPackageInstalled),
	}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("DefaultPackages = %+v, want [%+v]", got, want)
	}
}

func TestLibraryServiceUninstallOfDefaultPackageIsSticky(t *testing.T) {
	dataDir := t.TempDir()
	svc := NewLibraryServiceWithPackageManager(dataDir, &stubPM{})

	if err := svc.Uninstall(context.Background(), tesseraPackageName); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	got, err := svc.DefaultPackages()
	if err != nil || !got[0].OptedOut {
		t.Fatalf("after uninstall: %+v, %v; want opted out", got, err)
	}

	// An explicit reinstall withdraws the opt-out.
	if err := svc.Install(context.Background(), tesseraPackageSpec, ""); err != nil {
		t.Fatalf("Install: %v", err)
	}
	got, _ = svc.DefaultPackages()
	if got[0].OptedOut {
		t.Fatalf("after reinstall: still opted out")
	}
}

func TestLibraryServiceUninstallOfOtherPackageRecordsNoOptOut(t *testing.T) {
	dataDir := t.TempDir()
	svc := NewLibraryServiceWithPackageManager(dataDir, &stubPM{})
	if err := svc.Uninstall(context.Background(), "node-red-contrib-other"); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, defaultPackagesStateFile)); !os.IsNotExist(err) {
		t.Fatalf("state file written for a non-default package: %v", err)
	}
}
