package service

import (
	"crypto/x509"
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
)

// tlsFileNames fixes the stored file name per kind, so an upload never
// chooses its own path.
var tlsFileNames = map[string]string{"key": "key.pem", "cert": "cert.pem", "ca": "ca.pem"}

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

// StoreTLSFile validates an uploaded PEM file and stores it as the fixed file
// for kind ("key", "cert" or "ca"). It returns the path Node-RED must use in
// settings.js. Nothing is written when the kind or content is rejected or the
// file would be invisible to Node-RED.
func (s *ConfigService) StoreTLSFile(kind string, data []byte) (string, error) {
	name, ok := tlsFileNames[kind]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrTLSUnknownKind, kind)
	}
	if err := validateTLSUpload(kind, data); err != nil {
		return "", err
	}
	hostPath := filepath.Join(s.tlsDir(), name)
	nodeRedPath, ok := nodeRedPathFor(s.nodeRedEnvironment(), hostPath)
	if !ok {
		return "", ErrTLSPathUnmappable
	}

	dir := s.tlsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create tls directory: %w", err)
	}
	// MkdirAll leaves an existing directory's mode alone.
	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // G302 a directory needs the execute bit; 0700 is owner-only.
		return "", fmt.Errorf("secure tls directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".upload-*") // 0600
	if err != nil {
		return "", fmt.Errorf("create tls temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return "", fmt.Errorf("write tls file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return "", fmt.Errorf("write tls file: %w", err)
	}
	if err := os.Rename(tmp.Name(), hostPath); err != nil {
		_ = os.Remove(tmp.Name())
		return "", fmt.Errorf("publish tls file: %w", err)
	}
	return nodeRedPath, nil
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
