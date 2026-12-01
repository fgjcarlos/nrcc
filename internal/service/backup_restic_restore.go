package service

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// RestoreProviderSnapshot imports a legacy provider snapshot of a local NRCC
// archive, validates it in staging, then runs the same safety-backed atomic
// restore used for local backups. Restic snapshots preserve the original
// absolute archive path below the requested restore target.
func (s *BackupService) RestoreProviderSnapshot(ctx context.Context, remoteID string) (string, error) {
	release, err := acquireIdleDataDirLock(s.dataDir)
	if err != nil {
		return "", err
	}
	defer release()

	provider := s.BackupProvider()
	if _, ok := provider.(NoopProvider); ok {
		return "", errors.New("remote backup provider is not configured")
	}
	if err := os.MkdirAll(s.dataDir, 0o750); err != nil {
		return "", fmt.Errorf("create data directory: %w", err)
	}
	restoreDir, err := os.MkdirTemp(s.dataDir, "restic-restore-download-")
	if err != nil {
		return "", fmt.Errorf("create remote restore staging: %w", err)
	}
	defer func() { _ = os.RemoveAll(restoreDir) }()

	target := filepath.Join(restoreDir, "snapshot")
	if err := provider.Restore(ctx, remoteID, target, s.dataDir); err != nil {
		return "", err
	}
	stagingRoot, err := os.OpenRoot(target)
	if err != nil {
		return "", fmt.Errorf("open remote restore staging: %w", err)
	}
	defer func() { _ = stagingRoot.Close() }()
	archivePath, err := findRestoredArchive(target)
	if err != nil {
		return "", err
	}
	if err := s.validateRestoreArchive(stagingRoot, archivePath); err != nil {
		return "", fmt.Errorf("remote snapshot is not a valid NRCC backup: %w", err)
	}

	id := uuid.NewString()
	if err := os.MkdirAll(s.backupDir, 0o750); err != nil {
		return "", fmt.Errorf("create backups directory: %w", err)
	}
	importedPath := filepath.Join(s.backupDir, id+".zip")
	if err := copyArchiveAtomically(stagingRoot, archivePath, importedPath); err != nil {
		return "", fmt.Errorf("stage remote backup archive: %w", err)
	}
	defer func() { _ = os.Remove(importedPath) }()
	return s.restoreWithSafetyBackup(id)
}

func findRestoredArchive(root string) (string, error) {
	var archives []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.Type().IsRegular() || !strings.EqualFold(filepath.Ext(entry.Name()), ".zip") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		archives = append(archives, relative)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("scan restored snapshot: %w", err)
	}
	if len(archives) != 1 {
		return "", fmt.Errorf("remote snapshot must contain exactly one NRCC backup archive")
	}
	return archives[0], nil
}

func (s *BackupService) validateRestoreArchive(root *os.Root, path string) error {
	file, err := root.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	reader, err := zip.NewReader(file, info.Size())
	if err != nil {
		return err
	}
	manifest, err := verifyArchiveManifest(reader)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBackupCorrupt, err)
	}
	stagingDir, err := s.stageRestore(reader, manifest)
	if err != nil {
		return err
	}
	if stagingDir != "" {
		if err := os.RemoveAll(stagingDir); err != nil {
			return fmt.Errorf("remove validation staging: %w", err)
		}
	}
	return nil
}

func copyArchiveAtomically(root *os.Root, src, dst string) error {
	in, err := root.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.CreateTemp(filepath.Dir(dst), ".remote-restore-*.tmp")
	if err != nil {
		return err
	}
	tmp := out.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err := out.Chmod(0o600); err != nil {
		_ = out.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
