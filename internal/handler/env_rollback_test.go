package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/service"
)

// readyWhileRunning stands in for the HTTP probe: the fixture's Node-RED never
// listens, but it exits at once when BREAK_NODE_RED is set.
func (f *envFixture) readyWhileRunning(context.Context) error {
	for range 30 {
		if f.pm.Status().Status != "running" {
			return service.ErrReadinessNotReady
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

func storedKeys(t *testing.T, f *envFixture) string {
	t.Helper()
	vars, err := f.svc.List()
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(vars))
	for _, ev := range vars {
		keys = append(keys, ev.Key)
	}
	return strings.Join(keys, ",")
}

func TestApplyEnv_RollsBackAnEnvironmentNodeRedDoesNotStartWith(t *testing.T) {
	for name, stage := range map[string][3]string{
		"stored variable": {http.MethodPost, "/api/env", `{"key":"BREAK_NODE_RED","value":"1"}`},
		"dotenv file":     {http.MethodPut, "/api/env/dotenv", `{"content":"KEEP=dotenv\nBREAK_NODE_RED=1\n"}`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newEnvFixture(t, "staging-key")
			f.handler.SetReadinessProbe(f.readyWhileRunning)
			f.write("flows.json", driftFlows)
			f.write(".env", "KEEP=dotenv\n")
			if err := f.svc.Set("TOKEN", "hunter2-secret", "secret", "", true); err != nil {
				t.Fatal(err)
			}
			f.start()

			if got := f.do(stage[0], stage[1], stage[2], roleAdmin); got.Code != http.StatusOK {
				t.Fatalf("stage: %+v", got)
			}
			got := f.do(http.MethodPost, "/api/env/apply", "", roleAdmin)

			if got.Code != http.StatusUnprocessableEntity || got.Err != "ENV_APPLY_ROLLED_BACK" {
				t.Fatalf("apply: status=%d err=%s", got.Code, got.Err)
			}
			if f.pm.Status().Status != "running" || f.pm.EnvRestartPending() {
				t.Errorf("Node-RED status=%s pending=%v", f.pm.Status().Status, f.pm.EnvRestartPending())
			}
			if keys := storedKeys(t, f); keys != "TOKEN" {
				t.Errorf("stored keys = %s", keys)
			}
			if all, err := f.svc.GetAll(); err != nil || all["TOKEN"] != "hunter2-secret" {
				t.Errorf("the secret was not restored: %v", err)
			}
			if dotenv := string(f.file(".env")); dotenv != "KEEP=dotenv\n" {
				t.Errorf(".env = %q", dotenv)
			}
			if strings.Contains(string(f.file("flows.json")), "BREAK_NODE_RED") {
				t.Error("flows.json still mirrors the variable")
			}
		})
	}
}

func TestApplyEnv_KeepsTheChangesWhenNodeRedWasAlreadyDown(t *testing.T) {
	f := newEnvFixture(t, "")
	f.start()
	f.handler.SetReadinessProbe(func(context.Context) error { return service.ErrReadinessNotReady })
	f.do(http.MethodPost, "/api/env", `{"key":"FIX","value":"1"}`, roleAdmin)

	got := f.do(http.MethodPost, "/api/env/apply", "", roleAdmin)

	if got.Code != http.StatusInternalServerError || storedKeys(t, f) != "FIX" {
		t.Errorf("status=%d keys=%s", got.Code, storedKeys(t, f))
	}
}

func TestApplyEnv_KeepsAHealthyEnvironment(t *testing.T) {
	for name, probe := range map[string]error{"ready": nil, "unverifiable": service.ErrAdminAPIDisabled} {
		t.Run(name, func(t *testing.T) {
			f := newEnvFixture(t, "")
			f.handler.SetReadinessProbe(func(context.Context) error { return probe })
			f.start()
			f.do(http.MethodPost, "/api/env", `{"key":"GOOD","value":"1"}`, roleAdmin)

			got := f.do(http.MethodPost, "/api/env/apply", "", roleAdmin)

			if got.Code != http.StatusOK || got.Data["restarted"] != true || storedKeys(t, f) != "GOOD" {
				t.Errorf("status=%d data=%v keys=%s", got.Code, got.Data, storedKeys(t, f))
			}
		})
	}
}

func TestPostEnv_RejectsNamesNodeRedCannotUse(t *testing.T) {
	f := newEnvFixture(t, "")
	for _, key := range []string{"PATH", "1 BAD", "1BAD", "A B", "A=B", ""} {
		if got := f.do(http.MethodPost, "/api/env", `{"key":"`+key+`","value":"/nope"}`, roleAdmin); got.Code != http.StatusBadRequest {
			t.Errorf("%q: status=%d", key, got.Code)
		}
	}
	for _, key := range []string{"_A1", "my-var", "my.var", "Path"} {
		if got := f.do(http.MethodPost, "/api/env", `{"key":"`+key+`","value":"x"}`, roleAdmin); got.Code != http.StatusOK {
			t.Errorf("%q: status=%d", key, got.Code)
		}
	}
	// A name stored by an earlier version can still be removed.
	if err := f.svc.Delete("1 BAD"); err != nil {
		t.Errorf("delete: %v", err)
	}
}
