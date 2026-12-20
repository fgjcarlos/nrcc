package service

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const defaultApplyRecoveryTimeout = 30 * time.Second

// ApplyAdapterResolver selects the runtime authority once for a transaction.
type ApplyAdapterResolver func(ApplyRequest) (ApplyAdapter, error)

// NewRuntimeApplyCoordinator creates a coordinator that requires a supported runtime adapter.
func NewRuntimeApplyCoordinator(apply *ApplyService, resolve ApplyAdapterResolver) *ApplyCoordinator {
	coordinator := NewApplyCoordinator(apply)
	if resolve == nil {
		coordinator.resolve = func(ApplyRequest) (ApplyAdapter, error) {
			return nil, ErrUnsupportedAdapter
		}
		return coordinator
	}
	coordinator.resolve = resolve
	return coordinator
}

func (c *ApplyCoordinator) applyRuntime(ctx context.Context, req ApplyRequest) (ApplyResult, error) {
	adapter, err := c.resolve(req)
	if err != nil {
		c.apply.emit(req, "apply.failure", ApplyStageValidate, "error", err)
		return ApplyResult{}, &ApplyError{Stage: ApplyStageValidate, Cause: err, Path: req.Path, Request: req}
	}
	if adapter == nil {
		err = ErrUnsupportedAdapter
		c.apply.emit(req, "apply.failure", ApplyStageValidate, "error", err)
		return ApplyResult{}, &ApplyError{Stage: ApplyStageValidate, Cause: err, Path: req.Path, Request: req}
	}
	req.runtimeAdapter = adapter
	state, err := c.stageStructured(ctx, &req)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := c.apply.applyValidate(ctx, req); err != nil {
		if state != nil {
			if restoreErr := c.apply.configSvc.RestoreStructured(*state); restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("restore structured config: %w", restoreErr))
			}
		}
		return ApplyResult{}, &ApplyError{Stage: ApplyStageValidate, Cause: err, Path: req.Path, Request: req}
	}
	result, err := c.apply.apply(ctx, req, false)
	if err != nil {
		if state != nil {
			if restoreErr := c.apply.configSvc.RestoreStructured(*state); restoreErr != nil {
				return ApplyResult{}, &ApplyError{Stage: ApplyStageRollback, Cause: errors.Join(err, fmt.Errorf("restore structured config: %w", restoreErr)), Path: req.Path, Request: req}
			}
		}
		return ApplyResult{}, err
	}
	if state != nil {
		result.Configuration = state.Committed
	}
	stage := ApplyStageRestart
	cause := adapter.Restart(ctx)
	if cause == nil {
		if ctx.Err() != nil {
			cause = ctx.Err()
		} else {
			stage = ApplyStageReady
			cause = adapter.Ready(ctx)
			if cause == nil && ctx.Err() != nil {
				cause = ctx.Err()
			}
		}
	}
	if cause != nil {
		original := &ApplyError{Stage: stage, Cause: cause, Path: req.Path, Request: req}
		recoveryTimeout := req.RecoveryTimeout
		if recoveryTimeout <= 0 {
			// A raised readiness deadline must also fit the post-rollback probe.
			recoveryTimeout = max(defaultApplyRecoveryTimeout, readinessDeadline())
		}
		recoveryCtx, cancel := context.WithTimeout(context.Background(), recoveryTimeout)
		recoveryErr := ExecuteRollback(recoveryCtx, RollbackRequest{
			BackupPath: result.BackupPath, ActivePath: req.Path, Stage: RollbackStage(stage),
			RestoreState: func(context.Context) error {
				if state != nil {
					if err := c.apply.configSvc.RestoreStructured(*state); err != nil {
						return err
					}
				}
				// A raw apply reconciled the structured mirror before the
				// runtime stages ran. The rollback restores the source, so
				// the mirror has to go back with it.
				if result.Mirror != nil {
					if err := c.apply.configSvc.RestoreMirror(*result.Mirror); err != nil {
						return err
					}
				}
				if req.rollbackStateHook != nil {
					return req.rollbackStateHook(recoveryCtx)
				}
				return nil
			},
			Adapter: adapter, Actor: req.Actor, Request: req.Request, AuditHook: c.apply.auditHook,
			Capabilities: req.Capabilities, ReadyzTimeout: recoveryTimeout,
		})
		cancel()
		if recoveryErr != nil {
			// The pending-apply marker stays so the next boot restores the
			// snapshot again.
			original.Cause = errors.Join(cause, fmt.Errorf("recovery failed: %w", recoveryErr))
		} else if err := removeApplyPendingMarker(req.Path); err != nil {
			original.Cause = errors.Join(cause, fmt.Errorf("remove pending apply marker: %w", err))
		}
		c.apply.emit(req, "apply.failure", stage, "error", original.Cause)
		return ApplyResult{}, original
	}
	if err := removeApplyPendingMarker(req.Path); err != nil {
		// The candidate is live and ready, but a stale marker would roll it
		// back at the next boot. Fail loudly instead of reporting success.
		err = fmt.Errorf("remove pending apply marker: %w", err)
		c.apply.emit(req, "apply.failure", ApplyStageReady, "error", err)
		return ApplyResult{}, &ApplyError{Stage: ApplyStageReady, Cause: err, Path: req.Path, Request: req}
	}
	c.apply.emit(req, "apply.success", ApplyStageReady, "ok", nil)
	c.apply.configSvc.pruneAfterApply(state)
	return result, nil
}
