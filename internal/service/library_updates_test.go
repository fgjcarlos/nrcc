package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// recordingPM records the specs it was asked to install.
type recordingPM struct{ specs []string }

func (r *recordingPM) Install(_ context.Context, pkg string) error {
	r.specs = append(r.specs, pkg)
	return nil
}
func (r *recordingPM) Uninstall(context.Context, string) error { return nil }

// writeUserDir creates package.json and node_modules/<name>/package.json for
// each name -> installed version.
func writeUserDir(t *testing.T, installed map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	deps := map[string]string{}
	for name, v := range installed {
		deps[name] = "^" + v
		mod := filepath.Join(dir, "node_modules", name)
		if err := os.MkdirAll(mod, 0o750); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]string{"name": name, "version": v})
		if err := os.WriteFile(filepath.Join(mod, "package.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := json.Marshal(map[string]any{"name": "node-red-project", "dependencies": deps})
	if err := os.WriteFile(filepath.Join(dir, "package.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// fakeRegistry serves /<name>/latest for the given manifests and counts hits.
func fakeRegistry(t *testing.T, manifests map[string]string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/latest")
		name = strings.Replace(name, "%2F", "/", 1)
		body, ok := manifests[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLibraryUpdates_ReportsNewerReleasesFirst(t *testing.T) {
	dir := writeUserDir(t, map[string]string{
		"node-red-contrib-a": "1.2.0",
		"@scope/b":           "2.0.0",
		"gone-pkg":           "1.0.0",
	})
	var hits atomic.Int32
	reg := fakeRegistry(t, map[string]string{
		"node-red-contrib-a": `{"version":"1.10.0","repository":{"type":"git","url":"git+https://github.com/acme/a.git"}}`,
		"@scope/b":           `{"version":"2.0.0","homepage":"https://b.example"}`,
	}, &hits)
	svc := NewLibraryServiceWithPackageManager(dir, &recordingPM{})
	svc.registryBase = reg.URL

	got, err := svc.Updates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d entries, want 3: %+v", len(got), got)
	}
	if got[0].Name != "node-red-contrib-a" || !got[0].UpdateAvailable || got[0].Latest != "1.10.0" || got[0].Installed != "1.2.0" {
		t.Errorf("first entry = %+v, want node-red-contrib-a 1.2.0 -> 1.10.0", got[0])
	}
	if got[0].Repository != "https://github.com/acme/a" {
		t.Errorf("repository = %q, want normalised https URL", got[0].Repository)
	}
	for _, u := range got[1:] {
		if u.UpdateAvailable {
			t.Errorf("%s: unexpected update", u.Name)
		}
	}
	// gone-pkg is unknown to the registry: listed without a latest version.
	for _, u := range got {
		if u.Name == "gone-pkg" && u.Latest != "" {
			t.Errorf("gone-pkg latest = %q, want empty", u.Latest)
		}
	}

	// A second call within the TTL is served from cache.
	before := hits.Load()
	if _, err := svc.Updates(context.Background()); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != before {
		t.Errorf("registry hit again within the cache TTL (%d -> %d)", before, hits.Load())
	}
}

func TestLibraryChangelog_GitHubReleasesBetweenInstalledAndLatest(t *testing.T) {
	dir := writeUserDir(t, map[string]string{"node-red-contrib-a": "1.2.0"})
	var hits atomic.Int32
	reg := fakeRegistry(t, map[string]string{
		"node-red-contrib-a": `{"version":"1.4.0","repository":"github:acme/a"}`,
	}, &hits)
	long := strings.Repeat("line of notes\n", 300)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/a/releases" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]githubRelease{
			{TagName: "v1.5.0-beta.1", Prerelease: true, HTMLURL: "u/beta"},
			{TagName: "v1.4.0", Name: "Big one", Body: long, HTMLURL: "u/140", PublishedAt: "2026-12-01T00:00:00Z"},
			{TagName: "node-red-contrib-a@1.3.0", Body: "Fixes", HTMLURL: "u/130"},
			{TagName: "v1.2.0", Body: "Installed", HTMLURL: "u/120"},
			{TagName: "nightly", Body: "no version", HTMLURL: "u/n"},
		})
	}))
	t.Cleanup(gh.Close)
	svc := NewLibraryServiceWithPackageManager(dir, &recordingPM{})
	svc.registryBase = reg.URL
	svc.githubAPIBase = gh.URL

	got, err := svc.Changelog(context.Background(), "node-red-contrib-a")
	if err != nil {
		t.Fatal(err)
	}
	if got.ChangelogURL != "https://github.com/acme/a/releases" {
		t.Errorf("changelogUrl = %q", got.ChangelogURL)
	}
	if len(got.Notes) != 2 || got.Notes[0].Version != "1.4.0" || got.Notes[1].Version != "1.3.0" {
		t.Fatalf("notes = %+v, want 1.4.0 then 1.3.0", got.Notes)
	}
	if !got.Notes[0].Truncated || len(got.Notes[0].Body) > maxReleaseNoteBody {
		t.Errorf("long body not trimmed: truncated=%v len=%d", got.Notes[0].Truncated, len(got.Notes[0].Body))
	}
}

func TestLibraryChangelog_NonGitHubFallsBackToRepositoryLink(t *testing.T) {
	dir := writeUserDir(t, map[string]string{"pkg": "1.0.0"})
	var hits atomic.Int32
	reg := fakeRegistry(t, map[string]string{
		"pkg": `{"version":"1.1.0","repository":{"url":"https://gitlab.com/acme/pkg.git"}}`,
	}, &hits)
	svc := NewLibraryServiceWithPackageManager(dir, &recordingPM{})
	svc.registryBase = reg.URL

	got, err := svc.Changelog(context.Background(), "pkg")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Notes) != 0 || got.ChangelogURL != "https://gitlab.com/acme/pkg" {
		t.Errorf("got %+v, want no notes and the GitLab link", got)
	}
}

func TestLibraryChangelog_RejectsPackagesNotInstalled(t *testing.T) {
	svc := NewLibraryServiceWithPackageManager(writeUserDir(t, map[string]string{"pkg": "1.0.0"}), &recordingPM{})
	if _, err := svc.Changelog(context.Background(), "other"); !errors.Is(err, ErrLibraryNotInstalled) {
		t.Fatalf("err = %v, want ErrLibraryNotInstalled", err)
	}
	if _, err := svc.UpdateLibrary(context.Background(), "other"); !errors.Is(err, ErrLibraryNotInstalled) {
		t.Fatalf("update err = %v, want ErrLibraryNotInstalled", err)
	}
}

func TestUpdateLibrary_InstallsLatestAndRestarts(t *testing.T) {
	dir := writeUserDir(t, map[string]string{"@scope/b": "2.0.0"})
	var hits atomic.Int32
	reg := fakeRegistry(t, map[string]string{"@scope/b": `{"version":"2.3.1"}`}, &hits)
	pm := &recordingPM{}
	svc := NewLibraryServiceWithPackageManager(dir, pm)
	svc.registryBase = reg.URL
	restarts := 0
	svc.SetNodeRedRestart(func() error { restarts++; return nil })
	// Warm the cache with a stale answer: the update must look it up again.
	svc.now = func() time.Time { return time.Unix(0, 0) }

	v, err := svc.UpdateLibrary(context.Background(), "@scope/b")
	if err != nil {
		t.Fatal(err)
	}
	if v != "2.3.1" || len(pm.specs) != 1 || pm.specs[0] != "@scope/b@2.3.1" {
		t.Errorf("version %q, specs %v; want @scope/b@2.3.1", v, pm.specs)
	}
	if restarts != 1 {
		t.Errorf("restarts = %d, want 1", restarts)
	}
}

func TestCompareSemverAndTags(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.10.0", "1.9.9", 1},
		{"1.0.0", "1.0.0", 0},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"v2.0.0", "1.99.0", 1},
		{"1.0.0+build", "1.0.0", 0},
	}
	for _, c := range cases {
		if got := compareSemver(c.a, c.b); got != c.want {
			t.Errorf("compareSemver(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	for tag, want := range map[string]string{"v1.2.3": "1.2.3", "pkg@1.2.3": "1.2.3", "x-v1.2.3-rc.1": "1.2.3-rc.1", "latest": ""} {
		if got := tagVersion(tag); got != want {
			t.Errorf("tagVersion(%q) = %q, want %q", tag, got, want)
		}
	}
}
