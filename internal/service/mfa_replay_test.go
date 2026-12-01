package service

import (
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

// codeAtStep returns the TOTP code for the step offset steps away from now.
func codeAtStep(t *testing.T, secret string, offset int) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, time.Now().Add(time.Duration(offset*MfaOtpPeriod)*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// enrollAt confirms enrollment with the code from the given step offset and
// returns that confirmation code (callers must not regenerate it: a step
// boundary may pass during ConfirmEnrollment).
func enrollAt(t *testing.T, svc *MfaService, offset int) (uid, secret, confirmed string) {
	t.Helper()
	uid = svc.authSvc.GetUserByUsername("admin").ID
	secret, _, err := svc.BeginEnrollment(uid)
	if err != nil {
		t.Fatal(err)
	}
	confirmed = codeAtStep(t, secret, offset)
	if _, err := svc.ConfirmEnrollment(uid, confirmed); err != nil {
		t.Fatal(err)
	}
	return uid, secret, confirmed
}

func TestMfaReplay_SameCodeTwiceThroughVerifyCodeForUser(t *testing.T) {
	svc, _ := newMfaTestSetup(t)
	uid, secret, _ := enrollAt(t, svc, 0)
	code := codeAtStep(t, secret, 1)

	if method, err := svc.verifyCodeForUser(uid, code); err != nil || method != "totp" {
		t.Fatalf("first use: method=%q err=%v", method, err)
	}
	if _, err := svc.verifyCodeForUser(uid, code); !errors.Is(err, ErrMfaInvalidCode) {
		t.Fatalf("replay: want ErrMfaInvalidCode, got %v", err)
	}
}

func TestMfaReplay_SameCodeTwiceThroughLoginFlow(t *testing.T) {
	svc, _ := newMfaTestSetup(t)
	uid, secret, _ := enrollAt(t, svc, 0)
	code := codeAtStep(t, secret, 1)

	tok, _ := svc.IssueMfaToken(uid)
	if _, _, err := svc.VerifyAndIssueSession(tok, code); err != nil {
		t.Fatalf("first login: %v", err)
	}
	tok, _ = svc.IssueMfaToken(uid)
	if _, _, err := svc.VerifyAndIssueSession(tok, code); !errors.Is(err, ErrMfaInvalidCode) {
		t.Fatalf("replayed login: want ErrMfaInvalidCode, got %v", err)
	}
}

func TestMfaReplay_NextStepAcceptedAndEarlierStepRejected(t *testing.T) {
	svc, _ := newMfaTestSetup(t)
	uid, secret, confirmed := enrollAt(t, svc, 0)
	next := codeAtStep(t, secret, 1)

	if !svc.VerifyTotp(uid, next) {
		t.Fatal("next-step code rejected after enrollment")
	}
	if svc.VerifyTotp(uid, confirmed) {
		t.Fatal("code from an earlier step accepted after a newer step was used")
	}
}

func TestMfaReplay_EnrollmentConfirmationCodeCannotLogIn(t *testing.T) {
	svc, _ := newMfaTestSetup(t)
	uid, secret, confirmed := enrollAt(t, svc, 0)

	if svc.VerifyTotp(uid, confirmed) {
		t.Fatal("confirmation code accepted for first login")
	}
	if !svc.VerifyTotp(uid, codeAtStep(t, secret, 1)) {
		t.Fatal("next-step code rejected after enrollment")
	}
}

func TestMfaReplay_ConcurrentSameCodeExactlyOneSucceeds(t *testing.T) {
	svc, _ := newMfaTestSetup(t)
	uid, secret, _ := enrollAt(t, svc, 0)
	code := codeAtStep(t, secret, 1)

	var wins atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if svc.VerifyTotp(uid, code) {
				wins.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if got := wins.Load(); got != 1 {
		t.Fatalf("want exactly 1 success, got %d", got)
	}
}

func TestMfaReplay_WrongCodeDoesNotAdvanceStep(t *testing.T) {
	svc, _ := newMfaTestSetup(t)
	uid, secret, _ := enrollAt(t, svc, 0)

	// Pick a well-formed code that matches no step near now.
	valid := map[string]bool{}
	for off := -2; off <= 3; off++ {
		valid[codeAtStep(t, secret, off)] = true
	}
	wrong := ""
	for _, c := range []string{"000000", "111111", "222222"} {
		if !valid[c] {
			wrong = c
			break
		}
	}
	if wrong == "" {
		t.Skip("every candidate wrong code is currently valid")
	}
	if svc.VerifyTotp(uid, wrong) {
		t.Fatal("wrong code accepted")
	}
	if !svc.VerifyTotp(uid, codeAtStep(t, secret, 1)) {
		t.Fatal("valid code rejected after a failed attempt")
	}
}

func TestMfaReplay_LegacyStoreWithoutStepField(t *testing.T) {
	base, authSvc := newMfaTestSetup(t)
	uid := base.authSvc.GetUserByUsername("admin").ID
	secret := rfc6238Seed(t)

	// mfa.json as an older release wrote it: no last-used-step field.
	dir := t.TempDir()
	legacy := `{"enrollments":[{"userId":"` + uid + `","secret":"` + secret +
		`","enrolledAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z","recoveryCodes":[]}]}`
	if err := os.WriteFile(dir+"/mfa.json", []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := NewMfaService(dir, authSvc, WithMfaEncryptionKey(mfaSealTestKey))

	code := codeAtStep(t, secret, 0)
	if !svc.VerifyTotp(uid, code) {
		t.Fatal("legacy enrollment without a stored step rejected a valid code")
	}
	if svc.VerifyTotp(uid, code) {
		t.Fatal("replay accepted after legacy upgrade")
	}
}
