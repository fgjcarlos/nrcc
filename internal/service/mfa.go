package service

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/secretenv"
	"github.com/fgjcarlos/nrcc/internal/store"
	"github.com/google/uuid"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
)

const (
	// MfaIssuer is the issuer label baked into otpauth:// URLs and
	// shown in the user's authenticator app.
	MfaIssuer = "NRCC"

	// MfaAccountPrefix is prepended to the username when building
	// the otpauth account-name. The full account name is e.g.
	// "user:admin".
	MfaAccountPrefix = "user:"

	// MfaRecoveryCodeCount is the number of recovery codes generated
	// on a successful enrollment.
	MfaRecoveryCodeCount = 10

	// MfaRecoveryCodeLength is the number of hex characters per
	// group in a recovery code. Three groups of 4 hex chars = 12 hex
	// chars = 48 bits of entropy per code.
	MfaRecoveryCodeLength = 4

	// MfaTokenTTL is how long a mfaToken issued by the login flow
	// remains valid.
	MfaTokenTTL = 5 * time.Minute

	// MfaOtpDigits is the standard 6-digit code length.
	MfaOtpDigits = 6

	// MfaOtpPeriod is the standard 30-second TOTP step.
	MfaOtpPeriod = 30
)

// recoveryCodePattern matches a recovery code in xxxx-xxxx-xxxx shape.
// Used to disambiguate recovery codes from 6-digit TOTP codes on the
// verify path before reaching for bcrypt.
var recoveryCodePattern = regexp.MustCompile(`^[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}$`)

// Sentinel errors returned by MfaService. Handlers translate these
// to HTTP status codes; callers should test via errors.Is.
var (
	ErrMfaAlreadyEnrolled   = errors.New("mfa: user already enrolled")
	ErrMfaNotEnrolled       = errors.New("mfa: user not enrolled")
	ErrMfaInvalidCode       = errors.New("mfa: invalid code")
	ErrMfaTokenInvalid      = errors.New("mfa: token invalid")
	ErrMfaTokenExpired      = errors.New("mfa: token expired")
	ErrMfaTokenUsed         = errors.New("mfa: token already used")
	ErrMfaUserNotFound      = errors.New("mfa: user not found")
	ErrMfaInvalidPassword   = errors.New("mfa: invalid password")
	ErrMfaPendingMissing    = errors.New("mfa: no enrollment in progress")
	ErrMfaRecoveryExhausted = errors.New("mfa: no unused recovery codes")
	ErrMfaRecoveryCodeUsed  = errors.New("mfa: recovery code already used")
	errMfaRecoveryNotFound  = errors.New("mfa: recovery code not found")

	// ErrMfaEncryptionKeyRequired is returned when a TOTP seed must be
	// encrypted or decrypted but NRCC_ENCRYPTION_KEY is not configured.
	ErrMfaEncryptionKeyRequired = errors.New("NRCC_ENCRYPTION_KEY is not configured; cannot store or read an MFA seed")
)

// MfaService owns the on-disk MFA state plus the in-memory mfaToken
// ledger. It is the single integration point for TOTP enrollment,
// verification, recovery codes, and the MfaEnforcer seam.
type MfaService struct {
	authSvc *AuthService
	store   *store.JSONStore[model.MfaStore]
	// encryptionKey seals TOTP seeds at rest. Empty means unset.
	encryptionKey string

	mu            sync.Mutex
	pendingTokens map[string]pendingMfa
}

// pendingMfa tracks a single mfaToken between login and verify.
type pendingMfa struct {
	userID    string
	username  string
	version   string
	expiresAt time.Time
	used      bool
}

// MfaServiceOption customizes NewMfaService.
type MfaServiceOption func(*MfaService)

// WithMfaEncryptionKey overrides the NRCC_ENCRYPTION_KEY default.
func WithMfaEncryptionKey(key string) MfaServiceOption {
	return func(s *MfaService) { s.encryptionKey = key }
}

// NewMfaService wires the JSON store at dataDir/mfa.json. TOTP seeds are
// encrypted with NRCC_ENCRYPTION_KEY unless WithMfaEncryptionKey overrides it.
func NewMfaService(dataDir string, authSvc *AuthService, opts ...MfaServiceOption) *MfaService {
	path := dataDir + string('/') + "mfa.json"
	mfaStore := store.NewJSONStore[model.MfaStore](path)
	authSvc.mfaStore = mfaStore
	svc := &MfaService{
		authSvc:       authSvc,
		store:         mfaStore,
		encryptionKey: secretenv.Getenv("NRCC_ENCRYPTION_KEY"),
		pendingTokens: make(map[string]pendingMfa),
	}
	for _, opt := range opts {
		opt(svc)
	}
	return svc
}

// openSecret returns the plaintext seed of row. Legacy plaintext seeds
// (written before seed encryption) are returned as is; encrypted ones need the key.
func (s *MfaService) openSecret(row *model.MfaEnrollment) (string, error) {
	if !IsEncrypted(row.Secret) {
		return row.Secret, nil
	}
	if s.encryptionKey == "" {
		return "", ErrMfaEncryptionKeyRequired
	}
	secret, err := Decrypt(row.Secret, s.encryptionKey)
	if err != nil {
		return "", fmt.Errorf("decrypt MFA seed (wrong NRCC_ENCRYPTION_KEY?): %w", err)
	}
	return secret, nil
}

// sealSecret encrypts a legacy plaintext seed in place. It is called from
// every enrollment write so old records migrate lazily; without a key the
// record stays as it is (still readable) rather than failing.
func (s *MfaService) sealSecret(row *model.MfaEnrollment) error {
	if row.Secret == "" || IsEncrypted(row.Secret) || s.encryptionKey == "" {
		return nil
	}
	sealed, err := Encrypt(row.Secret, s.encryptionKey)
	if err != nil {
		return fmt.Errorf("encrypt MFA seed: %w", err)
	}
	row.Secret = sealed
	return nil
}

// BeginEnrollment generates a candidate TOTP secret for the user and
// stores it in a pending (uncommitted) enrollment row. The secret is
// returned along with the otpauth:// URL the user can paste into any
// RFC 6238 authenticator.
//
// Starting again replaces any unconfirmed candidate.
// If the user already has an active enrollment this returns
// ErrMfaAlreadyEnrolled. To re-enroll, disable the existing one first.
func (s *MfaService) BeginEnrollment(userID string) (secret, otpauthURL string, err error) {
	user := s.authSvc.GetUserByID(userID)
	if user == nil {
		return "", "", ErrMfaUserNotFound
	}
	if s.encryptionKey == "" {
		return "", "", ErrMfaEncryptionKeyRequired
	}

	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      MfaIssuer,
		AccountName: MfaAccountPrefix + user.Username,
		Period:      MfaOtpPeriod,
		Digits:      otp.DigitsSix,
		Algorithm:   otp.AlgorithmSHA1,
	})
	if err != nil {
		return "", "", fmt.Errorf("generate totp key: %w", err)
	}

	sealed, err := Encrypt(key.Secret(), s.encryptionKey)
	if err != nil {
		return "", "", fmt.Errorf("encrypt MFA seed: %w", err)
	}
	candidate := model.MfaEnrollment{
		UserID:    userID,
		Secret:    sealed,
		Pending:   true,
		UpdatedAt: model.NowISO8601(),
	}
	err = s.store.Update(func(data *model.MfaStore) error {
		if hasActiveEnrollment(*data, userID) {
			return ErrMfaAlreadyEnrolled
		}

		for i := range data.Enrollments {
			if data.Enrollments[i].UserID == userID {
				data.Enrollments[i] = candidate
				return nil
			}
		}
		data.Enrollments = append(data.Enrollments, candidate)
		return nil
	})
	if errors.Is(err, ErrMfaAlreadyEnrolled) {
		return "", "", ErrMfaAlreadyEnrolled
	}
	if err != nil {
		return "", "", fmt.Errorf("persist pending enrollment: %w", err)
	}

	return key.Secret(), key.URL(), nil
}

// ConfirmEnrollment verifies a 6-digit code against the candidate
// secret and, on success, commits the enrollment, generates recovery
// codes, and returns them (single display).
func (s *MfaService) ConfirmEnrollment(userID, code string) ([]string, error) {
	if !validCodeFormat(code) {
		return nil, ErrMfaInvalidCode
	}

	codes, hashes, err := generateRecoveryCodes()
	if err != nil {
		return nil, fmt.Errorf("generate recovery codes: %w", err)
	}

	now := model.NowISO8601()
	err = s.store.Update(func(data *model.MfaStore) error {
		row := findEnrollment(*data, userID)
		if row == nil || row.Secret == "" {
			return ErrMfaPendingMissing
		}
		if !row.Pending {
			return ErrMfaAlreadyEnrolled
		}
		seed, err := s.openSecret(row)
		if err != nil {
			return err
		}
		step, ok := matchTotpStep(code, seed, time.Now(), row.LastUsedStep)
		if !ok {
			return ErrMfaInvalidCode
		}
		if err := s.sealSecret(row); err != nil {
			return err
		}

		row.LastUsedStep = step // the confirmation code cannot be replayed for login
		row.Pending = false
		row.EnrolledAt = now
		row.UpdatedAt = now
		row.RecoveryCodes = hashes
		return nil
	})
	if errors.Is(err, ErrMfaPendingMissing) || errors.Is(err, ErrMfaAlreadyEnrolled) || errors.Is(err, ErrMfaInvalidCode) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("commit enrollment: %w", err)
	}

	return codes, nil
}

// Disable removes the enrollment for targetUserID. An admin can
// disable any user; a non-admin can only disable themselves.
//
// Password is the calling user's current password. This re-uses the
// bcrypt hash on the caller (NOT the target) so an admin cannot
// silently nuke another admin's MFA without re-authenticating.
func (s *MfaService) Disable(actingID, targetUserID, password string, actingIsAdmin bool) error {
	_, err := s.disable(actingID, targetUserID, password, actingIsAdmin, false)
	return err
}

func (s *MfaService) DisableWithSession(actingID, targetUserID, password string, actingIsAdmin bool) (CredentialChangeSession, error) {
	return s.disable(actingID, targetUserID, password, actingIsAdmin, actingID == targetUserID)
}

func (s *MfaService) disable(actingID, targetUserID, password string, actingIsAdmin, self bool) (CredentialChangeSession, error) {
	actor := s.authSvc.GetUserByID(actingID)
	if actor == nil {
		return CredentialChangeSession{}, ErrMfaUserNotFound
	}
	if !s.authSvc.VerifyPassword(actor.PasswordHash, password) {
		return CredentialChangeSession{}, ErrMfaInvalidPassword
	}
	if actingID != targetUserID && !actingIsAdmin {
		return CredentialChangeSession{}, fmt.Errorf("forbidden: only admin can disable another user's MFA")
	}
	s.authSvc.credentialMu.Lock()
	defer s.authSvc.credentialMu.Unlock()
	current := s.authSvc.GetUserByID(actingID)
	if current == nil {
		return CredentialChangeSession{}, ErrMfaUserNotFound
	}
	if current.PasswordVersion != actor.PasswordVersion {
		return CredentialChangeSession{}, ErrMfaInvalidPassword
	}
	target := actor
	if actingID != targetUserID {
		target = s.authSvc.GetUserByID(targetUserID)
	}
	if target == nil {
		return CredentialChangeSession{}, ErrMfaUserNotFound
	}
	state, err := s.store.Read()
	if errors.Is(err, fs.ErrNotExist) || (err == nil && findEnrollment(state, targetUserID) == nil) {
		return CredentialChangeSession{}, ErrMfaNotEnrolled
	}
	if err != nil {
		return CredentialChangeSession{}, err
	}
	target.MfaVersion = uuid.NewString()
	replacement, err := s.authSvc.stageCredentialSession(target, self)
	if err != nil {
		return CredentialChangeSession{}, err
	}
	err = s.store.Update(func(data *model.MfaStore) error {
		for i := range data.Enrollments {
			if data.Enrollments[i].UserID != targetUserID {
				continue
			}
			data.Enrollments = append(data.Enrollments[:i], data.Enrollments[i+1:]...)
			if data.CredentialVersions == nil {
				data.CredentialVersions = make(map[string]string)
			}
			data.CredentialVersions[targetUserID] = target.MfaVersion
			return nil
		}
		return ErrMfaNotEnrolled
	})
	return replacement, err
}

// Status reports enrollment state for a user. enabled is true only
// for committed (non-pending) enrollments. recoveryCodesRemaining
// counts only unused recovery codes.
func (s *MfaService) Status(userID string) (model.MfaStatusResponse, error) {
	data, err := s.store.Read()
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return model.MfaStatusResponse{}, nil // no file → not enrolled
		}
		return model.MfaStatusResponse{}, fmt.Errorf("read MFA store: %w", err)
	}
	row := findEnrollment(data, userID)
	if row == nil || row.Pending {
		return model.MfaStatusResponse{Enabled: false, RecoveryCodesRemaining: 0}, nil
	}
	remaining := 0
	for _, c := range row.RecoveryCodes {
		if c.UsedAt == "" {
			remaining++
		}
	}
	return model.MfaStatusResponse{Enabled: true, RecoveryCodesRemaining: remaining}, nil
}

// IsEnrolled reports whether the user has a committed TOTP enrollment.
// Cheap to call on the login hot path.
func (s *MfaService) IsEnrolled(userID string) bool {
	data, err := s.store.Read()
	if err != nil {
		return false
	}
	row := findEnrollment(data, userID)
	return row != nil && !row.Pending
}

// IssueMfaToken creates a single-use, 5-minute token that the client
// must present to /api/auth/mfa/verify with a TOTP code.
func (s *MfaService) IssueMfaToken(userID string) (string, error) {
	user := s.authSvc.GetUserByID(userID)
	if user == nil {
		return "", ErrMfaUserNotFound
	}

	return s.IssueMfaTokenForUser(user)
}

// IssueMfaTokenForUser binds the challenge to the password-verified snapshot.
func (s *MfaService) IssueMfaTokenForUser(user *model.CCUser) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate mfa token: %w", err)
	}
	token := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingTokens[token] = pendingMfa{
		userID:    user.ID,
		username:  user.Username,
		version:   credentialVersion(user),
		expiresAt: time.Now().Add(MfaTokenTTL),
	}
	return token, nil
}

// VerifyAndIssueSession consumes an mfaToken, verifies the supplied
// code (TOTP or recovery), and on success returns the resolved user
// and the method used ("totp" or "recovery"). The caller is
// responsible for issuing the access token and refresh cookie.
//
// The token is single-use: regardless of success or failure, it is
// removed from the pending map after this call so a leaked code from
// the user cannot be retried.
func (s *MfaService) VerifyAndIssueSession(token, code string) (*model.CCUser, string, error) {
	code = strings.TrimSpace(code)

	s.mu.Lock()
	p, ok := s.pendingTokens[token]
	if !ok {
		s.mu.Unlock()
		return nil, "", ErrMfaTokenInvalid
	}
	if p.used {
		s.mu.Unlock()
		return nil, "", ErrMfaTokenUsed
	}
	if time.Now().After(p.expiresAt) {
		delete(s.pendingTokens, token)
		s.mu.Unlock()
		return nil, "", ErrMfaTokenExpired
	}
	// Mark used up-front so a slow / replayed request cannot
	// race a second request through.
	delete(s.pendingTokens, token)
	s.mu.Unlock()

	user := s.authSvc.GetUserByID(p.userID)
	if user == nil {
		return nil, "", ErrMfaUserNotFound
	}

	if credentialVersion(user) != p.version {
		return nil, "", ErrMfaTokenInvalid
	}
	method, err := s.verifyCodeForUser(p.userID, code)
	if err != nil {
		return nil, "", err
	}
	return user, method, nil
}

// verifyCodeForUser accepts a 6-digit TOTP code OR a recovery code
// formatted xxxx-xxxx-xxxx (case-insensitive). Returns the method
// that succeeded.
func (s *MfaService) verifyCodeForUser(userID, code string) (string, error) {
	if recoveryCodePattern.MatchString(code) {
		ok, err := s.ConsumeRecoveryCode(userID, code)
		if errors.Is(err, ErrMfaRecoveryCodeUsed) {
			return "", ErrMfaInvalidCode
		}
		if err != nil {
			return "", err
		}
		if !ok {
			return "", ErrMfaInvalidCode
		}
		return "recovery", nil
	}

	if !validCodeFormat(code) {
		return "", ErrMfaInvalidCode
	}
	if !s.VerifyTotp(userID, code) {
		return "", ErrMfaInvalidCode
	}
	return "totp", nil
}

// VerifyTotp returns true if the 6-digit code is valid for the user's
// enrolled TOTP secret and its time step is newer than the last accepted
// one. Uses the standard 30s step with ±1 step window for clock drift
// tolerance. A successful call consumes the code: the step check and its
// persistence run in one store.Update, so concurrent submissions of the
// same code cannot both succeed.
func (s *MfaService) VerifyTotp(userID, code string) bool {
	err := s.store.Update(func(data *model.MfaStore) error {
		row := findEnrollment(*data, userID)
		if row == nil || row.Pending {
			return ErrMfaInvalidCode
		}
		seed, err := s.openSecret(row)
		if err != nil {
			return err
		}
		step, ok := matchTotpStep(code, seed, time.Now(), row.LastUsedStep)
		if !ok {
			return ErrMfaInvalidCode
		}
		if err := s.sealSecret(row); err != nil {
			return err
		}
		row.LastUsedStep = step
		return nil
	})
	if err != nil && !errors.Is(err, ErrMfaInvalidCode) {
		// Fail closed without touching the store: the enrollment is kept so
		// restoring the right key makes it work again.
		log.Printf("WARN: MFA verification failed for user %s: %v", userID, err)
	}
	return err == nil
}

// matchTotpStep returns the time step in the ±1 skew window around now
// whose code equals the submitted one, ignoring steps at or below
// lastUsed. Codes come from the totp library so the algorithm stays its.
func matchTotpStep(code, secret string, now time.Time, lastUsed uint64) (uint64, bool) {
	current := now.Unix() / MfaOtpPeriod
	for step := current - 1; step <= current+1; step++ {
		if step < 0 || uint64(step) <= lastUsed { //nolint:gosec // G115: step is non-negative here (guarded by step < 0)
			continue
		}
		want, err := totp.GenerateCodeCustom(secret, time.Unix(step*MfaOtpPeriod, 0), totp.ValidateOpts{
			Period:    MfaOtpPeriod,
			Digits:    otp.DigitsSix,
			Algorithm: otp.AlgorithmSHA1,
		})
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return uint64(step), true //nolint:gosec // G115: step >= 0 per the guard above
		}
	}
	return 0, false
}

// ConsumeRecoveryCode marks a recovery code as used. Returns true if
// a previously-unused matching code was found and consumed.
func (s *MfaService) ConsumeRecoveryCode(userID, code string) (bool, error) {
	normalized := normalizeRecoveryCode(code)
	now := model.NowISO8601()
	consumed := false
	err := s.store.Update(func(data *model.MfaStore) error {
		row := findEnrollment(*data, userID)
		if row == nil {
			return ErrMfaNotEnrolled
		}

		for i := range row.RecoveryCodes {
			recoveryCode := &row.RecoveryCodes[i]
			if bcrypt.CompareHashAndPassword([]byte(recoveryCode.Hash), []byte(normalized)) != nil {
				continue
			}
			if recoveryCode.UsedAt != "" {
				return ErrMfaRecoveryCodeUsed
			}

			recoveryCode.UsedAt = now
			consumed = true
			return s.sealSecret(row)
		}
		return errMfaRecoveryNotFound
	})
	if errors.Is(err, errMfaRecoveryNotFound) {
		return false, nil
	}
	if errors.Is(err, ErrMfaNotEnrolled) || errors.Is(err, ErrMfaRecoveryCodeUsed) {
		return false, err
	}
	if err != nil {
		return false, fmt.Errorf("persist recovery code use: %w", err)
	}
	return consumed, nil
}

// LookupUsernameByMfaToken returns the username associated with a
// pending mfaToken, or "" if the token is unknown / expired / used.
// Used by the verify handler to enrich audit events and rate-limit
// per-user without leaking the user-id through error responses.
func (s *MfaService) LookupUsernameByMfaToken(token string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pendingTokens[token]
	if !ok {
		return ""
	}
	if p.used || time.Now().After(p.expiresAt) {
		return ""
	}
	return p.username
}

// AuthService exposes the underlying auth service for tests that
// need to seed extra users (e.g. a viewer to test admin-only
// branches). Production code does not use this.
func (s *MfaService) AuthService() *AuthService { return s.authSvc }

// ─── helpers ───────────────────────────────────────────────────────

func hasActiveEnrollment(data model.MfaStore, userID string) bool {
	row := findEnrollment(data, userID)
	return row != nil && !row.Pending
}

func findEnrollment(data model.MfaStore, userID string) *model.MfaEnrollment {
	for i := range data.Enrollments {
		if data.Enrollments[i].UserID == userID {
			return &data.Enrollments[i]
		}
	}
	return nil
}

func validCodeFormat(code string) bool {
	if len(code) != MfaOtpDigits {
		return false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// generateRecoveryCodes returns (display, hashes) — display is what
// the user sees; hashes is what we persist.
func generateRecoveryCodes() (display []string, hashes []model.RecoveryCode, err error) {
	display = make([]string, 0, MfaRecoveryCodeCount)
	hashes = make([]model.RecoveryCode, 0, MfaRecoveryCodeCount)
	seen := make(map[string]struct{}, MfaRecoveryCodeCount)
	for len(display) < MfaRecoveryCodeCount {
		buf := make([]byte, MfaRecoveryCodeLength*3/2+1) // enough for 3 groups of 4 hex
		if _, err := rand.Read(buf); err != nil {
			return nil, nil, fmt.Errorf("rand: %w", err)
		}
		hexStr := hex.EncodeToString(buf)
		// Three groups of MfaRecoveryCodeLength hex chars.
		code := strings.ToLower(
			hexStr[0:MfaRecoveryCodeLength] + "-" +
				hexStr[MfaRecoveryCodeLength:MfaRecoveryCodeLength*2] + "-" +
				hexStr[MfaRecoveryCodeLength*2:MfaRecoveryCodeLength*3],
		)
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}

		hash, err := bcrypt.GenerateFromPassword([]byte(code), BcryptCost)
		if err != nil {
			return nil, nil, fmt.Errorf("bcrypt: %w", err)
		}
		display = append(display, code)
		hashes = append(hashes, model.RecoveryCode{Hash: string(hash)})
	}
	return display, hashes, nil
}

// normalizeRecoveryCode lower-cases and strips surrounding whitespace
// for a fair comparison. Dashes are kept because the format is part
// of the contract.
func normalizeRecoveryCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}
