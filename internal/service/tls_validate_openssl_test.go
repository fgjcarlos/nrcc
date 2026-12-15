package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// TestValidateHTTPSFiles_ReadsWhatOpenSSLWrites checks the encrypted-key
// support against real OpenSSL output, not only against this package's own
// encoder. It is skipped where openssl is not installed.
func TestValidateHTTPSFiles_ReadsWhatOpenSSLWrites(t *testing.T) {
	openssl, err := exec.LookPath("openssl")
	if err != nil {
		t.Skip("openssl is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		// #nosec G204 -- the binary is the looked-up openssl and every argument is a fixed test literal or a t.TempDir path.
		if out, err := exec.Command(openssl, args...).CombinedOutput(); err != nil {
			t.Fatalf("openssl %v: %v\n%s", args, err, out)
		}
	}
	pass := "pass:" + tlsTestPassphrase
	svc := NewIsolatedConfigService(dir)

	// `genpkey -aes-256-cbc` writes an ENCRYPTED PRIVATE KEY (PBES2).
	pkcs8 := filepath.Join(dir, "enc-pkcs8.pem")
	run("genpkey", "-algorithm", "EC", "-pkeyopt", "ec_paramgen_curve:P-256", "-aes-256-cbc", "-pass", pass, "-out", pkcs8)
	cert := filepath.Join(dir, "cert.pem")
	run("req", "-x509", "-new", "-key", pkcs8, "-passin", pass, "-subj", "/CN=nrcc-test", "-days", "2", "-out", cert)
	// `ec` re-encodes the same key as Proc-Type: 4,ENCRYPTED.
	legacy := filepath.Join(dir, "enc-legacy.pem")
	run("ec", "-in", pkcs8, "-passin", pass, "-aes256", "-passout", pass, "-out", legacy)

	for name, key := range map[string]string{"pkcs8": pkcs8, "legacy": legacy} {
		t.Run(name, func(t *testing.T) {
			if _, err := os.Stat(key); err != nil {
				t.Fatal(err)
			}
			if err := svc.validateHTTPSFiles(&model.HttpsConfig{Key: key, Cert: cert, Passphrase: tlsTestPassphrase}); err != nil {
				t.Fatalf("OpenSSL's own encryption must validate: %v", err)
			}
			wrong := &model.HttpsConfig{Key: key, Cert: cert, Passphrase: "not-the-passphrase"}
			mustFailNaming(t, svc.validateHTTPSFiles(wrong), "httpsPassphrase", "decrypt")
		})
	}
}
