//go:build linux

// Package secretenv keeps NRCC's own secrets out of the processes it starts.
//
// Node-RED runs arbitrary flow code as the same OS user as NRCC. Filtering the
// environment of that one child is not enough: every helper NRCC runs (npm,
// node, docker) would still expose an inherited secret in /proc/<pid>/environ.
// Seal therefore moves the secrets out of the process environment, so no child
// can inherit them, and closes NRCC's own /proc entries.
package secretenv

import (
	"fmt"
	"os"
	"sync"
	"syscall"
)

// names lists the variables only NRCC itself may read. NRCC_RESTIC_REPO is
// included because a repository URL can embed credentials.
var names = []string{
	"JWT_SECRET",
	"NRCC_ENCRYPTION_KEY",
	"NRCC_ADMIN_PASSWORD",
	"NRCC_RESTIC_REPO",
	"NRCC_RESTIC_PASSWORD",
	"RESTIC_REST_USERNAME",
	"RESTIC_REST_PASSWORD",
}

var (
	mu     sync.RWMutex
	sealed = map[string]string{}
)

// Seal removes the secrets from the process environment and keeps them for
// Getenv. Call it once at startup, before starting any child process.
//
// It also marks the process non-dumpable: the kernel keeps the initial
// environment readable in /proc/<pid>/environ after an unset, and same-user
// processes could otherwise read it or the process memory. The flag is reset
// by exec, so children are unaffected. An error means only that second step
// failed; the environment is already clean.
func Seal() error {
	mu.Lock()
	defer mu.Unlock()
	for _, name := range names {
		value, ok := os.LookupEnv(name)
		if !ok {
			continue
		}
		if err := os.Unsetenv(name); err != nil {
			return fmt.Errorf("unset %s: %w", name, err)
		}
		sealed[name] = value
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0); errno != 0 {
		return fmt.Errorf("mark process non-dumpable: %w", errno)
	}
	return nil
}

// Getenv returns a sealed secret, or the plain environment value when Seal has
// not taken the name (tests, or a variable outside the list).
func Getenv(name string) string {
	mu.RLock()
	defer mu.RUnlock()
	if value, ok := sealed[name]; ok {
		return value
	}
	return os.Getenv(name)
}
