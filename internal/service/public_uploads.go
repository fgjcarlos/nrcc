package service

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// PublicUploadsDir is the directory under the data dir that Node-RED serves
// unauthenticated through httpStatic. It is a derived copy that only ever
// holds validated images from <dataDir>/uploads; everything else in uploads
// stays out of Node-RED's reach.
const PublicUploadsDir = "uploads-public"

// MaxPublicImageBytes is the largest upload that may be served publicly.
const MaxPublicImageBytes = 2 * 1024 * 1024

// publicImageExtensions are the file extensions an upload may carry to be
// published. Node-RED derives Content-Type from the extension, so an image
// payload named "x.html" must not be served from its origin.
var publicImageExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".ico": true,
}

// PublicImageContentType applies the public-image rule to the leading bytes
// of an upload: the sniffed payload must be an image.
func PublicImageContentType(head []byte) (string, bool) {
	contentType := http.DetectContentType(head)
	return contentType, strings.HasPrefix(contentType, "image/")
}

// SyncPublicUpload publishes <dataDir>/uploads/<name> into the public
// directory when it is a validated image (regular file, <= 2 MiB, image
// payload, image extension) and removes any public copy otherwise, so the
// public directory never outlives or contradicts its source.
func SyncPublicUpload(dataDir, name string) error {
	if name == "" || name == "." || name == ".." || name != filepath.Base(name) {
		return fmt.Errorf("invalid upload name %q", name)
	}
	src := filepath.Join(dataDir, "uploads", name)
	dst := filepath.Join(dataDir, PublicUploadsDir, name)

	ok, err := publishableImage(src, name)
	if err != nil {
		return err
	}
	if !ok {
		if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("unpublish %s: %w", name, err)
		}
		return nil
	}
	return copyPublic(src, dst)
}

// publishableImage reports whether src passes the public-image rule.
func publishableImage(src, name string) (bool, error) {
	if !publicImageExtensions[strings.ToLower(filepath.Ext(name))] {
		return false, nil
	}
	info, err := os.Lstat(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	// A symlink could point outside uploads; only real files are published.
	if !info.Mode().IsRegular() || info.Size() > MaxPublicImageBytes {
		return false, nil
	}
	// #nosec G304 -- src is <dataDir>/uploads/<base name> (validated by the caller).
	f, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	_, ok := PublicImageContentType(head[:n])
	return ok, nil
}

// copyPublic atomically replaces dst with a copy of src.
func copyPublic(src, dst string) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return err
	}
	// #nosec G304 -- src is <dataDir>/uploads/<base name> (validated by the caller).
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp, err := os.CreateTemp(dir, ".publish-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after a successful rename
	// Bound the copy so a file that grew after the size check stays under the cap.
	if _, err := io.Copy(tmp, io.LimitReader(in, MaxPublicImageBytes+1)); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// #nosec G302 -- the copy is a public image by definition; Node-RED may run as another user.
	if err := os.Chmod(tmp.Name(), 0644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// SyncPublicUploads reconciles the public directory with the uploads
// directory: every validated image is published, everything else (stale
// copies, files that stopped being images, foreign files) is removed from the
// public directory. Uploads are only read, never modified, and the call is
// idempotent.
//
// shortcut: subdirectories inside the public directory are left alone, nothing creates them; upgrade if that changes.
func SyncPublicUploads(dataDir string) error {
	pub := filepath.Join(dataDir, PublicUploadsDir)
	if err := os.MkdirAll(pub, 0750); err != nil {
		return err
	}
	sources, err := os.ReadDir(filepath.Join(dataDir, "uploads"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	seen := make(map[string]bool, len(sources))
	var errs []error
	for _, entry := range sources {
		if entry.IsDir() {
			continue
		}
		seen[entry.Name()] = true
		if skipFreshCopy(filepath.Join(dataDir, "uploads", entry.Name()), filepath.Join(pub, entry.Name())) {
			continue
		}
		if err := SyncPublicUpload(dataDir, entry.Name()); err != nil {
			errs = append(errs, err)
		}
	}
	published, err := os.ReadDir(pub)
	if err != nil {
		return err
	}
	for _, entry := range published {
		if entry.IsDir() || seen[entry.Name()] {
			continue
		}
		if err := os.Remove(filepath.Join(pub, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// skipFreshCopy is true when dst is a same-size copy no older than the regular
// file src, the state a previous sync leaves behind; anything else is
// re-validated by SyncPublicUpload.
func skipFreshCopy(src, dst string) bool {
	s, err := os.Lstat(src)
	if err != nil {
		return false
	}
	d, err := os.Lstat(dst)
	if err != nil {
		return false
	}
	return s.Mode().IsRegular() && d.Mode().IsRegular() && s.Size() == d.Size() && !d.ModTime().Before(s.ModTime())
}
