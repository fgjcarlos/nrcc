package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
)

const resticCommandTimeout = 30 * time.Second

// ResticStats contains the raw repository size for NRCC-tagged snapshots.
type ResticStats struct {
	RepositorySizeBytes int64 `json:"repositorySizeBytes"`
}

// ApplyRetention leaves the repository untouched unless at least one positive
// retention count was explicitly configured.
func (p *ResticProvider) ApplyRetention(ctx context.Context) error {
	args := []string{"forget", "--tag", "nrcc", "--group-by", ""}
	if p.KeepDaily > 0 {
		args = append(args, "--keep-daily", strconv.Itoa(p.KeepDaily))
	}
	if p.KeepWeekly > 0 {
		args = append(args, "--keep-weekly", strconv.Itoa(p.KeepWeekly))
	}
	if p.KeepMonthly > 0 {
		args = append(args, "--keep-monthly", strconv.Itoa(p.KeepMonthly))
	}
	if p.KeepDaily == 0 && p.KeepWeekly == 0 && p.KeepMonthly == 0 {
		return nil
	}
	if _, err := p.run(ctx, args...); err != nil {
		return err
	}
	// Restic prune has no tag selector; after tag-scoped forget it only garbage-collects unreferenced data, preserving other snapshots.
	_, err := p.run(ctx, "prune")
	return err
}

// Stats uses restic's raw-data mode, counting only NRCC-tagged snapshots.
func (p *ResticProvider) Stats(ctx context.Context) (ResticStats, error) {
	stdout, err := p.run(ctx, "stats", "--mode", "raw-data", "--json", "--tag", "nrcc")
	if err != nil {
		return ResticStats{}, err
	}
	var raw struct {
		TotalSize int64 `json:"total_size"`
	}
	if err := json.Unmarshal(stdout, &raw); err != nil || raw.TotalSize < 0 {
		return ResticStats{}, errors.New("parse restic stats: invalid tool response")
	}
	return ResticStats{RepositorySizeBytes: raw.TotalSize}, nil
}

// ResticStatus combines persisted run outcome with current tagged snapshot statistics.
func (s *BackupService) ResticStatus(ctx context.Context) (model.ResticStatus, error) {
	policy, err := s.ResticRetention()
	if err != nil {
		return model.ResticStatus{}, err
	}
	status := model.ResticStatus{KeepDaily: policy.KeepDaily, KeepWeekly: policy.KeepWeekly, KeepMonthly: policy.KeepMonthly}
	if s.eventStore != nil {
		events, err := s.eventStore.List()
		if err != nil {
			return model.ResticStatus{}, err
		}
		for _, event := range events {
			if event.Type == model.BackupEventTypeSchedulerRun && event.Trigger == "restic-local-backup" {
				status.LastRunAt = event.OccurredAt
				status.LastResult = "local_backup_failed"
				status.LastError = "Local backup failed"
				break
			}
			if event.Type != model.BackupEventTypeProviderPush || (event.Trigger != "provider-push" && event.Trigger != "provider-retention") {
				continue
			}
			status.LastRunAt = event.OccurredAt
			status.LastResult = event.Status
			status.LastError = event.Error
			if event.Trigger == "provider-retention" {
				status.LastResult = "retention_failed"
			}
			break
		}
	}
	provider, ok := s.BackupProvider().(*ResticProvider)
	if !ok {
		return status, nil
	}
	snapshots, err := provider.List(ctx)
	if err != nil {
		return model.ResticStatus{}, err
	}
	stats, err := provider.Stats(ctx)
	if err != nil {
		return model.ResticStatus{}, err
	}
	status.Enabled = true
	status.SnapshotCount = len(snapshots)
	status.RepositorySizeBytes = stats.RepositorySizeBytes
	return status, nil
}
