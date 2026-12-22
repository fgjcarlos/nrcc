//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
)

var (
	// ErrEnvRolledBack reports that Node-RED did not come back with the staged
	// environment and runs again with the previous one.
	ErrEnvRolledBack = errors.New("Node-RED did not start with the new environment, so NRCC undid the changes and restored the previous one") //nolint:staticcheck // ST1005: shown to the operator as is.
	// ErrEnvNotReady reports that Node-RED did not come back and is still down.
	ErrEnvNotReady = errors.New("Node-RED did not start after applying the environment") //nolint:staticcheck // ST1005: shown to the operator as is.
)

const (
	// envPrecheckTimeout bounds the check that Node-RED answers before the
	// restart: only an environment that worked is worth restoring.
	envPrecheckTimeout = 5 * time.Second
	// envRestartBudget bounds one stop and start, without the readiness wait.
	envRestartBudget = 30 * time.Second
)

// EnvSnapshot holds the operator-owned environment layers a Node-RED launch
// used: NRCC's store, with secrets still encrypted, and the .env file.
type EnvSnapshot struct {
	vars        []model.EnvVar
	dotenv      []byte
	hasDotenv   bool
	fingerprint string
}

// Snapshot captures the current environment layers.
func (s *EnvService) Snapshot() (*EnvSnapshot, error) {
	fingerprint, err := s.Fingerprint()
	if err != nil {
		return nil, err
	}
	config, err := s.configSvc.readStored()
	if err != nil {
		return nil, fmt.Errorf("read Node-RED config: %w", err)
	}
	snapshot := &EnvSnapshot{vars: slices.Clone(config.EnvVars), hasDotenv: true, fingerprint: fingerprint}
	// #nosec G304,G703 -- the .env path is fixed inside the operator-supplied dataDir; not request-derived.
	snapshot.dotenv, err = os.ReadFile(s.dotenvPath())
	if errors.Is(err, os.ErrNotExist) {
		snapshot.hasDotenv = false
	} else if err != nil {
		return nil, fmt.Errorf("read .env file: %w", err)
	}
	return snapshot, nil
}

func (s *EnvService) restore(snapshot *EnvSnapshot) error {
	if snapshot.hasDotenv {
		if err := atomicWriteFile(s.dotenvPath(), snapshot.dotenv); err != nil {
			return fmt.Errorf("restore .env file: %w", err)
		}
	} else if err := os.Remove(s.dotenvPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("restore .env file: %w", err)
	}
	if _, err := s.configSvc.Update(func(current *model.NodeRedConfig) error {
		current.EnvVars = slices.Clone(snapshot.vars)
		return nil
	}); err != nil {
		return fmt.Errorf("restore environment config: %w", err)
	}
	return nil
}

// ApplyToRuntime restarts Node-RED with the staged environment and waits until
// ready reports that it answers. When it does not, and it did answer with the
// environment of the previous launch, that environment is restored and
// Node-RED restarts with it. A nil ready skips the verification.
func (s *EnvService) ApplyToRuntime(ctx context.Context, pm *ProcessManager, ready func(context.Context) error) error {
	previous := pm.launchEnvironment()
	if previous != nil {
		if current, err := s.Fingerprint(); err == nil && current == previous.fingerprint {
			previous = nil // nothing is staged, so there is nothing to undo
		}
	}
	if previous != nil && ready != nil {
		precheck, cancel := context.WithTimeout(ctx, envPrecheckTimeout)
		if err := ready(precheck); err != nil {
			previous = nil
		}
		cancel()
	}

	cause := restartUntilReady(ctx, pm, ready)
	if cause == nil {
		return nil
	}
	if previous == nil || ready == nil {
		return fmt.Errorf("%w: %w", ErrEnvNotReady, cause)
	}
	log.Printf("env: Node-RED did not start with the staged environment, restoring the previous one: %v", cause)
	if err := s.restore(previous); err != nil {
		return fmt.Errorf("%w: %w; the previous environment could not be restored: %w", ErrEnvNotReady, cause, err)
	}
	if err := restartUntilReady(ctx, pm, ready); err != nil {
		return fmt.Errorf("%w, not even with the previous environment, which NRCC restored: %w", ErrEnvNotReady, err)
	}
	return fmt.Errorf("%w: %w", ErrEnvRolledBack, cause)
}

func restartUntilReady(ctx context.Context, pm *ProcessManager, ready func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, envRestartBudget+readinessDeadline())
	defer cancel()
	if err := pm.Restart(ctx); err != nil {
		return err
	}
	if ready == nil {
		return nil
	}
	err := ready(ctx)
	if err == nil || errors.Is(err, ErrReadinessNotReady) || ctx.Err() != nil {
		return err
	}
	// The probe URL cannot be derived from settings.js, for example because the
	// admin API is disabled. That says nothing about the environment.
	log.Printf("env: cannot verify that Node-RED is ready: %v", err)
	return nil
}
