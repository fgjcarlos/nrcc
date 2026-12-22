//go:build linux

package secretenv

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

// TestSeal runs in a helper process: Seal changes process-wide state, and only
// a variable present at exec time shows up in /proc/<pid>/environ.
func TestSeal(t *testing.T) {
	if os.Getenv("NRCC_TEST_SEAL_HELPER") == "1" {
		sealHelper(t)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSeal$") // #nosec G204,G702 -- re-executes this test binary.
	cmd.Env = append(os.Environ(), "NRCC_TEST_SEAL_HELPER=1", "ORDINARY=kept")
	for _, name := range names {
		cmd.Env = append(cmd.Env, name+"=canary-"+name)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helper failed: %v\n%s", err, out)
	}
}

func sealHelper(t *testing.T) {
	// A same-user child reads the parent's environ like a flow would.
	environPath := fmt.Sprintf("/proc/%d/environ", os.Getpid())
	before, err := exec.Command("cat", environPath).Output() // #nosec G204 -- fixed command, own pid.
	if err != nil || !strings.Contains(string(before), "canary-") {
		t.Fatalf("precondition: a child must be able to read the canaries before Seal: %v", err)
	}

	if err := Seal(); err != nil {
		t.Fatalf("Seal: %v", err)
	}

	for _, name := range names {
		if _, ok := os.LookupEnv(name); ok {
			t.Errorf("%s is still in the process environment", name)
		}
		if got := Getenv(name); got != "canary-"+name {
			t.Errorf("Getenv(%s) = %q", name, got)
		}
	}
	childEnv, err := exec.Command("env").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(childEnv), "canary-") {
		t.Error("a child process inherited a sealed secret")
	}
	if !strings.Contains(string(childEnv), "ORDINARY=kept") {
		t.Error("ordinary variables must still reach child processes")
	}

	if os.Geteuid() == 0 {
		return // root bypasses the /proc permission check
	}
	after, err := exec.Command("cat", environPath).CombinedOutput() // #nosec G204 -- fixed command, own pid.
	if err == nil || strings.Contains(string(after), "canary-") {
		t.Error("a same-user child can still read the sealed process's environ")
	}
	// The helper itself keeps working access to its own cgroup file.
	if _, err := os.ReadFile("/proc/self/cgroup"); errors.Is(err, syscall.EACCES) {
		t.Errorf("own /proc/self/cgroup became unreadable: %v", err)
	}
}

func TestGetenvFallsBackToEnvironment(t *testing.T) {
	t.Setenv("JWT_SECRET", "from-environment")
	if got := Getenv("JWT_SECRET"); got != "from-environment" {
		t.Fatalf("Getenv = %q", got)
	}
}
