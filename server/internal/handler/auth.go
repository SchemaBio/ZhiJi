package handler

import (
	"errors"
	"strings"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/auth"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuthHandler serves authentication endpoints backed by Octopus JWT and user services.
type AuthHandler struct {
	deps *octapp.CoreDeps
}

func NewAuthHandler(deps *octapp.CoreDeps) *AuthHandler {
	return &AuthHandler{deps: deps}
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type updateMeRequest struct {
	Name string `json:"name"`
}

type changePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

func (h *AuthHandler) Login(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || req.Password == "" {
		response.ErrorBadRequest(c, "email and password are required")
		return
	}

	var user coremodel.User
	if err := db.Where("LOWER(email) = ?", email).First(&user).Error; err != nil {
		response.ErrorUnauthorized(c, response.SanitizeAuthError(errors.New("invalid email or password")))
		return
	}
	if !user.IsActive || user.ApprovalStatus != coremodel.ApprovalStatusApproved {
		response.ErrorUnauthorized(c, response.SanitizeAuthError(errors.New("account is disabled")))
		return
	}
	prepared := auth.PreparePassword(req.Password, email, h.deps.Config.JWT.ClientPasswordHashEnabled)
	if !auth.CheckPassword(prepared, user.Password) && !auth.CheckPassword(req.Password, user.Password) {
		response.ErrorUnauthorized(c, response.SanitizeAuthError(errors.New("invalid email or password")))
		return
	}

	access, refresh, expiresAt, err := h.deps.JWT.GenerateSessionTokens(auth.Principal{
		ID:           user.ID,
		Email:        user.Email,
		Role:         string(user.SystemRole),
		IsActive:     user.IsActive,
		TokenVersion: user.TokenVersion,
	}, req.Remember)
	if err != nil {
		response.ErrorInternal(c, "failed to issue session tokens")
		return
	}
	auth.SetTokenCookies(c, &h.deps.Config.JWT, access, refresh, req.Remember)
	response.Success(c, gin.H{
		"user":          userDTO(&user, h.deps),
		"access_token":  access,
		"refresh_token": refresh,
		"expires_at":    expiresAt,
	})
}

func (h *AuthHandler) Register(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	name := strings.TrimSpace(req.Name)
	if email == "" || !strings.Contains(email, "@") {
		response.ErrorBadRequest(c, "valid email is required")
		return
	}
	if len(req.Password) < 8 {
		response.ErrorBadRequest(c, "password must be at least 8 characters")
		return
	}
	if name == "" {
		name = strings.SplitN(email, "@", 2)[0]
	}

	var existing int64
	if err := db.Model(&coremodel.User{}).Where("LOWER(email) = ?", email).Count(&existing).Error; err != nil {
		response.ErrorInternal(c, "failed to verify account uniqueness")
		return
	}
	if existing > 0 {
		response.ErrorConflict(c, "email already exists")
		return
	}

	prepared := auth.PreparePassword(req.Password, email, h.deps.Config.JWT.ClientPasswordHashEnabled)
	hashed, err := auth.HashPassword(prepared)
	if err != nil {
		response.ErrorInternal(c, "failed to hash password")
		return
	}
	username := email
	if len(username) > 50 {
		username = username[:50]
	}
	user := coremodel.User{
		Username:       username,
		Email:          email,
		Name:           name,
		Password:       hashed,
		SystemRole:     coremodel.SystemRoleUser,
		StorageFolder:  uuid.NewString(),
		IsActive:       true,
		ApprovalStatus: coremodel.ApprovalStatusApproved,
		TokenVersion:   1,
		Permissions:    []string{},
	}
	if err := db.Create(&user).Error; err != nil {
		response.ErrorInternal(c, "failed to create user")
		return
	}
	access, refresh, expiresAt, err := h.deps.JWT.GenerateSessionTokens(auth.Principal{
		ID:           user.ID,
		Email:        user.Email,
		Role:         string(user.SystemRole),
		IsActive:     user.IsActive,
		TokenVersion: user.TokenVersion,
	}, false)
	if err != nil {
		response.ErrorInternal(c, "failed to issue session tokens")
		return
	}
	auth.SetTokenCookies(c, &h.deps.Config.JWT, access, refresh, false)
	response.SuccessCreated(c, gin.H{
		"user":          userDTO(&user, h.deps),
		"access_token":  access,
		"refresh_token": refresh,
		"expires_at":    expiresAt,
	})
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	token, _ := c.Cookie("refresh_token")
	if strings.TrimSpace(token) == "" {
		var req refreshRequest
		_ = c.ShouldBindJSON(&req)
		token = strings.TrimSpace(req.RefreshToken)
	}
	if token == "" {
		response.ErrorUnauthorized(c, "refresh token is required")
		return
	}
	claims, err := h.deps.JWT.ValidateRefreshToken(token)
	if err != nil {
		response.ErrorUnauthorized(c, "invalid or expired refresh token")
		return
	}
	var user coremodel.User
	if err := db.First(&user, claims.UserID).Error; err != nil {
		response.ErrorUnauthorized(c, "account is not active")
		return
	}
	principal := &auth.Principal{
		ID:           user.ID,
		Email:        user.Email,
		Role:         string(user.SystemRole),
		IsActive:     user.IsActive,
		TokenVersion: user.TokenVersion,
	}
	if !auth.ClaimsMatchPrincipal(claims, principal) {
		response.ErrorUnauthorized(c, "session is no longer valid")
		return
	}
	access, refresh, expiresAt, err := h.deps.JWT.GenerateSessionTokens(*principal, claims.Remember)
	if err != nil {
		response.ErrorInternal(c, "failed to refresh session tokens")
		return
	}
	auth.SetTokenCookies(c, &h.deps.Config.JWT, access, refresh, claims.Remember)
	response.Success(c, gin.H{
		"access_token":  access,
		"refresh_token": refresh,
		"expires_at":    expiresAt,
	})
}

func (h *AuthHandler) Logout(c *gin.Context) {
	if h.deps != nil && h.deps.DB != nil {
		if token, err := c.Cookie("access_token"); err == nil && token != "" {
			if claims, err := h.deps.JWT.ValidateAccessToken(token); err == nil {
				_ = h.deps.DB.WithContext(c.Request.Context()).
					Model(&coremodel.User{}).
					Where("id = ?", claims.UserID).
					UpdateColumn("token_version", gorm.Expr("token_version + 1")).Error
			}
		}
	}
	if h.deps != nil && h.deps.Config != nil {
		auth.ClearTokenCookies(c, &h.deps.Config.JWT)
	}
	response.Success(c, gin.H{"message": "logged out"})
}

func (h *AuthHandler) Me(c *gin.Context) {
	uid, email, role, ok := middleware.GetCurrentUser(c)
	if !ok {
		response.ErrorUnauthorized(c, "authentication required")
		return
	}
	if c.GetBool("external_auth") {
		orgID, _ := middleware.GetCurrentOrg(c)
		response.Success(c, gin.H{
			"id":          uid,
			"email":       email,
			"name":        email,
			"system_role": role,
			"org_id":      orgID,
			"is_active":   true,
			"permissions": h.deps.Permissions.All(),
		})
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var user coremodel.User
	if err := db.First(&user, uid).Error; err != nil {
		response.ErrorNotFound(c, "user not found")
		return
	}
	response.Success(c, userDTO(&user, h.deps))
}

func (h *AuthHandler) UpdateMe(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	uid, _, _, ok := middleware.GetCurrentUser(c)
	if !ok {
		response.ErrorUnauthorized(c, "authentication required")
		return
	}
	var req updateMeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		response.ErrorBadRequest(c, "name is required")
		return
	}
	var user coremodel.User
	if err := db.First(&user, uid).Error; err != nil {
		response.ErrorNotFound(c, "user not found")
		return
	}
	user.Name = name
	if err := db.Save(&user).Error; err != nil {
		response.ErrorInternal(c, "failed to update profile")
		return
	}
	response.Success(c, userDTO(&user, h.deps))
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	uid, _, _, ok := middleware.GetCurrentUser(c)
	if !ok {
		response.ErrorUnauthorized(c, "authentication required")
		return
	}
	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	if len(req.NewPassword) < 8 {
		response.ErrorBadRequest(c, "new password must be at least 8 characters")
		return
	}
	var user coremodel.User
	if err := db.First(&user, uid).Error; err != nil {
		response.ErrorNotFound(c, "user not found")
		return
	}
	clientHash := h.deps.Config.JWT.ClientPasswordHashEnabled
	preparedOld := auth.PreparePassword(req.OldPassword, user.Email, clientHash)
	if !auth.CheckPassword(preparedOld, user.Password) && !auth.CheckPassword(req.OldPassword, user.Password) {
		response.ErrorBadRequest(c, "current password is incorrect")
		return
	}
	preparedNew := auth.PreparePassword(req.NewPassword, user.Email, clientHash)
	hashed, err := auth.HashPassword(preparedNew)
	if err != nil {
		response.ErrorInternal(c, "failed to hash password")
		return
	}
	user.Password = hashed
	user.TokenVersion = auth.EffectiveTokenVersion(user.TokenVersion) + 1
	if err := db.Save(&user).Error; err != nil {
		response.ErrorInternal(c, "failed to update password")
		return
	}
	access, refresh, expiresAt, err := h.deps.JWT.GenerateSessionTokens(auth.Principal{
		ID:           user.ID,
		Email:        user.Email,
		Role:         string(user.SystemRole),
		IsActive:     user.IsActive,
		TokenVersion: user.TokenVersion,
	}, c.GetBool("remember_session"))
	if err != nil {
		response.ErrorInternal(c, "failed to reissue session tokens")
		return
	}
	auth.SetTokenCookies(c, &h.deps.Config.JWT, access, refresh, c.GetBool("remember_session"))
	response.Success(c, gin.H{"expires_at": expiresAt})
}
