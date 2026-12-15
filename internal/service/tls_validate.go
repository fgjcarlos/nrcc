package service

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1" //nolint:gosec // G505 hmacWithSHA1 is the PBKDF2 default older PKCS#8 files use; it is only read, never chosen.
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// maxTLSFileReadBytes bounds what validation reads from a configured path.
const maxTLSFileReadBytes = 4 << 20

// validateHTTPSChange is the K3 check for the TLS listener. A changed https
// block is checked in full. An unchanged one is still re-checked for the files
// NRCC manages (under <dataDir>/tls): NRCC can always read those, so a broken
// pair left by an upload is caught on the next save, apply or validation.
// Hand-written paths elsewhere are left alone until the block changes, so an
// unrelated save is never rejected for a file NRCC cannot judge (for example
// one readable only by the Node-RED user).
func (s *ConfigService) validateHTTPSChange(previous, candidate *model.HttpsConfig) error {
	if candidate == nil {
		return nil
	}
	if reflect.DeepEqual(previous, candidate) {
		return s.validateHTTPSFilesWhere(candidate, s.isManagedTLSPath)
	}
	return s.validateHTTPSFiles(candidate)
}

// isManagedTLSPath reports whether a configured path (as Node-RED sees it)
// is a file under <dataDir>/tls that NRCC can read: the native host path, or
// the /data/tls mapping of a Docker install.
func (s *ConfigService) isManagedTLSPath(env model.NodeRedEnvironment, nodeRedPath string) bool {
	hostPath, ok := hostPathFor(env, nodeRedPath)
	if !ok {
		return false
	}
	if env.Mode == model.InstallationModeDocker {
		return strings.HasPrefix(path.Clean(nodeRedPath), dockerDataMount+"/"+tlsDirName+"/")
	}
	return strings.HasPrefix(filepath.Clean(hostPath), s.tlsDir()+string(filepath.Separator))
}

// ValidateChange is the dry-run counterpart of save/apply: the structural
// Validate plus, when inspectFiles is set, the TLS file checks of a changed
// https block. The write-only passphrase an echoed form omits is restored from
// the stored configuration first, as a save does. Callers allow inspectFiles
// only for roles that may learn what the filesystem holds.
func (s *ConfigService) ValidateChange(cfg model.NodeRedConfig, inspectFiles bool) error {
	if err := s.Validate(cfg); err != nil {
		return err
	}
	if !inspectFiles {
		return nil
	}
	base, _, err := s.patchBase()
	if err != nil {
		return err
	}
	preserveWriteOnlySecrets(&base, &cfg)
	return s.validateHTTPSChange(base.Https, cfg.Https)
}

// validateHTTPSFiles checks that each configured TLS path exists, is readable
// and parses as PEM, that the key matches the certificate, and that the
// passphrase decrypts an encrypted key. Every error starts with the form
// field it concerns. A path NRCC cannot map to a host file is skipped, never
// rejected.
func (s *ConfigService) validateHTTPSFiles(https *model.HttpsConfig) error {
	return s.validateHTTPSFilesWhere(https, nil)
}

// validateHTTPSFilesWhere is validateHTTPSFiles limited to the paths include
// accepts (nil accepts all). A file left out counts as not checked, so the
// pairing is only judged between files that were both inspected.
func (s *ConfigService) validateHTTPSFilesWhere(https *model.HttpsConfig, include func(model.NodeRedEnvironment, string) bool) error {
	if https == nil || (https.Key == "" && https.Cert == "" && https.CA == "") {
		return nil
	}
	env := s.nodeRedEnvironment()
	read := func(field, nodeRedPath string) ([]byte, bool, error) {
		if include != nil && !include(env, nodeRedPath) {
			return nil, false, nil
		}
		return readTLSFile(env, field, nodeRedPath)
	}

	keyData, keyChecked, err := read("httpsKey", https.Key)
	if err != nil {
		return err
	}
	certData, certChecked, err := read("httpsCert", https.Cert)
	if err != nil {
		return err
	}
	caData, caChecked, err := read("httpsCA", https.CA)
	if err != nil {
		return err
	}

	var keyPEM []byte
	if keyChecked {
		if keyPEM, err = plainPrivateKeyPEM(keyData, https.Key, https.Passphrase); err != nil {
			return err
		}
	}
	if certChecked {
		if err := requireCertificates("httpsCert", https.Cert, certData); err != nil {
			return err
		}
	}
	if caChecked {
		if err := requireCertificates("httpsCA", https.CA, caData); err != nil {
			return err
		}
	}
	// keyPEM is nil when the passphrase scheme cannot be verified here; the
	// pair is then left to Node-RED instead of being rejected.
	if keyPEM != nil && certChecked {
		if _, err := tls.X509KeyPair(certData, keyPEM); err != nil {
			if strings.Contains(err.Error(), "does not match") {
				return fmt.Errorf("httpsKey: the private key does not match the certificate in httpsCert")
			}
			return fmt.Errorf("httpsKey: %s is not a usable private key: %w", https.Key, err)
		}
	}
	return nil
}

// hostPathFor maps a path as Node-RED sees it to a file NRCC can open.
func hostPathFor(env model.NodeRedEnvironment, nodeRedPath string) (string, bool) {
	if env.Mode != model.InstallationModeDocker {
		// A relative path resolves against Node-RED's working directory, which
		// NRCC does not know.
		return nodeRedPath, filepath.IsAbs(nodeRedPath)
	}
	rel, ok := strings.CutPrefix(path.Clean(nodeRedPath), dockerDataMount+"/")
	if !ok || env.UserDir == "" || !path.IsAbs(nodeRedPath) {
		return "", false
	}
	return filepath.Join(env.UserDir, filepath.FromSlash(rel)), true
}

// readTLSFile reads one configured file. checked is false when nothing was
// configured or the path cannot be mapped to a host file.
func readTLSFile(env model.NodeRedEnvironment, field, nodeRedPath string) (data []byte, checked bool, err error) {
	if nodeRedPath == "" {
		return nil, false, nil
	}
	hostPath, ok := hostPathFor(env, nodeRedPath)
	if !ok {
		return nil, false, nil
	}
	// #nosec G304 -- the path is the operator-configured TLS file; reading it is the check.
	file, err := os.Open(hostPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, false, fmt.Errorf("%s: file not found: %s", field, nodeRedPath)
	case err != nil:
		return nil, false, fmt.Errorf("%s: file is not readable: %s (%v)", field, nodeRedPath, errors.Unwrap(err))
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, false, fmt.Errorf("%s: file is not readable: %s", field, nodeRedPath)
	}
	if info.IsDir() {
		return nil, false, fmt.Errorf("%s: %s is a directory, not a file", field, nodeRedPath)
	}
	data, err = io.ReadAll(io.LimitReader(file, maxTLSFileReadBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("%s: file is not readable: %s", field, nodeRedPath)
	}
	if len(data) > maxTLSFileReadBytes {
		return nil, false, fmt.Errorf("%s: %s is too large to be a PEM file", field, nodeRedPath)
	}
	return data, true, nil
}

// requireCertificates demands at least one CERTIFICATE block and that every
// one parses.
func requireCertificates(field, filePath string, data []byte) error {
	found := false
	for _, block := range pemBlocks(data) {
		if block.Type != "CERTIFICATE" {
			continue
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return fmt.Errorf("%s: %s holds a certificate that does not parse", field, filePath)
		}
		found = true
	}
	if !found {
		return fmt.Errorf("%s: no PEM certificate found in %s", field, filePath)
	}
	return nil
}

// errTLSPassphraseUnverifiable marks an encrypted key whose scheme this check
// does not implement; the caller skips the pairing instead of rejecting.
var errTLSPassphraseUnverifiable = errors.New("passphrase cannot be verified")

// plainPrivateKeyPEM returns the key as an unencrypted PEM block, decrypting
// it with the passphrase when needed. It returns nil (and no error) when the
// key is encrypted with a scheme that cannot be verified here.
func plainPrivateKeyPEM(data []byte, filePath, passphrase string) ([]byte, error) {
	var block *pem.Block
	for _, candidate := range pemBlocks(data) {
		if isPrivateKeyBlock(candidate) {
			block = candidate
			break
		}
	}
	if block == nil {
		return nil, fmt.Errorf("httpsKey: no PEM private key found in %s", filePath)
	}

	plain := block
	switch {
	case block.Type == "ENCRYPTED PRIVATE KEY":
		if passphrase == "" {
			return nil, errors.New("httpsPassphrase: the private key is encrypted and needs a passphrase")
		}
		der, err := decryptPKCS8(block.Bytes, passphrase)
		if errors.Is(err, errTLSPassphraseUnverifiable) {
			return nil, nil
		}
		if err != nil {
			return nil, errors.New("httpsPassphrase: cannot decrypt the private key with this passphrase")
		}
		plain = &pem.Block{Type: "PRIVATE KEY", Bytes: der}
	case isLegacyEncrypted(block):
		if passphrase == "" {
			return nil, errors.New("httpsPassphrase: the private key is encrypted and needs a passphrase")
		}
		der, err := decryptLegacyPEM(block, passphrase)
		if err != nil {
			return nil, errors.New("httpsPassphrase: cannot decrypt the private key with this passphrase")
		}
		plain = &pem.Block{Type: block.Type, Bytes: der}
	}
	if !parsesAsPrivateKey(plain.Bytes) {
		if plain != block {
			return nil, errors.New("httpsPassphrase: cannot decrypt the private key with this passphrase")
		}
		return nil, fmt.Errorf("httpsKey: %s does not hold a usable private key", filePath)
	}
	return pem.EncodeToMemory(plain), nil
}

func parsesAsPrivateKey(der []byte) bool {
	if _, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		return true
	}
	if _, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return true
	}
	_, err := x509.ParseECPrivateKey(der)
	return err == nil
}

func isLegacyEncrypted(block *pem.Block) bool {
	return block.Headers["Proc-Type"] == "4,ENCRYPTED"
}

func decryptLegacyPEM(block *pem.Block, passphrase string) ([]byte, error) {
	//nolint:staticcheck // SA1019 old OpenSSL "Proc-Type: 4,ENCRYPTED" keys are still in the wild and are only read here.
	return x509.DecryptPEMBlock(block, []byte(passphrase))
}

var (
	oidPBES2      = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	oidPBKDF2     = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}
	oidHMACSHA1   = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 7}
	oidHMACSHA224 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 8}
	oidHMACSHA256 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 9}
	oidHMACSHA384 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 10}
	oidHMACSHA512 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 11}
	oidAES128CBC  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 2}
	oidAES192CBC  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 22}
	oidAES256CBC  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 42}
)

// maxPBKDF2Iterations keeps a hostile file from pinning a CPU.
const maxPBKDF2Iterations = 10_000_000

// decryptPKCS8 decrypts an EncryptedPrivateKeyInfo (RFC 5958) protected by
// PBES2 with PBKDF2 and AES-CBC, what `openssl pkcs8 -topk8` and
// `openssl genpkey -aes256` write. Other schemes return
// errTLSPassphraseUnverifiable; a wrong passphrase returns another error.
func decryptPKCS8(der []byte, passphrase string) ([]byte, error) {
	var info struct {
		Algo pkix.AlgorithmIdentifier
		Data []byte
	}
	if rest, err := asn1.Unmarshal(der, &info); err != nil || len(rest) != 0 {
		return nil, errors.New("malformed encrypted private key")
	}
	if !info.Algo.Algorithm.Equal(oidPBES2) {
		return nil, errTLSPassphraseUnverifiable
	}
	var params struct{ KDF, Scheme pkix.AlgorithmIdentifier }
	if _, err := asn1.Unmarshal(info.Algo.Parameters.FullBytes, &params); err != nil {
		return nil, errTLSPassphraseUnverifiable
	}
	if !params.KDF.Algorithm.Equal(oidPBKDF2) {
		return nil, errTLSPassphraseUnverifiable
	}
	var kdf struct {
		Salt       []byte
		Iterations int
		KeyLen     int                      `asn1:"optional"`
		PRF        pkix.AlgorithmIdentifier `asn1:"optional"`
	}
	if _, err := asn1.Unmarshal(params.KDF.Parameters.FullBytes, &kdf); err != nil {
		return nil, errTLSPassphraseUnverifiable
	}
	newHash, ok := pbkdf2Hash(kdf.PRF.Algorithm)
	if !ok || kdf.Iterations < 1 || kdf.Iterations > maxPBKDF2Iterations {
		return nil, errTLSPassphraseUnverifiable
	}
	keyLen, ok := map[string]int{
		oidAES128CBC.String(): 16, oidAES192CBC.String(): 24, oidAES256CBC.String(): 32,
	}[params.Scheme.Algorithm.String()]
	if !ok || (kdf.KeyLen != 0 && kdf.KeyLen != keyLen) {
		return nil, errTLSPassphraseUnverifiable
	}
	var iv []byte
	if _, err := asn1.Unmarshal(params.Scheme.Parameters.FullBytes, &iv); err != nil || len(iv) != aes.BlockSize {
		return nil, errTLSPassphraseUnverifiable
	}

	derived, err := pbkdf2.Key(newHash, passphrase, kdf.Salt, kdf.Iterations, keyLen)
	if err != nil {
		return nil, errTLSPassphraseUnverifiable
	}
	block, err := aes.NewCipher(derived)
	if err != nil || len(info.Data) == 0 || len(info.Data)%aes.BlockSize != 0 {
		return nil, errors.New("malformed encrypted private key")
	}
	plain := make([]byte, len(info.Data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, info.Data)
	pad := int(plain[len(plain)-1])
	if pad < 1 || pad > aes.BlockSize || !bytes.Equal(plain[len(plain)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, errors.New("wrong passphrase")
	}
	return plain[:len(plain)-pad], nil
}

// pbkdf2Hash maps the PBKDF2 PRF to its hash; an absent PRF is HMAC-SHA1.
func pbkdf2Hash(oid asn1.ObjectIdentifier) (func() hash.Hash, bool) {
	switch {
	case len(oid) == 0, oid.Equal(oidHMACSHA1):
		return sha1.New, true
	case oid.Equal(oidHMACSHA224):
		return sha256.New224, true
	case oid.Equal(oidHMACSHA256):
		return sha256.New, true
	case oid.Equal(oidHMACSHA384):
		return sha512.New384, true
	case oid.Equal(oidHMACSHA512):
		return sha512.New, true
	}
	return nil, false
}
