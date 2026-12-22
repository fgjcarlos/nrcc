package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// commandVersionTTL bounds how long a version can be stale when a tool changes
// in a way commandFingerprint cannot see, such as a version-manager shim that
// starts another release.
const commandVersionTTL = 5 * time.Minute

// commandVersionCache remembers the version output of command-line tools.
// Starting node, npm and node-red costs most of a second, and one API request
// runs host detection several times.
type commandVersionCache struct {
	mu      sync.Mutex
	entries map[string]*commandVersionEntry
}

type commandVersionEntry struct {
	mu          sync.Mutex
	fingerprint string
	version     string
	expires     time.Time
}

// get returns the cached version for key while the executable at path is
// unchanged, and otherwise calls detect. Concurrent callers for one key share a
// single detection. Failures and executables that cannot be read are not cached.
func (c *commandVersionCache) get(key, path string, detect func() (string, error)) (string, error) {
	entry := c.entry(key)
	entry.mu.Lock()
	defer entry.mu.Unlock()

	// Taken before detect: if the tool is replaced while it runs, the next call
	// sees another fingerprint and detects again.
	fingerprint, ok := commandFingerprint(path)
	if ok && fingerprint == entry.fingerprint && time.Now().Before(entry.expires) {
		return entry.version, nil
	}
	version, err := detect()
	if err != nil || !ok {
		entry.fingerprint = ""
		return version, err
	}
	entry.fingerprint = fingerprint
	entry.version = version
	entry.expires = time.Now().Add(commandVersionTTL)
	return version, nil
}

func (c *commandVersionCache) entry(key string) *commandVersionEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]*commandVersionEntry)
	}
	entry, ok := c.entries[key]
	if !ok {
		entry = &commandVersionEntry{}
		c.entries[key] = entry
	}
	return entry
}

// commandFingerprint identifies the installed release behind an executable: the
// resolved file plus, for npm-installed tools, the content of the package.json
// that owns it. npm gives every published file the same timestamp, so the
// script's size and time alone can match across releases.
func commandFingerprint(path string) (string, bool) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", false
	}
	fingerprint := fmt.Sprintf("%s|%d|%d", resolved, info.Size(), info.ModTime().UnixNano())
	for dir := filepath.Dir(resolved); ; dir = filepath.Dir(dir) {
		// #nosec G304 -- dir is a parent of an executable found on PATH; not request-derived.
		if manifest, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
			sum := sha256.Sum256(manifest)
			return fingerprint + "|" + hex.EncodeToString(sum[:]), true
		}
		if dir == filepath.Dir(dir) {
			return fingerprint, true
		}
	}
}
