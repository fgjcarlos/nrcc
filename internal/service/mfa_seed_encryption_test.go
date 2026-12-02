package service

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// mfaSealTestKey is a throwaway encryption key for tests.
const (
	mfaSealTestKey  = "mfa-seed-test-key-one"
	mfaSealOtherKey = "mfa-seed-test-key-two"
)

func readMfaFile(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "mfa.json")) //nolint:gosec // G304: path is under a t.TempDir() created by the test.
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// writeLegacyMfa writes mfa.json as v1.0.0-rc.1 did: a plaintext seed.
func writeLegacyMfa(t *testing.T, svc *MfaService, uid, seed string, codes []model.RecoveryCode) {
	t.Helper()
	legacy := model.MfaStore{Enrollments: []model.MfaEnrollment{{
		UserID: uid, Secret: seed, EnrolledAt: "2026-01-01T00:00:00Z",
		UpdatedAt: "2026-01-01T00:00:00Z", RecoveryCodes: codes,
	}}}
	if err := svc.store.Write(legacy); err != nil {
		t.Fatal(err)
	}
}

func TestMfaSeed_EnrollmentStoresNoPlaintextAndSurvivesRestart(t *testing.T) {
	svc, authSvc, dir := newMfaTestSetupDir(t)
	uid, seed, _ := enrollAt(t, svc, 0)

	raw := readMfaFile(t, dir)
	if bytes.Contains(raw, []byte(seed)) {
		t.Fatalf("mfa.json contains the plaintext seed: %s", raw)
	}
	if !bytes.Contains(raw, []byte(`"secret": "enc:`)) && !bytes.Contains(raw, []byte(`"secret":"enc:`)) {
		t.Fatalf("seed is not stored as enc: ciphertext: %s", raw)
	}

	restarted := NewMfaService(dir, authSvc, WithMfaEncryptionKey(mfaSealTestKey))
	if !restarted.VerifyTotp(uid, codeAtStep(t, seed, 1)) {
		t.Fatal("valid code rejected by a new service instance")
	}
}

func TestMfaSeed_BeginEnrollmentWithoutKeyRefusedAndStoresNothing(t *testing.T) {
	_, authSvc, dir := newMfaTestSetupDir(t)
	svc := NewMfaService(dir, authSvc, WithMfaEncryptionKey(""))
	uid := authSvc.GetUserByUsername("admin").ID

	_, _, err := svc.BeginEnrollment(uid)
	if !errors.Is(err, ErrMfaEncryptionKeyRequired) {
		t.Fatalf("want ErrMfaEncryptionKeyRequired, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "mfa.json")); !os.IsNotExist(statErr) {
		t.Fatalf("mfa.json must not be created, stat err = %v", statErr)
	}
}

func TestMfaSeed_LegacyPlaintextVerifiesAndIsEncryptedOnNextWrite(t *testing.T) {
	svc, _, dir := newMfaTestSetupDir(t)
	uid := svc.authSvc.GetUserByUsername("admin").ID
	seed := rfc6238Seed(t)
	writeLegacyMfa(t, svc, uid, seed, nil)

	if !svc.VerifyTotp(uid, codeAtStep(t, seed, 0)) {
		t.Fatal("legacy plaintext enrollment rejected a valid code")
	}
	raw := readMfaFile(t, dir)
	if bytes.Contains(raw, []byte(seed)) || !bytes.Contains(raw, []byte("enc:")) {
		t.Fatalf("seed not migrated to ciphertext on write: %s", raw)
	}
	if !svc.VerifyTotp(uid, codeAtStep(t, seed, 1)) {
		t.Fatal("migrated enrollment rejected a valid code")
	}
}

func TestMfaSeed_LegacyPlaintextEncryptedByRecoveryCodeWrite(t *testing.T) {
	svc, _, dir := newMfaTestSetupDir(t)
	uid := svc.authSvc.GetUserByUsername("admin").ID
	seed := rfc6238Seed(t)
	display, hashes, err := generateRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	writeLegacyMfa(t, svc, uid, seed, hashes)

	if ok, err := svc.ConsumeRecoveryCode(uid, display[0]); err != nil || !ok {
		t.Fatalf("recovery code: ok=%v err=%v", ok, err)
	}
	if bytes.Contains(readMfaFile(t, dir), []byte(seed)) {
		t.Fatal("seed still plaintext after a recovery-code write")
	}
}

func TestMfaSeed_LegacyPlaintextWithoutKeyStillVerifiesAndStaysReadable(t *testing.T) {
	_, authSvc, dir := newMfaTestSetupDir(t)
	svc := NewMfaService(dir, authSvc, WithMfaEncryptionKey(""))
	uid := authSvc.GetUserByUsername("admin").ID
	seed := rfc6238Seed(t)
	writeLegacyMfa(t, svc, uid, seed, nil)

	if !svc.VerifyTotp(uid, codeAtStep(t, seed, 0)) {
		t.Fatal("legacy plaintext enrollment must keep working without a key")
	}
	if !strings.Contains(string(readMfaFile(t, dir)), seed) {
		t.Fatal("without a key the seed must be left as it was")
	}
}

func TestMfaSeed_WrongOrMissingKeyFailsClosedAndKeepsEnrollment(t *testing.T) {
	svc, authSvc, dir := newMfaTestSetupDir(t)
	uid, seed, _ := enrollAt(t, svc, 0)
	before := readMfaFile(t, dir)

	for name, key := range map[string]string{"wrong": mfaSealOtherKey, "missing": ""} {
		bad := NewMfaService(dir, authSvc, WithMfaEncryptionKey(key))
		if bad.VerifyTotp(uid, codeAtStep(t, seed, 1)) {
			t.Fatalf("%s key: code accepted", name)
		}
		if !bytes.Equal(before, readMfaFile(t, dir)) {
			t.Fatalf("%s key: mfa.json was modified", name)
		}
		if !bad.IsEnrolled(uid) {
			t.Fatalf("%s key: enrollment lost", name)
		}
	}

	good := NewMfaService(dir, authSvc, WithMfaEncryptionKey(mfaSealTestKey))
	if !good.VerifyTotp(uid, codeAtStep(t, seed, 1)) {
		t.Fatal("enrollment unusable after restoring the right key")
	}
}
