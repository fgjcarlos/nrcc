package model

// MfaEnrollment is the per-user TOTP enrollment record.
//
// Secret is the base32 TOTP seed (no padding, otpauth:// compatible),
// stored as an enc: ciphertext under NRCC_ENCRYPTION_KEY. Records written
// before seed encryption hold the plain base32 seed and are encrypted on their next
// write. Recovery codes are bcrypt
// hashes — a leak of the JSON store does not let the attacker use
// recovery codes. UsedAt is non-nil once a recovery code is consumed;
// consumed codes are pruned at disable time but kept until then for
// audit traceability.
type MfaEnrollment struct {
	UserID        string         `json:"userId"`
	Secret        string         `json:"secret"`
	EnrolledAt    string         `json:"enrolledAt"`
	UpdatedAt     string         `json:"updatedAt"`
	Pending       bool           `json:"pending,omitempty"` // true between Begin and Confirm
	RecoveryCodes []RecoveryCode `json:"recoveryCodes"`
	// LastUsedStep is the TOTP time step of the last accepted code. Codes
	// for a step at or below it are rejected (RFC 6238 §5.2). Zero means
	// no code was used yet, so records written before this field existed
	// keep working.
	LastUsedStep uint64 `json:"lastUsedStep,omitempty"`
}

// RecoveryCode is a single-use recovery code hash + consumption marker.
type RecoveryCode struct {
	Hash   string `json:"hash"`
	UsedAt string `json:"usedAt,omitempty"`
}

// MfaStore is the on-disk JSON root for the MFA store.
type MfaStore struct {
	Enrollments        []MfaEnrollment   `json:"enrollments"`
	CredentialVersions map[string]string `json:"credentialVersions,omitempty"`
}

// MfaStatusResponse is the public MFA status payload returned to
// the user (and embedded in /api/auth/me).
type MfaStatusResponse struct {
	Enabled                bool `json:"enabled"`
	RecoveryCodesRemaining int  `json:"recoveryCodesRemaining"`
}

// MfaLoginResponse is the body returned by /api/auth/login when the
// user is enrolled. mfaToken is short-lived (5 min), single use.
type MfaLoginResponse struct {
	MfaRequired bool   `json:"mfaRequired"`
	MfaToken    string `json:"mfaToken"`
}

// MfaEnrollBeginResponse is the body returned by /api/auth/mfa/enroll.
type MfaEnrollBeginResponse struct {
	Secret     string `json:"secret"`
	OtpauthURL string `json:"otpauthUrl"`
}

// MfaEnrollConfirmResponse is the body returned by
// /api/auth/mfa/enroll/confirm on success — recovery codes are
// shown to the user exactly once.
type MfaEnrollConfirmResponse struct {
	RecoveryCodes          []string `json:"recoveryCodes"`
	RecoveryCodesRemaining int      `json:"recoveryCodesRemaining"`
}

// MfaVerifyRequest is the body of /api/auth/mfa/verify.
type MfaVerifyRequest struct {
	MfaToken string `json:"mfaToken"`
	Code     string `json:"code"`
}

// MfaDisableRequest is the body of /api/auth/mfa/disable.
type MfaDisableRequest struct {
	UserID   string `json:"userId,omitempty"` // optional; defaults to caller
	Password string `json:"password"`
}
