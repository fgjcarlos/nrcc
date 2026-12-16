package service

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

// tlsTestPair is a throwaway self-signed certificate and its private key, PEM
// encoded. Nothing here is a credential: every value is generated per test.
type tlsTestPair struct {
	certPEM []byte
	keyPEM  []byte // unencrypted PKCS#8
	keyDER  []byte
}

func newTLSTestPair(t *testing.T) tlsTestPair {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "nrcc-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	return tlsTestPair{
		certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}),
		keyPEM:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
		keyDER:  keyDER,
	}
}

// writeTLSPair stores a fresh matching key and certificate under dir and
// returns their paths.
func writeTLSPair(t *testing.T, dir string) (keyPath, certPath string) {
	t.Helper()
	pair := newTLSTestPair(t)
	return writeTLSFixture(t, dir, "key.pem", pair.keyPEM), writeTLSFixture(t, dir, "cert.pem", pair.certPEM)
}
