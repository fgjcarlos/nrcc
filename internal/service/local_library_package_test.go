package service

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteLocalLibraryPackageAdapterUsesOnlyOwnedMetadataAndBridge(t *testing.T) {
	generation := t.TempDir()
	if err := os.MkdirAll(filepath.Join(generation, "lib"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(generation, "lib", "index.js"), []byte("module.exports = 42;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(generation, "package.json"), []byte(`{"name":"@scope/sample","version":"1.2.3","scripts":{"install":"touch SHOULD_NOT_RUN"},"dependencies":{"evil":"*"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	adapterDir := filepath.Join(generation, ".nrcc-package")
	got, err := writeLocalLibraryPackageAdapter(generation, "lib/alias/gen-1", "@scope/sample", "1.2.3", "lib/index.js")
	if err != nil {
		t.Fatalf("write adapter: %v", err)
	}
	if got.DependencySpec != "file:lib/alias/gen-1/.nrcc-package" {
		t.Fatalf("dependency spec = %q", got.DependencySpec)
	}
	var manifest map[string]any
	// #nosec G304 -- adapterDir is inside the test's t.TempDir() fixture.
	data, err := os.ReadFile(filepath.Join(adapterDir, "package.json"))
	if err != nil || json.Unmarshal(data, &manifest) != nil {
		t.Fatalf("read generated package manifest: %v", err)
	}
	if manifest["name"] != "@scope/sample" || manifest["version"] != "1.2.3" || manifest["main"] != "index.js" {
		t.Fatalf("generated manifest = %#v", manifest)
	}
	if len(manifest) != 3 || manifest["scripts"] != nil || manifest["dependencies"] != nil {
		t.Fatalf("adapter copied untrusted package metadata: %#v", manifest)
	}
	// #nosec G304 -- adapterDir is inside the test's t.TempDir() fixture.
	bridge, err := os.ReadFile(filepath.Join(adapterDir, "index.js"))
	if err != nil || string(bridge) != "module.exports = require(\"../lib/index.js\");\n" {
		t.Fatalf("bridge = %q, err=%v", bridge, err)
	}
	entries, err := os.ReadDir(adapterDir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("adapter files = %v, err=%v", entries, err)
	}
}

func TestLocalLibraryPackageAdapterOfflineRestoreDoesNotRunUploadedScript(t *testing.T) {
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("npm unavailable; offline restore fixture not run")
	}
	root := t.TempDir()
	generation := filepath.Join(root, "lib", "alias", "gen-1")
	if err := os.MkdirAll(generation, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "uploaded-script-ran")
	if err := os.WriteFile(filepath.Join(generation, "package.json"), []byte(`{"name":"sample","version":"1.0.0","scripts":{"install":"node -e \"require('fs').writeFileSync('`+marker+`','bad')\""}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(generation, "index.js"), []byte("module.exports = 7;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := writeLocalLibraryPackageAdapter(generation, "lib/alias/gen-1", "sample", "1.0.0", "index.js")
	if err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"restore-fixture","version":"1.0.0","private":true,"dependencies":{"sample":"` + got.DependencySpec + `"}}`
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	isolatedHome := t.TempDir()
	userConfig := filepath.Join(isolatedHome, "user.npmrc")
	globalConfig := filepath.Join(isolatedHome, "global.npmrc")
	if err := os.WriteFile(userConfig, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(globalConfig, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G204 -- npm is resolved by exec.LookPath for this test-only offline fixture, not request input.
	cmd := exec.Command(npm, "install", "--offline", "--no-fund", "--no-audit")
	cmd.Dir = root
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + isolatedHome,
		"npm_config_cache=" + filepath.Join(isolatedHome, "npm-cache"),
		"npm_config_userconfig=" + userConfig, "npm_config_globalconfig=" + globalConfig,
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("offline restore install: %v\n%s", err, output)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("uploaded package script ran or marker stat failed: %v", err)
	}
	installed, err := os.Readlink(filepath.Join(root, "node_modules", "sample"))
	if err != nil || !strings.Contains(filepath.ToSlash(installed), ".nrcc-package") {
		t.Fatalf("installed package link = %q, err=%v", installed, err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable; package require probe not run")
	}
	// #nosec G204 -- node is resolved by exec.LookPath for this test-only require probe on a t.TempDir() fixture, not request input.
	probe := exec.Command(node, "-e", "const {createRequire}=require('module'); process.stdout.write(String(createRequire(process.cwd()+'/package.json')('sample')))")
	probe.Dir = root
	probe.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + isolatedHome}
	if output, err := probe.CombinedOutput(); err != nil || string(output) != "7" {
		t.Fatalf("Node package require = %q, err=%v", output, err)
	}
}

func TestAtomicLocalLibrarySymlinkScopedNameLeavesNoTemporarySibling(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join("..", "..", "lib", "sample", "gen-1", ".nrcc-package")
	if err := atomicLocalLibrarySymlink(root, "@scope/sample", target); err != nil {
		t.Fatalf("scoped module link: %v", err)
	}
	linkPath := filepath.Join(root, "node_modules", "@scope", "sample")
	if link, err := os.Readlink(linkPath); err != nil || link != target {
		t.Fatalf("module link = %q, err=%v", link, err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "node_modules", "@scope"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "sample" {
		t.Fatalf("scope directory entries = %v, err=%v", entries, err)
	}
}

func TestWriteLocalLibraryPackageAdapterRejectsUnsafeMetadataAndEntry(t *testing.T) {
	for _, tc := range []struct{ name, version, entry string }{
		{"../evil", "1.0.0", "index.js"}, {"sample", "latest", "index.js"}, {"sample", "1.0.0", "../outside.js"},
	} {
		t.Run(tc.name+"/"+tc.version+"/"+tc.entry, func(t *testing.T) {
			generation := t.TempDir()
			adapter := filepath.Join(generation, ".nrcc-package")
			if _, err := writeLocalLibraryPackageAdapter(generation, "lib/alias/gen-1", tc.name, tc.version, tc.entry); err == nil {
				t.Fatal("unsafe adapter input accepted")
			}
			if _, err := os.Stat(adapter); !os.IsNotExist(err) {
				t.Fatalf("rejected adapter left output: %v", err)
			}
		})
	}
}

func TestWriteLocalLibraryPackageAdapterKeepsNestedEntryAndRejectsEscapingEntryPoints(t *testing.T) {
	base := t.TempDir()
	generation := filepath.Join(base, "gen")
	if err := os.MkdirAll(filepath.Join(generation, "lib", "deep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(generation, "lib", "deep", "index.js"), []byte("module.exports = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := writeLocalLibraryPackageAdapter(generation, "lib/alias/gen-1", "sample", "1.0.0", "lib/deep/index.js"); err != nil {
		t.Fatalf("nested entry point rejected: %v", err)
	}
	// #nosec G304 -- path is inside the test's t.TempDir() fixture.
	if bridge, err := os.ReadFile(filepath.Join(generation, ".nrcc-package", "index.js")); err != nil || string(bridge) != "module.exports = require(\"../lib/deep/index.js\");\n" {
		t.Fatalf("nested entry bridge = %q, err=%v", bridge, err)
	}

	for _, entry := range []string{"../outside.js", "/absolute/outside.js", `lib\..\..\outside.js`, "..", "lib/../../outside.js", ".", "./"} {
		t.Run(entry, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "gen")
			if err := os.MkdirAll(filepath.Join(dir, "lib"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "lib", "index.js"), []byte("module.exports = 1;\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := writeLocalLibraryPackageAdapter(dir, "lib/alias/gen-1", "sample", "1.0.0", entry); err == nil {
				t.Fatalf("entry point %q was accepted", entry)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "lib" {
				t.Fatalf("rejected entry point %q wrote into the generation: entries=%v err=%v", entry, entries, err)
			}
		})
	}
}
