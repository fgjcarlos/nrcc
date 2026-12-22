package handler

import (
	"crypto/subtle"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fgjcarlos/nrcc/internal/audit"
	mw "github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	setupstate "github.com/fgjcarlos/nrcc/internal/setup"
	"github.com/google/uuid"
)

const (
	refreshCookieName  = "nrcc_refresh"
	refreshLockStripes = 64
)

// A non-credential bcrypt hash at ProductionBcryptCost for unknown-account logins.
const loginDummyHash = "$2a$12$G3YktUC1tJ9kQ9HWsjuwCOEHSot19I.AguhwEUYbmVzrtbaPBQYpu"

var warnInsecureSetupCookie = func() {
	log.Print("refresh cookie emitted without TLS for setup; verify NRCC_TLS or reverse proxy")
}

// loginMetricsRecorder is the narrow interface for recording login metrics.
// Using an interface instead of *metrics.MetricsCollector keeps AuthHandler
// testable with simple stubs and avoids a direct dependency on the metrics package.
type loginMetricsRecorder interface {
	RecordLoginAttempt(success bool)
}

// AuthHandler handles authentication endpoints
type AuthHandler struct {
	authSvc              *service.AuthService
	mfaSvc               *service.MfaService
	audit                *audit.Service
	limiter              *mw.RateLimiter
	loginMetrics         loginMetricsRecorder
	verifyLoginPassword  func(string, string) bool
	createRefreshSession func(string) (string, error)
	rotateRefreshSession func(string) (*model.CCUser, string, error)
	consumeSetupToken    func(string) error
	refreshLocks         [refreshLockStripes]sync.Mutex
	setupMu              sync.Mutex
	setupTokenPath       string
	setupWindowEnd       time.Time
}

// NewAuthHandler creates a new auth handler
func NewAuthHandler(authSvc *service.AuthService) *AuthHandler {
	return &AuthHandler{
		authSvc:              authSvc,
		verifyLoginPassword:  authSvc.VerifyPassword,
		createRefreshSession: authSvc.CreateRefreshSession,
		rotateRefreshSession: authSvc.RotateRefreshSession,
		consumeSetupToken:    setupstate.ConsumeTokenFile,
	}
}

// SetMfaService injects the MFA service so the login handler can
// branch on TOTP enrollment. nil is a valid value (MFA disabled).
func (h *AuthHandler) SetMfaService(m *service.MfaService) { h.mfaSvc = m }

// SetAuditService injects the audit logger.
func (h *AuthHandler) SetAuditService(a *audit.Service) { h.audit = a }

// SetRateLimiter injects the rate limiter.
func (h *AuthHandler) SetRateLimiter(rl *mw.RateLimiter) { h.limiter = rl }

// SetLoginMetrics injects the metrics recorder for login attempts.
func (h *AuthHandler) SetLoginMetrics(m loginMetricsRecorder) { h.loginMetrics = m }

// SetSetupTokenPath configures the one-time token used for authorized recovery.
func (h *AuthHandler) SetSetupTokenPath(path string) { h.setupTokenPath = path }

// SetSetupWindow opens the first-run setup window until end: while it
// is open and no user exists, the first administrator needs no setup token.
// The zero time keeps the window closed.
func (h *AuthHandler) SetSetupWindow(end time.Time) { h.setupWindowEnd = end }

func (h *AuthHandler) setupWindowOpen() bool {
	return !h.setupWindowEnd.IsZero() && time.Now().Before(h.setupWindowEnd)
}

// SetupRequest represents the setup endpoint request
type SetupRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoginRequest represents the login endpoint request
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// AuthResponse represents the auth response with token and user
type AuthResponse struct {
	Token string             `json:"token"`
	User  model.CCUserPublic `json:"user"`
}

// StatusResponse represents the status endpoint response
type StatusResponse struct {
	Initialized bool `json:"initialized"`
	// SetupWindowOpen is true while the first admin can be created without the setup token.
	SetupWindowOpen bool `json:"setupWindowOpen"`
}

// UserListResponse represents the users list response
type UserListResponse struct {
	Users []model.CCUserPublic `json:"users"`
}

// CreateUserRequest represents create user request
type CreateUserRequest struct {
	Username string         `json:"username"`
	Password string         `json:"password"`
	Role     model.UserRole `json:"role"`
}

// PasswordChangeRequest represents password change request
type PasswordChangeRequest struct {
	Password string `json:"password"`
	// CurrentPassword is required when users change their own password.
	CurrentPassword string `json:"currentPassword,omitempty"`
}

// UpdateUserRequest represents update user request (role only)
type UpdateUserRequest struct {
	Role *model.UserRole `json:"role,omitempty"` // pointer: nil means "not provided"
}

// Setup handles POST /api/auth/setup - initial admin user creation
// Only works when no users exist
func (h *AuthHandler) Setup(w http.ResponseWriter, r *http.Request) {
	if h.limiter != nil {
		ip := mw.ExtractIP(r)
		if blocked, retry := h.limiter.Check("setup-ip:" + ip); blocked {
			mw.RespondTooManyRequests(w, retry)
			return
		}
	}

	var req SetupRequest
	if !DecodeJSON(w, r, &req) {
		return
	}
	req.Username = strings.ToLower(strings.TrimSpace(req.Username))

	// Validate input
	if req.Username == "" || req.Password == "" {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Username and password are required")
		return
	}
	if h.limiter != nil {
		if blocked, retry := h.limiter.Check(mw.SetupUserKey(req.Username)); blocked {
			mw.RespondTooManyRequests(w, retry)
			return
		}
	}
	if err := service.ValidatePassword(req.Password); err != nil {
		model.RespondError(w, http.StatusBadRequest, "WEAK_PASSWORD", err.Error())
		return
	}

	h.setupMu.Lock()
	defer h.setupMu.Unlock()

	users, err := h.authSvc.GetAllUsers()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		model.RespondError(w, http.StatusInternalServerError, "CREATE_ERROR", "Failed to inspect user configuration")
		return
	}
	configured := len(users) > 0
	// The window only ever authorizes the first admin; recovery keeps needing the token.
	viaWindow := !configured && h.setupWindowOpen()
	if !viaWindow {
		if h.setupTokenPath == "" {
			if configured {
				h.respondAlreadyConfigured(w, r, req.Username)
			} else {
				model.RespondError(w, http.StatusUnauthorized, "SETUP_TOKEN_REQUIRED", "Valid setup token required")
			}
			return
		}
		setupToken, tokenErr := setupstate.ReadTokenFile(h.setupTokenPath)
		validToken := tokenErr == nil && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Setup-Reset-Token")), []byte(setupToken.Raw)) == 1
		if !validToken {
			if configured {
				h.respondAlreadyConfigured(w, r, req.Username)
			} else {
				model.RespondError(w, http.StatusUnauthorized, "SETUP_TOKEN_REQUIRED", "Valid setup token required")
			}
			return
		}
	}

	// Create the requested administrator.
	hash, err := h.authSvc.HashPassword(req.Password)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "HASH_ERROR", "Failed to hash password")
		return
	}

	now := model.NowISO8601()
	user := &model.CCUser{
		ID:           uuid.New().String(),
		Username:     req.Username,
		PasswordHash: hash,
		Role:         model.RoleAdmin,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	// Consume before mutating user state so a successful bootstrap or recovery
	// can never leave its authorization token reusable.
	// A window setup may run without a token file; there is nothing to consume then.
	if h.setupTokenPath != "" {
		if err := h.consumeSetupToken(h.setupTokenPath); err != nil {
			model.RespondError(w, http.StatusInternalServerError, "SETUP_TOKEN_ERROR", "Failed to consume setup token")
			return
		}
	}

	createUser := h.authSvc.BootstrapFirstAdmin
	if configured {
		createUser = h.authSvc.CreateUser
	}
	if err := createUser(user); err != nil {
		if errors.Is(err, service.ErrAlreadyConfigured) {
			h.respondAlreadyConfigured(w, r, req.Username)
			return
		}
		model.RespondError(w, http.StatusInternalServerError, "CREATE_ERROR", "Failed to create user")
		return
	}
	// Generate access token
	token, err := h.authSvc.GenerateToken(user)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "TOKEN_ERROR", "Failed to generate token")
		return
	}

	// Issue refresh cookie
	if err := h.setSetupRefreshCookie(w, r, user.ID); err != nil {
		model.RespondError(w, http.StatusInternalServerError, "REFRESH_SESSION_ERROR", "Failed to create refresh session")
		return
	}

	if h.limiter != nil {
		h.limiter.Reset("setup-ip:" + mw.ExtractIP(r))
		h.limiter.Reset(mw.SetupUserKey(req.Username))
	}

	resp := AuthResponse{
		Token: token,
		User: model.CCUserPublic{
			ID:        user.ID,
			Username:  user.Username,
			Role:      user.Role,
			CreatedAt: user.CreatedAt,
			UpdatedAt: user.UpdatedAt,
		},
	}

	method := "token"
	if viaWindow {
		method = "window"
	}
	h.audit.Log(r, req.Username, "SYSTEM_SETUP", "", "ok", map[string]string{"method": method})
	model.RespondJSON(w, http.StatusCreated, resp)
}

func (h *AuthHandler) respondAlreadyConfigured(w http.ResponseWriter, r *http.Request, username string) {
	if h.limiter != nil {
		h.limiter.Record("setup-ip:" + mw.ExtractIP(r))
		h.limiter.Record(mw.SetupUserKey(username))
	}
	model.RespondError(w, http.StatusConflict, "ALREADY_CONFIGURED", "System already configured with users")
}

// Login handles POST /api/auth/login
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	ip := mw.ExtractIP(r)

	if h.limiter != nil {
		if blocked, retry := h.limiter.Check(mw.AuthIPKey(ip)); blocked {
			mw.RespondTooManyRequests(w, retry)
			return
		}
	}

	var req LoginRequest
	if !DecodeJSON(w, r, &req) {
		return
	}

	// Validate input
	if req.Username == "" || req.Password == "" {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Username and password are required")
		return
	}

	if h.limiter != nil {
		if blocked, retry := h.limiter.CheckAuthUser(req.Username, ip); blocked {
			mw.RespondTooManyRequests(w, retry)
			return
		}
	}

	// Find user
	user := h.authSvc.GetUserByUsername(req.Username)
	if user == nil {
		_ = h.verifyLoginPassword(loginDummyHash, req.Password)
		if h.limiter != nil {
			h.limiter.Record(mw.AuthIPKey(ip))
			h.limiter.RecordAuthUser(req.Username, ip)
		}
		if h.loginMetrics != nil {
			h.loginMetrics.RecordLoginAttempt(false)
		}
		h.audit.Log(r, req.Username, "LOGIN", "", "fail", map[string]string{"reason": "unknown_user"})
		model.RespondError(w, http.StatusUnauthorized, "AUTH_FAILED", "Invalid username or password")
		return
	}

	// Verify password
	if !h.verifyLoginPassword(user.PasswordHash, req.Password) {
		if h.limiter != nil {
			h.limiter.Record(mw.AuthIPKey(ip))
			h.limiter.RecordAuthUser(req.Username, ip)
		}
		if h.loginMetrics != nil {
			h.loginMetrics.RecordLoginAttempt(false)
		}
		h.audit.Log(r, req.Username, "LOGIN", "", "fail", map[string]string{"reason": "bad_password"})
		model.RespondError(w, http.StatusUnauthorized, "AUTH_FAILED", "Invalid username or password")
		return
	}

	// Rehash if stored with lower bcrypt cost
	if service.NeedsRehash(user.PasswordHash) {
		if newHash, err := h.authSvc.HashPassword(req.Password); err == nil {
			now := model.NowISO8601()
			if err := h.authSvc.UpdateUser(user.ID, func(current *model.CCUser) error {
				if current.PasswordHash != user.PasswordHash || current.PasswordVersion != user.PasswordVersion {
					return service.ErrCredentialsChanged
				}
				current.PasswordHash = newHash
				current.UpdatedAt = now
				return nil
			}); err == nil {
				user.PasswordHash = newHash
				user.UpdatedAt = now
			}
		}
	}

	// MFA branch: if the user is enrolled in TOTP, do NOT issue a
	// session yet — return mfaRequired + a short-lived mfaToken
	// and let the client call /api/auth/mfa/verify.
	if h.mfaSvc != nil && h.mfaSvc.IsEnrolled(user.ID) {
		mfaToken, err := h.mfaSvc.IssueMfaTokenForUser(user)
		if err != nil {
			model.RespondError(w, http.StatusInternalServerError, "MFA_TOKEN_ERROR", "Failed to issue MFA challenge")
			return
		}
		if h.loginMetrics != nil {
			h.loginMetrics.RecordLoginAttempt(true)
		}
		h.audit.Log(r, req.Username, "LOGIN", "", "ok", map[string]string{"stage": "password", "mfa": "required"})
		model.RespondJSON(w, http.StatusOK, model.MfaLoginResponse{
			MfaRequired: true,
			MfaToken:    mfaToken,
		})
		return
	}

	// Signed in: reset rate limit counters. With MFA the sign-in is not
	// complete here, so Verify resets them; clearing them after the password
	// alone would erase the failed codes of the previous challenge.
	if h.limiter != nil {
		h.limiter.Reset(mw.AuthIPKey(ip))
		h.limiter.ResetAuthUser(req.Username, ip)
	}

	// Generate access token
	token, err := h.authSvc.GenerateToken(user)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "TOKEN_ERROR", "Failed to generate token")
		return
	}

	// Issue refresh cookie
	refreshToken, err := h.authSvc.CreateRefreshSessionForUser(user)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "REFRESH_SESSION_ERROR", "Failed to create refresh session")
		return
	}

	emitRefreshCookie(w, r, refreshToken)

	resp := AuthResponse{
		Token: token,
		User: model.CCUserPublic{
			ID:        user.ID,
			Username:  user.Username,
			Role:      user.Role,
			CreatedAt: user.CreatedAt,
			UpdatedAt: user.UpdatedAt,
		},
	}

	if h.loginMetrics != nil {
		h.loginMetrics.RecordLoginAttempt(true)
	}
	h.audit.Log(r, req.Username, "LOGIN", "", "ok", nil)
	model.RespondJSON(w, http.StatusOK, resp)
}

// GetStatus handles GET /api/auth/status - public endpoint
func (h *AuthHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	users, err := h.authSvc.GetAllUsers()
	readable := err == nil || errors.Is(err, fs.ErrNotExist)
	resp := StatusResponse{
		Initialized:     len(users) > 0,
		SetupWindowOpen: readable && len(users) == 0 && h.setupWindowOpen(),
	}

	model.RespondJSON(w, http.StatusOK, resp)
}

// GetMe handles GET /api/auth/me - protected endpoint
func (h *AuthHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	claims := mw.ClaimsFromContext(r)
	if claims == nil {
		model.RespondError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not found in context")
		return
	}

	user := h.authSvc.GetUserByID(claims.UserID)
	if user == nil {
		model.RespondError(w, http.StatusNotFound, "NOT_FOUND", "User not found")
		return
	}

	resp := model.CCUserPublic{
		ID:        user.ID,
		Username:  user.Username,
		Role:      user.Role,
		CreatedAt: user.CreatedAt,
		UpdatedAt: user.UpdatedAt,
	}

	// Embed MFA status so the UI does not need a second round-trip
	// on page load. If MFA is disabled (mfaSvc == nil) we report
	// { enabled: false, recoveryCodesRemaining: 0 }.
	mfa := model.MfaStatusResponse{Enabled: false, RecoveryCodesRemaining: 0}
	if h.mfaSvc != nil {
		if s, err := h.mfaSvc.Status(user.ID); err == nil {
			mfa = s
		}
	}
	model.RespondJSON(w, http.StatusOK, struct {
		model.CCUserPublic
		Mfa model.MfaStatusResponse `json:"mfa"`
	}{resp, mfa})
}

// Logout handles POST /api/auth/logout - protected endpoint
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(refreshCookieName); err == nil && cookie.Value != "" {
		if err := h.authSvc.RevokeRefreshSession(cookie.Value); err != nil {
			model.RespondError(w, http.StatusInternalServerError, "LOGOUT_ERROR", "Failed to revoke refresh session")
			return
		}
	}
	clearRefreshCookie(w, r)
	model.RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// GetUsers handles GET /api/auth/users - protected, admin only.
// Authorization (admin role) is enforced by middleware.RequireAdmin on the
// route. This handler does not read claims — it just lists users.
func (h *AuthHandler) GetUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.authSvc.GetAllUsers()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "FETCH_ERROR", "Failed to fetch users")
		return
	}

	// Convert to public representation (without password hashes)
	publicUsers := make([]model.CCUserPublic, len(users))
	for i, u := range users {
		publicUsers[i] = model.CCUserPublic{
			ID:        u.ID,
			Username:  u.Username,
			Role:      u.Role,
			CreatedAt: u.CreatedAt,
			UpdatedAt: u.UpdatedAt,
		}
	}

	resp := UserListResponse{Users: publicUsers}
	model.RespondJSON(w, http.StatusOK, resp)
}

// CreateUser handles POST /api/auth/users - protected, admin only.
// Authorization (admin role) is enforced by middleware.RequireAdmin on the
// route. Claims are read from the context solely for audit logging.
func (h *AuthHandler) CreateUser(w http.ResponseWriter, r *http.Request) {
	claims := mw.ClaimsFromContext(r)

	var req CreateUserRequest
	if !DecodeJSON(w, r, &req) {
		return
	}

	// Validate input
	if req.Username == "" || req.Password == "" {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Username and password are required")
		return
	}

	if req.Role != model.RoleAdmin && req.Role != model.RoleViewer {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Role must be 'admin' or 'viewer'")
		return
	}

	if err := service.ValidatePassword(req.Password); err != nil {
		model.RespondError(w, http.StatusBadRequest, "WEAK_PASSWORD", err.Error())
		return
	}

	// Hash password
	hash, err := h.authSvc.HashPassword(req.Password)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "HASH_ERROR", "Failed to hash password")
		return
	}

	now := model.NowISO8601()
	newUser := &model.CCUser{
		ID:           uuid.New().String(),
		Username:     req.Username,
		PasswordHash: hash,
		Role:         req.Role,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := h.authSvc.CreateUser(newUser); err != nil {
		if errors.Is(err, service.ErrUsernameExists) {
			model.RespondError(w, http.StatusConflict, "USERNAME_EXISTS", "Username already exists")
			return
		}
		model.RespondError(w, http.StatusInternalServerError, "CREATE_ERROR", "Failed to create user")
		return
	}

	resp := model.CCUserPublic{
		ID:        newUser.ID,
		Username:  newUser.Username,
		Role:      newUser.Role,
		CreatedAt: newUser.CreatedAt,
		UpdatedAt: newUser.UpdatedAt,
	}

	h.audit.Log(r, claims.Username, "USER_CREATE", req.Username, "ok", map[string]string{"role": string(req.Role)})
	model.RespondJSON(w, http.StatusCreated, resp)
}

// DeleteUser handles DELETE /api/auth/users/:id - protected, admin only.
// Authorization (admin role) is enforced by middleware.RequireAdmin on the
// route. Claims are read from the context solely for audit logging.
func (h *AuthHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	claims := mw.ClaimsFromContext(r)

	userID := r.PathValue("id")
	if userID == "" {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "User ID is required")
		return
	}

	// Cannot delete self
	if userID == claims.UserID {
		model.RespondError(w, http.StatusBadRequest, "CANNOT_DELETE_SELF", "Cannot delete your own user")
		return
	}

	user, err := h.authSvc.DeleteUserWithPolicy(userID)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			model.RespondError(w, http.StatusNotFound, "NOT_FOUND", "User not found")
		case errors.Is(err, service.ErrCannotDeleteLastAdmin):
			model.RespondError(w, http.StatusForbidden, "CANNOT_DELETE_LAST_ADMIN", "Cannot delete the last admin user")
		default:
			model.RespondError(w, http.StatusInternalServerError, "DELETE_ERROR", "Failed to delete user")
		}
		return
	}

	h.audit.Log(r, claims.Username, "USER_DELETE", user.Username, "ok", nil)
	model.RespondJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// ChangePassword handles PATCH /api/auth/users/:id/password - protected, admin or self.
// Self-or-admin authorization is enforced by middleware.RequireSelfOrAdmin on
// the route. A self-service change must prove the current password, so a
// stolen access token alone cannot take over the account. Every successful
// change revokes the target's refresh sessions; a self-service change then
// issues a fresh refresh cookie so the calling device stays signed in.
func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	claims := mw.ClaimsFromContext(r)

	userID := r.PathValue("id")
	if userID == "" {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "User ID is required")
		return
	}

	var req PasswordChangeRequest
	if !DecodeJSON(w, r, &req) {
		return
	}

	if req.Password == "" {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Password is required")
		return
	}

	if err := service.ValidatePassword(req.Password); err != nil {
		model.RespondError(w, http.StatusBadRequest, "WEAK_PASSWORD", err.Error())
		return
	}

	var verified *model.CCUser
	if userID == claims.UserID {
		verified = h.verifyCurrentPassword(w, r, claims, req.CurrentPassword)
		if verified == nil {
			return
		}
	}
	hash, err := h.authSvc.HashPassword(req.Password)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "HASH_ERROR", "Failed to hash password")
		return
	}
	username, replacement, err := h.authSvc.ChangePassword(userID, hash, verified)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			model.RespondError(w, http.StatusNotFound, "NOT_FOUND", "User not found")
		case errors.Is(err, service.ErrCredentialsChanged):
			model.RespondError(w, http.StatusUnauthorized, "INVALID_PASSWORD", "Current password is incorrect")
		case errors.Is(err, service.ErrReplacementSession):
			h.audit.Log(r, claims.Username, "PASSWORD_CHANGE", username, "fail", map[string]string{"reason": "session_revoke"})
			model.RespondError(w, http.StatusInternalServerError, "SESSION_REVOKE_ERROR", "Password was not changed because a replacement session could not be created")
		default:
			model.RespondError(w, http.StatusInternalServerError, "UPDATE_ERROR", "Failed to update user")
		}
		return
	}
	h.audit.Log(r, claims.Username, "PASSWORD_CHANGE", username, "ok", nil)
	respondCredentialChange(w, r, replacement)
}

func respondCredentialChange(w http.ResponseWriter, r *http.Request, replacement service.CredentialChangeSession) {
	if replacement.RefreshToken != "" {
		emitRefreshCookie(w, r, replacement.RefreshToken)
	}
	model.RespondJSON(w, http.StatusOK, struct {
		Success bool   `json:"success"`
		Token   string `json:"token,omitempty"`
	}{true, replacement.AccessToken})
}

// verifyCurrentPassword checks the caller's current password and writes the
// error response when it fails. Wrong guesses share the login per-user rate
// limit buckets so this endpoint cannot be used to brute-force the password.
func (h *AuthHandler) verifyCurrentPassword(w http.ResponseWriter, r *http.Request, claims *model.Claims, current string) *model.CCUser {
	user := h.authSvc.GetUserByID(claims.UserID)
	if user == nil {
		model.RespondError(w, http.StatusNotFound, "NOT_FOUND", "User not found")
		return nil
	}
	ip := mw.ExtractIP(r)
	if h.limiter != nil {
		if blocked, retry := h.limiter.CheckAuthUser(user.Username, ip); blocked {
			mw.RespondTooManyRequests(w, retry)
			return nil
		}
	}
	if current == "" || !h.authSvc.VerifyPassword(user.PasswordHash, current) {
		if h.limiter != nil && current != "" {
			h.limiter.RecordAuthUser(user.Username, ip)
		}
		h.audit.Log(r, claims.Username, "PASSWORD_CHANGE", user.Username, "fail", map[string]string{"reason": "bad_current_password"})
		model.RespondError(w, http.StatusUnauthorized, "INVALID_PASSWORD", "Current password is incorrect")
		return nil
	}
	return user
}

// UpdateUser handles PATCH /api/auth/users/:id - protected, admin only.
// Authorization (admin role) is enforced by middleware.RequireAdmin on the
// route. Claims are read from the context solely for audit logging.
func (h *AuthHandler) UpdateUser(w http.ResponseWriter, r *http.Request) {
	claims := mw.ClaimsFromContext(r)

	userID := r.PathValue("id")
	if userID == "" {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "User ID is required")
		return
	}

	var req UpdateUserRequest
	if !DecodeJSON(w, r, &req) {
		return
	}

	// Validate: at least one field must be provided
	if req.Role == nil {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "At least one field (role) must be provided")
		return
	}

	// Validate role value
	if *req.Role != model.RoleAdmin && *req.Role != model.RoleViewer {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Role must be 'admin' or 'viewer'")
		return
	}

	// An administrator changing their own role would revoke the access needed to
	// administer NRCC. Require another administrator to perform that operation.
	if userID == claims.UserID && *req.Role != model.RoleAdmin {
		model.RespondError(w, http.StatusBadRequest, "CANNOT_CHANGE_OWN_ROLE", "Cannot change your own role")
		return
	}

	user, err := h.authSvc.UpdateUserRole(userID, *req.Role, model.NowISO8601())
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			model.RespondError(w, http.StatusNotFound, "NOT_FOUND", "User not found")
		case errors.Is(err, service.ErrCannotDemoteLastAdmin):
			model.RespondError(w, http.StatusForbidden, "CANNOT_DEMOTE_LAST_ADMIN", "Cannot demote the last admin user")
		default:
			model.RespondError(w, http.StatusInternalServerError, "UPDATE_ERROR", "Failed to update user")
		}
		return
	}

	h.audit.Log(r, claims.Username, "USER_UPDATE", user.Username, "ok", map[string]string{"role": string(user.Role)})

	// Return updated user
	resp := model.CCUserPublic{
		ID:        user.ID,
		Username:  user.Username,
		Role:      user.Role,
		CreatedAt: user.CreatedAt,
		UpdatedAt: user.UpdatedAt,
	}

	model.RespondJSON(w, http.StatusOK, resp)
}

// Refresh handles POST /api/auth/refresh — public endpoint.
// Reads the httpOnly refresh cookie, validates the session, rotates
// the refresh token, and returns a new short-lived access token.
// Rate limiting mitigates brute-force attempts and amplification; it does not
// prevent replay of a stolen bearer token. Changing the password or disabling
// MFA invalidates the old credential version, including all refresh sessions.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	// The frontend calls this on every page load, signed in or not. Without a
	// token there is nothing to guess, so it never touches the rate limiter.
	cookie, err := r.Cookie(refreshCookieName)
	if err != nil || cookie.Value == "" {
		model.RespondError(w, http.StatusUnauthorized, "NO_REFRESH_TOKEN", "Refresh token missing")
		return
	}

	ip := mw.ExtractIP(r)
	refreshLock := &h.refreshLocks[refreshLockIndex(ip)]
	refreshLock.Lock()
	defer refreshLock.Unlock()

	// Keep Check and a possible Record/Reset in one transaction. RateLimiter's
	// individual methods are thread-safe, but a split Check/Record sequence is
	// otherwise vulnerable to concurrent requests overshooting the threshold.
	key := "refresh-ip:" + ip
	if h.limiter != nil {
		// A live session is not a guess: whoever shares the address (NAT,
		// reverse proxy) must not be able to lock it out.
		if blocked, retryAfter := h.limiter.Check(key); blocked && !h.isLiveRefreshToken(cookie.Value) {
			w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
	}

	user, refreshToken, err := h.rotateRefreshSession(cookie.Value)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			clearRefreshCookie(w, r)
			model.RespondError(w, http.StatusUnauthorized, "USER_NOT_FOUND", "User no longer exists")
		case errors.Is(err, service.ErrInvalidRefresh):
			if h.limiter != nil {
				h.limiter.Record(key)
			}
			clearRefreshCookie(w, r)
			model.RespondError(w, http.StatusUnauthorized, "INVALID_REFRESH", "Refresh token invalid or expired")
		default:
			model.RespondError(w, http.StatusInternalServerError, "REFRESH_REVOKE_ERROR", "Failed to revoke refresh session")
		}
		return
	}

	token, err := h.authSvc.GenerateToken(user)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "TOKEN_ERROR", "Failed to generate token")
		return
	}

	emitRefreshCookie(w, r, refreshToken)

	response := AuthResponse{
		Token: token,
		User: model.CCUserPublic{
			ID:        user.ID,
			Username:  user.Username,
			Role:      user.Role,
			CreatedAt: user.CreatedAt,
			UpdatedAt: user.UpdatedAt,
		},
	}
	if h.limiter != nil {
		h.limiter.Reset(key)
	}
	model.RespondJSON(w, http.StatusOK, response)
}

func (h *AuthHandler) isLiveRefreshToken(token string) bool {
	_, err := h.authSvc.ValidateRefreshSession(token)
	return err == nil
}

func refreshLockIndex(ip string) uint32 {
	const (
		fnvOffset32 = uint32(2166136261)
		fnvPrime32  = uint32(16777619)
	)

	hash := fnvOffset32
	for i := 0; i < len(ip); i++ {
		hash ^= uint32(ip[i])
		hash *= fnvPrime32
	}
	return hash % refreshLockStripes
}

// isSecureRequest reports whether the cookie Secure flag should be set.
// nrcc serves plain HTTP; TLS is terminated upstream by a reverse proxy,
// which forwards X-Forwarded-Proto: https. A direct TLS connection (r.TLS != nil)
// is also treated as secure for local development with TLS.
func isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func shouldEmitSecureCookie(r *http.Request) bool {
	return isSecureRequest(r) || os.Getenv("NRCC_TLS") == "true"
}

func (h *AuthHandler) setSetupRefreshCookie(w http.ResponseWriter, r *http.Request, userID string) error {
	secure := shouldEmitSecureCookie(r)
	if !secure {
		warnInsecureSetupCookie()
	}
	token, err := h.createRefreshSession(userID)
	if err != nil {
		return err
	}
	writeRefreshCookie(w, token, secure, int(service.RefreshTokenLifetime/time.Second))
	return nil
}

func emitRefreshCookie(w http.ResponseWriter, r *http.Request, token string) {
	secure := isSecureRequest(r)
	writeRefreshCookie(w, token, secure, int(service.RefreshTokenLifetime/time.Second))
	clearLegacyRefreshCookie(w, secure)
}

func clearRefreshCookie(w http.ResponseWriter, r *http.Request) {
	secure := isSecureRequest(r)
	writeRefreshCookie(w, "", secure, -1)
	clearLegacyRefreshCookie(w, secure)
}

func writeRefreshCookie(w http.ResponseWriter, token string, secure bool, maxAge int) {
	// #nosec G124 -- Secure is computed from the transport or proxy configuration.
	http.SetCookie(w, &http.Cookie{
		Name:  refreshCookieName,
		Value: token,
		// Keep the established root scope across login, refresh, and logout.
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAge,
	})
}

// An older MFA cookie would otherwise take precedence over the root cookie.
func clearLegacyRefreshCookie(w http.ResponseWriter, secure bool) {
	// #nosec G124 -- Match the transport security of the root cookie.
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Path:     "/api/auth",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}
