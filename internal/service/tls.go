package service

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// TLS material lives in <dataDir>/tls, never under uploads: Node-RED serves
// uploads publicly through httpStatic, and a private key must not be reachable
// there. The directory is 0700 and every file 0600.
const (
	tlsDirName = "tls"
	// MaxTLSFileBytes caps one uploaded PEM file; a long certificate chain is
	// a few KiB.
	MaxTLSFileBytes = 256 << 10
	// dockerDataMount is where Node-RED sees the data directory in a container.
	dockerDataMount = "/data"
)

var (
	ErrTLSUnknownKind    = errors.New("unknown TLS file kind")
	ErrTLSInvalidPEM     = errors.New("the file is not a valid PEM file of the expected kind")
	ErrTLSPathUnmappable = errors.New("the Node-RED container does not share the data directory, so it cannot read an uploaded TLS file")
	ErrTLSDirUnsafe      = errors.New("the tls directory is not a plain directory inside the data directory")
)

// openDataRoot opens the data directory as an os.Root: every later operation
// resolves inside it, so a symlink can never lead a write out of the tree.
func (s *ConfigService) openDataRoot() (*os.Root, error) {
	dir := filepath.Dir(s.tlsDir())
	// #nosec G703 -- dir is the NRCC-owned data directory, not request input.
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open data directory: %w", err)
	}
	return root, nil
}

// openPrivateTLSRoot returns the tls directory of dataRoot as a root of its
// own, creating it (0700) when absent and tightening an existing one to 0700.
// A symlink or a plain file at that name is refused, even when the link stays
// inside the data directory (it could aim the key at the public uploads
// directory). The returned root is bound to the directory that was verified,
// so swapping the name afterwards changes nothing.
func openPrivateTLSRoot(dataRoot *os.Root) (*os.Root, error) {
	info, err := dataRoot.Lstat(tlsDirName)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := dataRoot.Mkdir(tlsDirName, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create tls directory: %w", err)
		}
	case err != nil:
		return nil, fmt.Errorf("inspect tls directory: %w", err)
	case !info.IsDir():
		return nil, ErrTLSDirUnsafe
	}
	tlsRoot, err := dataRoot.OpenRoot(tlsDirName)
	if err != nil {
		return nil, fmt.Errorf("open tls directory: %w", err)
	}
	opened, statErr := tlsRoot.Stat(".")
	named, lstatErr := dataRoot.Lstat(tlsDirName)
	if statErr != nil || lstatErr != nil || !named.IsDir() || !os.SameFile(named, opened) {
		_ = tlsRoot.Close()
		return nil, ErrTLSDirUnsafe
	}
	if err := tlsRoot.Chmod(".", 0o700); err != nil {
		_ = tlsRoot.Close()
		return nil, fmt.Errorf("secure tls directory: %w", err)
	}
	return tlsRoot, nil
}

// tlsFileStems fixes the stored file name prefix per kind, so an upload never
// chooses its own path. Each upload is stored as <stem>-<content hash>.pem:
// the file Node-RED uses now is never overwritten, and only an applied
// configuration switches settings.js to the new path.
var tlsFileStems = map[string]string{"key": "key", "cert": "cert", "ca": "ca"}

// tlsHashLen is the number of hex digits of the content hash in a stored name.
const tlsHashLen = 12

// tlsStoredName is the content-addressed file name of an upload.
func tlsStoredName(stem string, data []byte) string {
	sum := sha256.Sum256(data)
	return stem + "-" + hex.EncodeToString(sum[:])[:tlsHashLen] + ".pem"
}

// isStoredTLSName reports whether name is a file NRCC stored for stem: a
// content-addressed upload or the fixed <stem>.pem of earlier versions.
func isStoredTLSName(stem, name string) bool {
	if name == stem+".pem" {
		return true
	}
	hash, ok := strings.CutPrefix(name, stem+"-")
	if !ok {
		return false
	}
	hash, ok = strings.CutSuffix(hash, ".pem")
	if !ok || len(hash) != tlsHashLen {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

// tlsDir is the absolute directory TLS files are stored in.
func (s *ConfigService) tlsDir() string {
	dir, err := filepath.Abs(s.dataDir)
	if err != nil {
		dir = s.dataDir
	}
	return filepath.Join(dir, tlsDirName)
}

// nodeRedEnvironment reports how Node-RED is installed; the zero value (no
// host service) behaves like a native install.
func (s *ConfigService) nodeRedEnvironment() model.NodeRedEnvironment {
	if s.detectNodeRed != nil {
		return s.detectNodeRed()
	}
	if s.hostSvc == nil {
		return model.NodeRedEnvironment{}
	}
	return s.hostSvc.Detect().NodeRed
}

// nodeRedPathFor maps a host path to the path Node-RED sees. Native installs
// share the host filesystem; a Docker install sees the bind-mounted data
// directory under /data. ok is false when the file is not reachable from the
// container.
func nodeRedPathFor(env model.NodeRedEnvironment, hostPath string) (string, bool) {
	if env.Mode != model.InstallationModeDocker {
		return hostPath, true
	}
	if env.UserDir == "" {
		return "", false
	}
	rel, err := filepath.Rel(env.UserDir, hostPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return path.Join(dockerDataMount, filepath.ToSlash(rel)), true
}

// StoreTLSFile validates an uploaded PEM file and stores it under a
// content-addressed name for kind ("key", "cert" or "ca"). It returns the path
// Node-RED must use in settings.js. Nothing is written when the kind or
// content is rejected or the file would be invisible to Node-RED. Older files
// of the same kind that the stored configuration no longer references are
// removed, so replaced keys do not linger in the data directory or backups.
func (s *ConfigService) StoreTLSFile(kind string, data []byte) (string, error) {
	stem, ok := tlsFileStems[kind]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrTLSUnknownKind, kind)
	}
	if err := validateTLSUpload(kind, data); err != nil {
		return "", err
	}
	name := tlsStoredName(stem, data)
	hostPath := filepath.Join(s.tlsDir(), name)
	nodeRedPath, ok := nodeRedPathFor(s.nodeRedEnvironment(), hostPath)
	if !ok {
		return "", ErrTLSPathUnmappable
	}

	dataRoot, err := s.openDataRoot()
	if err != nil {
		return "", err
	}
	defer func() { _ = dataRoot.Close() }()
	tlsRoot, err := openPrivateTLSRoot(dataRoot)
	if err != nil {
		return "", err
	}
	defer func() { _ = tlsRoot.Close() }()

	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return "", fmt.Errorf("name tls temp file: %w", err)
	}
	tmpName := ".upload-" + hex.EncodeToString(suffix)
	tmp, err := tlsRoot.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("create tls temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = tlsRoot.Remove(tmpName)
		return "", fmt.Errorf("write tls file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = tlsRoot.Remove(tmpName)
		return "", fmt.Errorf("write tls file: %w", err)
	}
	if err := tlsRoot.Rename(tmpName, name); err != nil {
		_ = tlsRoot.Remove(tmpName)
		return "", fmt.Errorf("publish tls file: %w", err)
	}
	s.pruneTLSFiles(tlsRoot, stem, name)
	return nodeRedPath, nil
}

// pruneTLSFiles removes the files stored for stem that are neither keep nor
// referenced by the stored configuration. Pruning is best effort: when the
// configuration cannot be read nothing is removed.
func (s *ConfigService) pruneTLSFiles(tlsRoot *os.Root, stem, keep string) {
	cfg, _, err := s.patchBase()
	if err != nil {
		return
	}
	referenced := httpsTLSNames(cfg.Https)
	referenced[keep] = true
	removeStoredTLSFiles(tlsRoot, func(name string) bool { return isStoredTLSName(stem, name) && !referenced[name] })
}

// pruneSwitchedTLSFiles removes the stored files previous referenced and
// committed no longer does, after a configuration switching https paths was
// saved or applied. Files neither configuration references (an upload staged
// for a later apply) are kept. Best effort: a failure leaves the files for
// the next prune.
func (s *ConfigService) pruneSwitchedTLSFiles(previous, committed *model.HttpsConfig) {
	switched := httpsTLSNames(previous)
	for name := range httpsTLSNames(committed) {
		delete(switched, name)
	}
	if len(switched) == 0 {
		return
	}
	dataRoot, err := s.openDataRoot()
	if err != nil {
		return
	}
	defer func() { _ = dataRoot.Close() }()
	tlsRoot, err := openPrivateTLSRoot(dataRoot)
	if err != nil {
		return
	}
	defer func() { _ = tlsRoot.Close() }()
	removeStoredTLSFiles(tlsRoot, func(name string) bool {
		if !switched[name] {
			return false
		}
		for _, stem := range tlsFileStems {
			if isStoredTLSName(stem, name) {
				return true
			}
		}
		return false
	})
}

// pruneAfterApply prunes against the configuration a successful structured
// apply committed.
func (s *ConfigService) pruneAfterApply(state *StructuredApplyInput) {
	if state != nil {
		s.pruneSwitchedTLSFiles(state.Previous.Https, state.Committed.Https)
	}
}

// httpsTLSNames is the set of file base names an https block references.
func httpsTLSNames(https *model.HttpsConfig) map[string]bool {
	names := map[string]bool{}
	if https == nil {
		return names
	}
	for _, p := range []string{https.Key, https.Cert, https.CA} {
		if p != "" {
			names[path.Base(filepath.ToSlash(p))] = true
		}
	}
	return names
}

// removeStoredTLSFiles removes every regular file of tlsRoot that remove
// selects. Failures are ignored: pruning is best effort.
func removeStoredTLSFiles(tlsRoot *os.Root, remove func(name string) bool) {
	dir, err := tlsRoot.Open(".")
	if err != nil {
		return
	}
	entries, err := dir.ReadDir(-1)
	_ = dir.Close()
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && remove(entry.Name()) {
			_ = tlsRoot.Remove(entry.Name())
		}
	}
}

// pemBlocks decodes every PEM block in data.
func pemBlocks(data []byte) []*pem.Block {
	var blocks []*pem.Block
	for {
		block, rest := pem.Decode(data)
		if block == nil {
			return blocks
		}
		blocks = append(blocks, block)
		data = rest
	}
}

func isPrivateKeyBlock(block *pem.Block) bool {
	return strings.HasSuffix(block.Type, "PRIVATE KEY")
}

// validateTLSUpload is the upload-time sanity check: a key file holds a
// private key block (possibly encrypted, so it is not parsed here) and a
// cert or CA file holds only certificates that parse.
func validateTLSUpload(kind string, data []byte) error {
	blocks := pemBlocks(data)
	if len(blocks) == 0 {
		return ErrTLSInvalidPEM
	}
	if kind == "key" {
		for _, block := range blocks {
			if isPrivateKeyBlock(block) {
				return nil
			}
		}
		return ErrTLSInvalidPEM
	}
	for _, block := range blocks {
		if block.Type != "CERTIFICATE" {
			return ErrTLSInvalidPEM
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return ErrTLSInvalidPEM
		}
	}
	return nil
}
