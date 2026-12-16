package service

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// The passphrase below only protects keys generated inside these tests.
const tlsTestPassphrase = "test-passphrase" //nolint:gosec // G101 test fixture, not a credential.

// encryptPKCS8 wraps an unencrypted PKCS#8 key as an "ENCRYPTED PRIVATE KEY"
// (PBES2: PBKDF2-HMAC-SHA256 + AES-256-CBC), the format `openssl pkcs8 -topk8`
// writes by default.
func encryptPKCS8(t *testing.T, keyDER []byte, passphrase string) []byte {
	t.Helper()
	salt := make([]byte, 16)
	iv := make([]byte, aes.BlockSize)
	for _, b := range [][]byte{salt, iv} {
		if _, err := rand.Read(b); err != nil {
			t.Fatal(err)
		}
	}
	const iterations = 2048
	derived, err := pbkdf2.Key(sha256.New, passphrase, salt, iterations, 32)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(derived)
	if err != nil {
		t.Fatal(err)
	}
	padLen := aes.BlockSize - len(keyDER)%aes.BlockSize
	padded := append(append([]byte{}, keyDER...), make([]byte, padLen)...)
	for i := len(keyDER); i < len(padded); i++ {
		padded[i] = byte(padLen)
	}
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(padded, padded) //nolint:gosec // G407 false positive: iv is filled by rand.Read above.

	mustMarshal := func(v any) asn1.RawValue {
		der, err := asn1.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return asn1.RawValue{FullBytes: der}
	}
	kdf := pkix.AlgorithmIdentifier{
		Algorithm: oidPBKDF2,
		Parameters: mustMarshal(struct {
			Salt       []byte
			Iterations int
			PRF        pkix.AlgorithmIdentifier
		}{salt, iterations, pkix.AlgorithmIdentifier{Algorithm: oidHMACSHA256, Parameters: asn1.NullRawValue}}),
	}
	scheme := pkix.AlgorithmIdentifier{Algorithm: oidAES256CBC, Parameters: mustMarshal(iv)}
	params := mustMarshal(struct{ KDF, Scheme pkix.AlgorithmIdentifier }{kdf, scheme})
	der, err := asn1.Marshal(struct {
		Algo pkix.AlgorithmIdentifier
		Data []byte
	}{pkix.AlgorithmIdentifier{Algorithm: oidPBES2, Parameters: params}, padded})
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: der})
}

// legacyEncryptedKey writes the traditional OpenSSL "Proc-Type: 4,ENCRYPTED" form.
func legacyEncryptedKey(t *testing.T, keyDER []byte, passphrase string) []byte {
	t.Helper()
	parsed, err := x509.ParsePKCS8PrivateKey(keyDER)
	if err != nil {
		t.Fatal(err)
	}
	sec1, err := x509.MarshalECPrivateKey(parsed.(*ecdsa.PrivateKey))
	if err != nil {
		t.Fatal(err)
	}
	//nolint:staticcheck // SA1019 the legacy format is exactly what is under test.
	block, err := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", sec1, []byte(passphrase), x509.PEMCipherAES256)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(block)
}

func writeTLSFixture(t *testing.T, dir, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustFailNaming(t *testing.T, err error, field string, fragments ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error naming %s, got nil", field)
	}
	if !strings.HasPrefix(err.Error(), field+":") {
		t.Errorf("error %q must start by naming the field %q", err.Error(), field)
	}
	for _, fragment := range fragments {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("error %q should mention %q", err.Error(), fragment)
		}
	}
}

func TestValidateHTTPSFiles_AcceptsAMatchingPair(t *testing.T) {
	dir := t.TempDir()
	pair := newTLSTestPair(t)
	https := &model.HttpsConfig{
		Key:  writeTLSFixture(t, dir, "key.pem", pair.keyPEM),
		Cert: writeTLSFixture(t, dir, "cert.pem", pair.certPEM),
		CA:   writeTLSFixture(t, dir, "ca.pem", pair.certPEM),
	}
	if err := NewIsolatedConfigService(dir).validateHTTPSFiles(https); err != nil {
		t.Fatalf("a valid pair must pass: %v", err)
	}
}

func TestValidateHTTPSFiles_NothingConfiguredIsNotChecked(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	for name, https := range map[string]*model.HttpsConfig{
		"nil block":       nil,
		"empty block":     {},
		"passphrase only": {Passphrase: tlsTestPassphrase},
	} {
		if err := svc.validateHTTPSFiles(https); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateHTTPSFiles_RejectsBrokenFilesNamingTheField(t *testing.T) {
	dir := t.TempDir()
	pair, other := newTLSTestPair(t), newTLSTestPair(t)
	svc := NewIsolatedConfigService(dir)
	good := writeTLSFixture(t, dir, "good-cert.pem", pair.certPEM)
	goodKey := writeTLSFixture(t, dir, "good-key.pem", pair.keyPEM)
	text := writeTLSFixture(t, dir, "text.pem", []byte("not pem"))
	otherKey := writeTLSFixture(t, dir, "other-key.pem", other.keyPEM)
	missing := filepath.Join(dir, "missing.pem")

	cases := []struct {
		name      string
		https     model.HttpsConfig
		field     string
		fragments []string
	}{
		{"missing key", model.HttpsConfig{Key: missing, Cert: good}, "httpsKey", []string{"not found", missing}},
		{"missing cert", model.HttpsConfig{Key: goodKey, Cert: missing}, "httpsCert", []string{"not found"}},
		{"missing ca", model.HttpsConfig{Key: goodKey, Cert: good, CA: missing}, "httpsCA", []string{"not found"}},
		{"key is not pem", model.HttpsConfig{Key: text, Cert: good}, "httpsKey", []string{"private key"}},
		{"cert is not pem", model.HttpsConfig{Key: goodKey, Cert: text}, "httpsCert", []string{"certificate"}},
		{"ca is not pem", model.HttpsConfig{CA: text}, "httpsCA", []string{"certificate"}},
		{"key file holds a certificate", model.HttpsConfig{Key: good, Cert: good}, "httpsKey", []string{"private key"}},
		{"key does not match cert", model.HttpsConfig{Key: otherKey, Cert: good}, "httpsKey", []string{"does not match", "httpsCert"}},
		{"path is a directory", model.HttpsConfig{Key: dir, Cert: good}, "httpsKey", []string{"directory"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mustFailNaming(t, svc.validateHTTPSFiles(&tc.https), tc.field, tc.fragments...)
		})
	}
}

func TestValidateHTTPSFiles_UnreadableFileIsRejected(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	pair := newTLSTestPair(t)
	cert := writeTLSFixture(t, dir, "cert.pem", pair.certPEM)
	key := writeTLSFixture(t, dir, "key.pem", pair.keyPEM)
	if err := os.Chmod(key, 0); err != nil {
		t.Fatal(err)
	}
	err := NewIsolatedConfigService(dir).validateHTTPSFiles(&model.HttpsConfig{Key: key, Cert: cert})
	mustFailNaming(t, err, "httpsKey", "not readable")
}

func TestValidateHTTPSFiles_EncryptedKeyNeedsTheRightPassphrase(t *testing.T) {
	dir := t.TempDir()
	pair := newTLSTestPair(t)
	svc := NewIsolatedConfigService(dir)
	cert := writeTLSFixture(t, dir, "cert.pem", pair.certPEM)
	formats := map[string][]byte{
		"pkcs8 (PBES2)": encryptPKCS8(t, pair.keyDER, tlsTestPassphrase),
		"legacy PEM":    legacyEncryptedKey(t, pair.keyDER, tlsTestPassphrase),
	}
	for name, encrypted := range formats {
		t.Run(name, func(t *testing.T) {
			key := writeTLSFixture(t, dir, "enc.pem", encrypted)
			ok := &model.HttpsConfig{Key: key, Cert: cert, Passphrase: tlsTestPassphrase}
			if err := svc.validateHTTPSFiles(ok); err != nil {
				t.Fatalf("the right passphrase must pass: %v", err)
			}
			wrong := &model.HttpsConfig{Key: key, Cert: cert, Passphrase: "not-the-passphrase"}
			mustFailNaming(t, svc.validateHTTPSFiles(wrong), "httpsPassphrase", "decrypt")
			none := &model.HttpsConfig{Key: key, Cert: cert}
			mustFailNaming(t, svc.validateHTTPSFiles(none), "httpsPassphrase", "passphrase")
		})
	}
}

func TestValidateHTTPSFiles_EncryptedKeyOfAnotherCertIsAMismatch(t *testing.T) {
	dir := t.TempDir()
	pair, other := newTLSTestPair(t), newTLSTestPair(t)
	key := writeTLSFixture(t, dir, "enc.pem", encryptPKCS8(t, other.keyDER, tlsTestPassphrase))
	cert := writeTLSFixture(t, dir, "cert.pem", pair.certPEM)
	err := NewIsolatedConfigService(dir).validateHTTPSFiles(&model.HttpsConfig{Key: key, Cert: cert, Passphrase: tlsTestPassphrase})
	mustFailNaming(t, err, "httpsKey", "does not match")
}

func TestValidateHTTPSFiles_DockerChecksTheFileThroughTheMount(t *testing.T) {
	dir := t.TempDir()
	pair := newTLSTestPair(t)
	svc := NewIsolatedConfigService(dir)
	svc.detectNodeRed = func() model.NodeRedEnvironment {
		return model.NodeRedEnvironment{Detected: true, Mode: model.InstallationModeDocker, UserDir: dir}
	}
	tlsDir := filepath.Join(dir, "tls")
	if err := os.MkdirAll(tlsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTLSFixture(t, tlsDir, "key.pem", pair.keyPEM)
	writeTLSFixture(t, tlsDir, "cert.pem", pair.certPEM)

	if err := svc.validateHTTPSFiles(&model.HttpsConfig{Key: "/data/tls/key.pem", Cert: "/data/tls/cert.pem"}); err != nil {
		t.Fatalf("container paths must resolve through the mount: %v", err)
	}
	err := svc.validateHTTPSFiles(&model.HttpsConfig{Key: "/data/tls/gone.pem", Cert: "/data/tls/cert.pem"})
	mustFailNaming(t, err, "httpsKey", "not found", "/data/tls/gone.pem")
}

func TestValidateHTTPSFiles_SkipsWhatItCannotMapWithoutRejecting(t *testing.T) {
	dir := t.TempDir()
	dockerWithMount := func() model.NodeRedEnvironment {
		return model.NodeRedEnvironment{Detected: true, Mode: model.InstallationModeDocker, UserDir: dir}
	}
	dockerNamedVolume := func() model.NodeRedEnvironment {
		return model.NodeRedEnvironment{Detected: true, Mode: model.InstallationModeDocker}
	}
	cases := map[string]struct {
		detect func() model.NodeRedEnvironment
		https  model.HttpsConfig
	}{
		"docker path outside /data":          {dockerWithMount, model.HttpsConfig{Key: "/etc/ssl/private/key.pem", Cert: "/etc/ssl/cert.pem"}},
		"docker named volume":                {dockerNamedVolume, model.HttpsConfig{Key: "/data/tls/key.pem", Cert: "/data/tls/cert.pem"}},
		"native relative path (unknown cwd)": {nil, model.HttpsConfig{Key: "tls/key.pem", Cert: "./tls/cert.pem", CA: "~/ca.pem"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc := NewIsolatedConfigService(dir)
			svc.detectNodeRed = tc.detect
			if err := svc.validateHTTPSFiles(&tc.https); err != nil {
				t.Fatalf("unmappable paths must be skipped, not rejected: %v", err)
			}
		})
	}
}

// The unchanged-block rule keeps an unrelated save from being rejected
// because of a TLS file NRCC cannot judge (for example one owned by another
// user); only a changed https block is checked.
func TestSave_ChecksTheHTTPSFilesOnlyWhenTheBlockChanges(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	pair := newTLSTestPair(t)
	missing := filepath.Join(dir, "missing.pem")

	cfg := model.DefaultNodeRedConfig()
	cfg.Https = &model.HttpsConfig{Key: missing, Cert: missing}
	err := svc.Save(cfg)
	mustFailNaming(t, err, "httpsKey", "not found")
	if got, _ := svc.Get(); got.Https != nil {
		t.Fatalf("a rejected save must not persist the https block: %+v", got.Https)
	}

	cfg.Https = &model.HttpsConfig{
		Key:  writeTLSFixture(t, dir, "key.pem", pair.keyPEM),
		Cert: writeTLSFixture(t, dir, "cert.pem", pair.certPEM),
	}
	if err := svc.Save(cfg); err != nil {
		t.Fatalf("a valid pair must save: %v", err)
	}

	if err := os.Remove(cfg.Https.Key); err != nil {
		t.Fatal(err)
	}
	cfg.UIPort = 1881
	cfg.Port = 1881
	if err := svc.Save(cfg); err != nil {
		t.Fatalf("an unrelated save must not re-check an unchanged https block: %v", err)
	}
}

func TestCommitStructured_RejectsAnInvalidHTTPSPairNamingTheField(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	if err := os.WriteFile(filepath.Join(dir, "settings.js"), []byte("module.exports = {\n  uiPort: 1880,\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pair, other := newTLSTestPair(t), newTLSTestPair(t)
	cfg := model.DefaultNodeRedConfig()
	cfg.Https = &model.HttpsConfig{
		Key:  writeTLSFixture(t, dir, "other.pem", other.keyPEM),
		Cert: writeTLSFixture(t, dir, "cert.pem", pair.certPEM),
	}
	_, err := svc.CommitStructured(cfg)
	mustFailNaming(t, err, "httpsKey", "does not match")
}
