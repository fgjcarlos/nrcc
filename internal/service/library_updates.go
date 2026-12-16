package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
)

const (
	defaultRegistryBase  = "https://registry.npmjs.org"
	defaultGitHubAPIBase = "https://api.github.com"

	// libraryUpdatesTTL keeps registry and GitHub lookups to a few per day:
	// the page can be opened as often as the operator likes.
	libraryUpdatesTTL = 6 * time.Hour
	// maxReleaseNotes and maxReleaseNoteBody bound what one changelog returns.
	maxReleaseNotes    = 10
	maxReleaseNoteBody = 2000
	// registryConcurrency bounds parallel registry requests in Updates.
	registryConcurrency = 4
	// maxRegistryBody caps a manifest or release list read into memory.
	maxRegistryBody = 4 << 20
)

// ErrLibraryNotInstalled is returned for a package that is not a dependency
// of the Node-RED user dir.
var ErrLibraryNotInstalled = errors.New("library is not installed")

type latestManifest struct {
	Version    string          `json:"version"`
	Homepage   string          `json:"homepage"`
	Repository json.RawMessage `json:"repository"`
}

type cachedManifest struct {
	at       time.Time
	manifest latestManifest
	err      error
}

type cachedNotes struct {
	at    time.Time
	notes []model.ReleaseNote
	found bool
}

func (s *LibraryService) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *LibraryService) registryURL() string {
	if s.registryBase != "" {
		return strings.TrimRight(s.registryBase, "/")
	}
	return defaultRegistryBase
}

func (s *LibraryService) githubURL() string {
	if s.githubAPIBase != "" {
		return strings.TrimRight(s.githubAPIBase, "/")
	}
	return defaultGitHubAPIBase
}

// Updates compares every installed dependency with its latest release on the
// npm registry. A package whose lookup fails is listed with Latest "" and
// UpdateAvailable false, so one unreachable package never hides the rest.
// Results are sorted: updates first, then by name.
func (s *LibraryService) Updates(ctx context.Context) ([]model.LibraryUpdate, error) {
	names, err := s.dependencyNames()
	if err != nil {
		return nil, err
	}
	out := make([]model.LibraryUpdate, len(names))
	sem := make(chan struct{}, registryConcurrency)
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = s.updateFor(ctx, name)
		}(i, name)
	}
	wg.Wait()
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].UpdateAvailable != out[b].UpdateAvailable {
			return out[a].UpdateAvailable
		}
		return out[a].Name < out[b].Name
	})
	return out, nil
}

func (s *LibraryService) updateFor(ctx context.Context, name string) model.LibraryUpdate {
	u := model.LibraryUpdate{Name: name, Installed: installedModuleVersion(s.dataDir, name)}
	m, err := s.latest(ctx, name)
	if err != nil {
		return u
	}
	u.Latest = m.Version
	u.Homepage = m.Homepage
	u.Repository = repositoryURL(m.Repository)
	u.UpdateAvailable = u.Installed != "" && compareSemver(u.Latest, u.Installed) > 0
	return u
}

// dependencyNames lists the dependencies declared in the user dir's
// package.json, sorted.
func (s *LibraryService) dependencyNames() ([]string, error) {
	libs, err := s.List()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(libs))
	for _, l := range libs {
		names = append(names, l.Name)
	}
	sort.Strings(names)
	return names, nil
}

func (s *LibraryService) isDependency(name string) (bool, error) {
	names, err := s.dependencyNames()
	if err != nil {
		return false, err
	}
	i := sort.SearchStrings(names, name)
	return i < len(names) && names[i] == name, nil
}

// latest returns the registry's latest manifest for name, cached for
// libraryUpdatesTTL (failures too, for a minute, so a dead registry is not
// hammered on every page load).
func (s *LibraryService) latest(ctx context.Context, name string) (latestManifest, error) {
	now := s.clock()
	s.updatesMu.Lock()
	if c, ok := s.latestCache[name]; ok {
		ttl := libraryUpdatesTTL
		if c.err != nil {
			ttl = time.Minute
		}
		if now.Sub(c.at) < ttl {
			s.updatesMu.Unlock()
			return c.manifest, c.err
		}
	}
	s.updatesMu.Unlock()

	var m latestManifest
	err := s.getJSON(ctx, s.registryURL()+"/"+registryPath(name)+"/latest", nil, &m)
	if err == nil && m.Version == "" {
		err = fmt.Errorf("registry manifest for %s has no version", name)
	}

	s.updatesMu.Lock()
	if s.latestCache == nil {
		s.latestCache = map[string]cachedManifest{}
	}
	s.latestCache[name] = cachedManifest{at: now, manifest: m, err: err}
	s.updatesMu.Unlock()
	return m, err
}

// forgetLatest drops the cached manifest and notes for name (after an update).
func (s *LibraryService) forgetLatest(name string) {
	s.updatesMu.Lock()
	delete(s.latestCache, name)
	delete(s.notesCache, name)
	s.updatesMu.Unlock()
}

// Changelog returns the GitHub releases published after the installed
// version, newest first. A package without a GitHub repository or without
// releases returns no notes and a ChangelogURL to read instead.
func (s *LibraryService) Changelog(ctx context.Context, name string) (model.LibraryChangelog, error) {
	if err := ValidatePackageName(name); err != nil {
		return model.LibraryChangelog{}, err
	}
	ok, err := s.isDependency(name)
	if err != nil {
		return model.LibraryChangelog{}, err
	}
	if !ok {
		return model.LibraryChangelog{}, ErrLibraryNotInstalled
	}
	u := s.updateFor(ctx, name)
	out := model.LibraryChangelog{
		Name:         name,
		Installed:    u.Installed,
		Latest:       u.Latest,
		Notes:        []model.ReleaseNote{},
		ChangelogURL: "https://www.npmjs.com/package/" + name + "?activeTab=versions",
	}
	owner, repo, isGitHub := githubRepo(u.Repository)
	if !isGitHub {
		if u.Repository != "" {
			out.ChangelogURL = u.Repository
		}
		return out, nil
	}
	out.ChangelogURL = "https://github.com/" + owner + "/" + repo + "/releases"
	notes, found := s.releaseNotes(ctx, name, owner, repo)
	if !found {
		return out, nil
	}
	for _, n := range notes {
		if u.Installed != "" && compareSemver(n.Version, u.Installed) <= 0 {
			continue
		}
		if u.Latest != "" && compareSemver(n.Version, u.Latest) > 0 {
			continue
		}
		out.Notes = append(out.Notes, n)
		if len(out.Notes) == maxReleaseNotes {
			break
		}
	}
	return out, nil
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
}

// releaseNotes fetches and caches the repository's recent releases.
func (s *LibraryService) releaseNotes(ctx context.Context, name, owner, repo string) ([]model.ReleaseNote, bool) {
	now := s.clock()
	s.updatesMu.Lock()
	if c, ok := s.notesCache[name]; ok && now.Sub(c.at) < libraryUpdatesTTL {
		s.updatesMu.Unlock()
		return c.notes, c.found
	}
	s.updatesMu.Unlock()

	var releases []githubRelease
	err := s.getJSON(ctx, s.githubURL()+"/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/releases?per_page=30",
		map[string]string{"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"}, &releases)
	var notes []model.ReleaseNote
	for _, r := range releases {
		if r.Draft || r.Prerelease {
			continue
		}
		version := tagVersion(r.TagName)
		if version == "" {
			continue
		}
		body, truncated := trimNote(r.Body)
		notes = append(notes, model.ReleaseNote{
			Version:     version,
			Title:       strings.TrimSpace(r.Name),
			PublishedAt: r.PublishedAt,
			URL:         r.HTMLURL,
			Body:        body,
			Truncated:   truncated,
		})
	}
	sort.SliceStable(notes, func(a, b int) bool { return compareSemver(notes[a].Version, notes[b].Version) > 0 })
	found := err == nil

	s.updatesMu.Lock()
	if s.notesCache == nil {
		s.notesCache = map[string]cachedNotes{}
	}
	ttlAt := now
	if !found {
		// Retry a failed lookup (rate limit, network) after a minute.
		ttlAt = now.Add(time.Minute - libraryUpdatesTTL)
	}
	s.notesCache[name] = cachedNotes{at: ttlAt, notes: notes, found: found}
	s.updatesMu.Unlock()
	return notes, found
}

// UpdateLibrary installs the latest release of an installed package and
// restarts Node-RED so the new code is loaded. It returns the version now
// installed.
func (s *LibraryService) UpdateLibrary(ctx context.Context, name string) (string, error) {
	if err := ValidatePackageName(name); err != nil {
		return "", err
	}
	ok, err := s.isDependency(name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrLibraryNotInstalled
	}
	s.forgetLatest(name)
	m, err := s.latest(ctx, name)
	if err != nil {
		return "", fmt.Errorf("look up the latest version of %s: %w", name, err)
	}
	if err := s.pm.Install(ctx, name+"@"+m.Version); err != nil {
		return "", err
	}
	s.forgetLatest(name)
	if err := s.fireRestart(); err != nil {
		return m.Version, fmt.Errorf("package updated, but Node-RED restart failed: %w", err)
	}
	return m.Version, nil
}

func (s *LibraryService) getJSON(ctx context.Context, target string, headers map[string]string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	for k, val := range headers {
		req.Header.Set(k, val)
	}
	client := s.httpClient
	if client == nil {
		client = &http.Client{Timeout: searchHTTPTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: HTTP %d", target, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxRegistryBody)).Decode(v)
}

// registryPath escapes a package name for the registry URL: the slash of a
// scoped name is encoded, the leading @ is kept.
func registryPath(name string) string {
	return strings.Replace(name, "/", "%2F", 1)
}

// repositoryURL normalises package.json's repository field (string or
// {type,url}) to an https URL where possible.
func repositoryURL(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var u string
	if err := json.Unmarshal(raw, &u); err != nil {
		var obj struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(raw, &obj) != nil {
			return ""
		}
		u = obj.URL
	}
	u = strings.TrimSpace(u)
	u = strings.TrimPrefix(u, "git+")
	u = strings.TrimSuffix(u, ".git")
	switch {
	case strings.HasPrefix(u, "git://"):
		u = "https://" + strings.TrimPrefix(u, "git://")
	case strings.HasPrefix(u, "ssh://git@"):
		u = "https://" + strings.TrimPrefix(u, "ssh://git@")
	case strings.HasPrefix(u, "git@github.com:"):
		u = "https://github.com/" + strings.TrimPrefix(u, "git@github.com:")
	case strings.HasPrefix(u, "github:"):
		u = "https://github.com/" + strings.TrimPrefix(u, "github:")
	case githubShorthandRe.MatchString(u):
		u = "https://github.com/" + u
	}
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return ""
	}
	return u
}

var (
	githubShorthandRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	githubRepoRe      = regexp.MustCompile(`^https?://(?:www\.)?github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)`)
	semverInTagRe     = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.-]+)?$`)
)

func githubRepo(repoURL string) (owner, repo string, ok bool) {
	m := githubRepoRe.FindStringSubmatch(repoURL)
	if m == nil {
		return "", "", false
	}
	return m[1], strings.TrimSuffix(m[2], ".git"), true
}

// tagVersion extracts the semver from a release tag: v1.2.3, 1.2.3,
// pkg@1.2.3 and node-red-x-v1.2.3 all give 1.2.3.
func tagVersion(tag string) string {
	m := semverInTagRe.FindString(strings.TrimSpace(tag))
	return m
}

// trimNote shortens a release body at a line boundary.
func trimNote(body string) (string, bool) {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if len(body) <= maxReleaseNoteBody {
		return body, false
	}
	cut := body[:maxReleaseNoteBody]
	if i := strings.LastIndexByte(cut, '\n'); i > maxReleaseNoteBody/2 {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut), true
}

// compareSemver compares two versions by major.minor.patch, then treats a
// pre-release as lower than the release. Unparseable input compares as 0.0.0.
func compareSemver(a, b string) int {
	pa, preA := parseSemver(a)
	pb, preB := parseSemver(b)
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case preA == preB:
		return 0
	case preA == "":
		return 1
	case preB == "":
		return -1
	case preA < preB:
		return -1
	default:
		return 1
	}
}

func parseSemver(v string) ([3]int, string) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	pre := ""
	if i := strings.IndexByte(v, '-'); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
	}
	for i, part := range strings.SplitN(v, ".", 3) {
		n, err := strconv.Atoi(part)
		if err != nil {
			return [3]int{}, pre
		}
		out[i] = n
	}
	return out, pre
}
