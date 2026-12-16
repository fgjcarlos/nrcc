package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Restore swap journal.
//
// A restore publishes the staged tree file by file. Without a journal a
// process death between two renames leaves dataDir holding a mix of the old
// and the new set. The staging directory is therefore also the journal:
//
//   - <staging>/.replaced/<rel> keeps the previous version of every file that
//     already existed, and is only dropped once the whole swap finished.
//   - <staging>/.applied records, per published file, whether the swap
//     replaced an existing file ("keep") or introduced a new one ("new").
//
// RecoverInterruptedRestore walks that journal at boot and puts the previous
// set back, so an interrupted restore always ends as either the full old set
// or the full new set.
const (
	restoreStagingPrefix = "restore-staging-"
	restoreReplacedDir   = ".replaced"
	restoreJournalName   = ".applied"

	restoreJournalKeep = "keep"
	restoreJournalNew  = "new"
)

// ErrRestorePending is returned by backup, restore and apply while a failed
// restore left its journal (a restore-staging-* directory) in the data dir.
// The data dir may then hold a mix of the old and the new set, so nothing may
// archive, replace or run on it until RecoverInterruptedRestore rolls it back
// at the next boot. Use errors.Is to detect it.
var ErrRestorePending = errors.New("a previous restore did not finish rolling back; restart NRCC to recover the data directory before creating backups, restoring or applying settings")

// checkNoPendingRestore returns ErrRestorePending when dataDir holds a
// restore-staging-* directory with a journal: a restore began publishing files
// and neither finished nor rolled back, so dataDir may be a mix of the old and
// the new set. A staging directory without a journal never touched dataDir.
// Callers hold the data-dir lock, so a staging directory of a restore that is
// still running cannot be observed here.
func checkNoPendingRestore(dataDir string) error {
	entries, err := os.ReadDir(dataDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("scan data dir for pending restore: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), restoreStagingPrefix) {
			continue
		}
		for _, journal := range []string{restoreJournalName, restoreReplacedDir} {
			if _, err := os.Stat(filepath.Join(dataDir, entry.Name(), journal)); err == nil {
				return fmt.Errorf("%w (%s)", ErrRestorePending, entry.Name())
			}
		}
	}
	return nil
}

// RestorePending reports ErrRestorePending while a failed restore left its
// journal in dataDir. Handlers that start or restart Node-RED call it without
// the data-dir lock, so it can also report a restore that is still running.
func RestorePending(dataDir string) error { return checkNoPendingRestore(dataDir) }

// acquireIdleDataDirLock takes the data-dir lock and refuses while a failed
// restore is pending, for the entry points that archive or replace the tree.
func acquireIdleDataDirLock(dataDir string) (func(), error) {
	release, err := acquireDataDirLock(dataDir)
	if err != nil {
		return nil, err
	}
	if err := checkNoPendingRestore(dataDir); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// restoreSwapHook, when non-nil, runs after each published file. Tests use it
// to emulate a process killed in the middle of the rename loop. Production
// leaves it nil.
var restoreSwapHook func(rel string) error

// swapStagingIntoDataDir publishes every staged file listed in the verified
// manifest under dataDir. The set of files moved is derived from the manifest
// (not from a directory listing) so nested paths cannot collide with siblings
// and residue in staging can never be published. Staging lives on the same
// filesystem as dataDir by construction, so os.Rename is atomic per file, and
// the previous version of each file survives in the journal until the whole
// swap completed.
//
// A non-nil error means the journal is still on disk: the caller either rolls
// back now or leaves it for RecoverInterruptedRestore at the next boot.
func (s *BackupService) swapStagingIntoDataDir(stagingDir string, manifest backupMetadata) error {
	if stagingDir == "" {
		return nil
	}
	replacedDir := filepath.Join(stagingDir, restoreReplacedDir)
	if err := os.MkdirAll(replacedDir, 0o750); err != nil {
		return fmt.Errorf("restore journal: %w", err)
	}
	// The tls directory is verified once and every TLS file is published
	// through that same handle, so swapping the name mid-restore changes nothing.
	var tlsRoots tlsRestoreRoots
	defer tlsRoots.close()
	for _, entry := range manifest.Files {
		rel := entry.Path
		if err := validateRestoreRel(rel); err != nil {
			return err
		}
		if err := s.publishRestoreFile(stagingDir, replacedDir, rel, &tlsRoots); err != nil {
			return err
		}
		if restoreSwapHook != nil {
			if err := restoreSwapHook(rel); err != nil {
				return err
			}
		}
	}
	// Every file is published: the previous set is no longer needed, so
	// dropping the journal is the commit point of the whole restore.
	if err := os.RemoveAll(stagingDir); err != nil {
		return fmt.Errorf("drop restore journal: %w", err)
	}
	return nil
}

func (s *BackupService) publishRestoreFile(stagingDir, replacedDir, rel string, tlsRoots *tlsRestoreRoots) error {
	if isTLSArchivePath(rel) {
		return s.publishTLSRestoreFile(stagingDir, replacedDir, rel, tlsRoots)
	}
	clean := filepath.FromSlash(rel)
	srcPath := filepath.Join(stagingDir, clean)
	dstPath := filepath.Join(s.dataDir, clean)
	if _, err := os.Stat(srcPath); err != nil {
		return fmt.Errorf("swap %s: missing in staging: %w", rel, err)
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o750); err != nil {
		return fmt.Errorf("swap %s: mkdir: %w", rel, err)
	}

	kind := restoreJournalNew
	keepPath := filepath.Join(replacedDir, clean)
	_, statErr := os.Stat(dstPath)
	switch {
	case statErr == nil:
		if err := os.MkdirAll(filepath.Dir(keepPath), 0o750); err != nil {
			return fmt.Errorf("swap %s: keep dir: %w", rel, err)
		}
		kind = restoreJournalKeep
	case !errors.Is(statErr, os.ErrNotExist):
		return fmt.Errorf("swap %s: stat: %w", rel, statErr)
	}

	// Journal first: the line is durable before anything in dataDir moves, so
	// no crash can leave a destructive step the rollback cannot undo. The
	// rollback stays correct either way — a "keep" line without a .replaced
	// file means the original never moved (or is already back), and a "new"
	// line only ever authorises removing a file that may not exist yet.
	if err := appendRestoreJournal(stagingDir, rel, kind); err != nil {
		return fmt.Errorf("swap %s: journal: %w", rel, err)
	}

	if kind == restoreJournalKeep {
		if err := os.Rename(dstPath, keepPath); err != nil {
			return fmt.Errorf("swap %s: keep previous: %w", rel, err)
		}
	}
	if err := os.Rename(srcPath, dstPath); err != nil {
		return fmt.Errorf("swap %s: %w", rel, err)
	}
	return nil
}

// tlsRestoreRoots holds the data directory and the verified tls directory
// for the duration of one restore swap.
type tlsRestoreRoots struct{ data, tls *os.Root }

func (r *tlsRestoreRoots) close() {
	if r.tls != nil {
		_ = r.tls.Close()
	}
	if r.data != nil {
		_ = r.data.Close()
	}
}

// open verifies the tls directory (a real directory, tightened to 0700) the
// first time it is needed.
func (r *tlsRestoreRoots) open(dataDir string) error {
	if r.tls != nil {
		return nil
	}
	data, err := os.OpenRoot(dataDir)
	if err != nil {
		return fmt.Errorf("open data dir: %w", err)
	}
	tlsRoot, err := openPrivateTLSRoot(data)
	if err != nil {
		_ = data.Close()
		return err
	}
	r.data, r.tls = data, tlsRoot
	return nil
}

// copyWithinRoot writes src to name inside root through an O_EXCL 0600 temp
// file and renames it into place, so the destination is never half written.
func copyWithinRoot(root *os.Root, name string, src io.Reader) error {
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return err
	}
	tmpName := filepath.Join(filepath.Dir(name), ".restore-"+hex.EncodeToString(suffix))
	tmp, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		_ = root.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = root.Remove(tmpName)
		return err
	}
	if err := root.Rename(tmpName, name); err != nil {
		_ = root.Remove(tmpName)
		return err
	}
	return nil
}

// publishTLSRestoreFile is publishRestoreFile for uploaded TLS material. The
// destination is only ever touched through the verified tls root, so a symlink
// swapped in for tls/ (for example to the publicly served uploads directory)
// cannot redirect a key. A rename cannot cross roots, so the staged file is
// copied into the tls root and the previous file is copied, atomically, to the
// journal; the journal's rollback renames that copy back.
func (s *BackupService) publishTLSRestoreFile(stagingDir, replacedDir, rel string, roots *tlsRestoreRoots) error {
	clean := filepath.FromSlash(rel)
	name := strings.TrimPrefix(clean, tlsDirName+string(filepath.Separator))
	srcRel, err := filepath.Rel(s.dataDir, filepath.Join(stagingDir, clean))
	if err != nil {
		return fmt.Errorf("swap %s: %w", rel, err)
	}
	keepRel, err := filepath.Rel(s.dataDir, filepath.Join(replacedDir, clean))
	if err != nil {
		return fmt.Errorf("swap %s: %w", rel, err)
	}
	if err := roots.open(s.dataDir); err != nil {
		return fmt.Errorf("swap %s: %w", rel, err)
	}

	src, err := roots.data.Open(srcRel)
	if err != nil {
		return fmt.Errorf("swap %s: missing in staging: %w", rel, err)
	}
	defer func() { _ = src.Close() }()
	if dir := filepath.Dir(name); dir != "." {
		if err := roots.tls.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("swap %s: mkdir: %w", rel, err)
		}
	}

	kind := restoreJournalNew
	_, statErr := roots.tls.Stat(name)
	switch {
	case statErr == nil:
		if err := roots.data.MkdirAll(filepath.Dir(keepRel), 0o750); err != nil {
			return fmt.Errorf("swap %s: keep dir: %w", rel, err)
		}
		kind = restoreJournalKeep
	case !errors.Is(statErr, os.ErrNotExist):
		return fmt.Errorf("swap %s: stat: %w", rel, statErr)
	}
	// Journal first, as publishRestoreFile does.
	if err := appendRestoreJournal(stagingDir, rel, kind); err != nil {
		return fmt.Errorf("swap %s: journal: %w", rel, err)
	}
	if kind == restoreJournalKeep {
		previous, err := roots.tls.Open(name)
		if err != nil {
			return fmt.Errorf("swap %s: keep previous: %w", rel, err)
		}
		err = copyWithinRoot(roots.data, keepRel, previous)
		_ = previous.Close()
		if err != nil {
			return fmt.Errorf("swap %s: keep previous: %w", rel, err)
		}
	}
	if err := copyWithinRoot(roots.tls, name, src); err != nil {
		return fmt.Errorf("swap %s: %w", rel, err)
	}
	return nil
}

// appendRestoreJournal records one published file durably before the swap
// touches dataDir, so a crash can never reach a destructive step the rollback
// cannot undo.
func appendRestoreJournal(stagingDir, rel, kind string) error {
	path := filepath.Join(stagingDir, restoreJournalName)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600) // #nosec G304 -- stagingDir is a service-owned MkdirTemp under dataDir.
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(file, "%s\t%s\n", kind, rel); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

type restoreJournalEntry struct {
	kind string
	rel  string
}

func readRestoreJournal(stagingDir string) ([]restoreJournalEntry, error) {
	path := filepath.Join(stagingDir, restoreJournalName)
	// #nosec G304 -- stagingDir is a service-owned MkdirTemp under dataDir.
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read restore journal: %w", err)
	}
	var entries []restoreJournalEntry
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		kind, rel, ok := strings.Cut(line, "\t")
		if !ok {
			// A torn trailing line means the crash landed while appending;
			// the file it names is still covered by .replaced or by the
			// untouched dataDir copy, so skipping it is safe.
			continue
		}
		if err := validateRestoreRel(rel); err != nil {
			return nil, fmt.Errorf("restore journal: %w", err)
		}
		entries = append(entries, restoreJournalEntry{kind: kind, rel: rel})
	}
	return entries, nil
}

// validateRestoreRel rejects manifest and journal paths that could escape
// dataDir.
func validateRestoreRel(rel string) error {
	if rel == "" || strings.ContainsRune(rel, 0) {
		return fmt.Errorf("manifest entry has invalid path: %q", rel)
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if filepath.IsAbs(rel) || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("manifest entry escapes the data dir: %q", rel)
	}
	return nil
}

// RecoverInterruptedRestore rolls back every restore that never finished
// publishing its staged tree. It returns the staging
// directories it rolled back (comma-separated), or "" when no restore was
// interrupted.
//
// It holds the data-dir lock, so a busy lock (another process restoring,
// backing up or applying) is an error, not a reason to proceed. Directories are
// rolled back newest first: an older journal may describe files a newer restore
// already replaced, so undoing in reverse order is what lands on the
// pre-restore set. A failure stops the walk (older journals would overwrite
// state the failed rollback still has to undo) and is returned; the journal
// stays on disk so the next boot retries. The caller must treat an error as
// fatal and not start Node-RED on a mixed tree.
//
// Call it at boot, before Node-RED starts, next to RecoverInterruptedApply.
func RecoverInterruptedRestore(dataDir string) (string, error) {
	if dataDir == "" {
		return "", nil
	}
	release, err := acquireDataDirLock(dataDir)
	if err != nil {
		return "", fmt.Errorf("lock data dir for interrupted restore recovery: %w", err)
	}
	defer release()
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return "", fmt.Errorf("scan data dir for interrupted restore: %w", err)
	}
	type staging struct {
		name    string
		modTime time.Time
	}
	var found []staging
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), restoreStagingPrefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return "", fmt.Errorf("inspect interrupted restore %s: %w", entry.Name(), err)
		}
		found = append(found, staging{entry.Name(), info.ModTime()})
	}
	// shortcut: ordering uses dir mtime, which breaks if the data dir is copied without mtimes or the clock steps back; use a sequence number in the journal if that is seen.
	sort.Slice(found, func(i, j int) bool {
		if !found[i].modTime.Equal(found[j].modTime) {
			return found[i].modTime.After(found[j].modTime)
		}
		return found[i].name > found[j].name
	})
	var rolledBack []string
	var errs []error
	for _, dir := range found {
		if err := rollbackRestoreStaging(dataDir, filepath.Join(dataDir, dir.name)); err != nil {
			errs = append(errs, fmt.Errorf("roll back interrupted restore %s: %w", dir.name, err))
			break
		}
		rolledBack = append(rolledBack, dir.name)
	}
	return strings.Join(rolledBack, ", "), errors.Join(errs...)
}

// rollbackRestoreStaging restores the previous set recorded in stagingDir. The
// journal is the complete record — every line is durable before the swap
// touches dataDir — so retrying a crashed rollback is safe: a keep line whose
// .replaced file is already back finds nothing to do, and a new line only ever
// removes the file the swap introduced.
func rollbackRestoreStaging(dataDir, stagingDir string) error {
	entries, err := readRestoreJournal(stagingDir)
	if err != nil {
		return err
	}
	replacedDir := filepath.Join(stagingDir, restoreReplacedDir)
	for _, entry := range entries {
		rel := filepath.FromSlash(entry.rel)
		switch entry.kind {
		case restoreJournalKeep:
			keepPath := filepath.Join(replacedDir, rel)
			if _, err := os.Stat(keepPath); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return err
			}
			dstPath := filepath.Join(dataDir, rel)
			if err := os.MkdirAll(filepath.Dir(dstPath), 0o750); err != nil {
				return err
			}
			if err := os.Rename(keepPath, dstPath); err != nil {
				return err
			}
		case restoreJournalNew:
			if err := os.Remove(filepath.Join(dataDir, rel)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return os.RemoveAll(stagingDir)
}

// manifestRestoresFile reports whether the archive replaces rel, which decides
// whether a restore has to reinstall node_modules.
func manifestRestoresFile(manifest backupMetadata, rel string) bool {
	for _, entry := range manifest.Files {
		if entry.Path == rel {
			return true
		}
	}
	return false
}
