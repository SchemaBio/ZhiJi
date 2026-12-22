package handler

import (
	"strconv"
	"strings"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/auth"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// UserHandler provides self-hosted admin account management.
type UserHandler struct {
	deps *octapp.CoreDeps
}

func NewUserHandler(deps *octapp.CoreDeps) *UserHandler {
	return &UserHandler{deps: deps}
}

type createUserRequest struct {
	Email       string   `json:"email"`
	Name        string   `json:"name"`
	Password    string   `json:"password"`
	SystemRole  string   `json:"system_role"`
	Permissions []string `json:"permissions"`
}

type updateUserRequest struct {
	Name        *string   `json:"name"`
	SystemRole  *string   `json:"system_role"`
	IsActive    *bool     `json:"is_active"`
	Permissions *[]string `json:"permissions"`
}

func (h *UserHandler) List(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	page, pageSize, offset := parsePagination(c)
	q := db.Model(&coremodel.User{})
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		q = q.Where("LOWER(email) LIKE ? OR LOWER(name) LIKE ?", like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		response.ErrorInternal(c, "failed to count users")
		return
	}
	var rows []coremodel.User
	if err := q.Order("id ASC").Limit(pageSize).Offset(offset).Find(&rows).Error; err != nil {
		response.ErrorInternal(c, "failed to list users")
		return
	}
	items := make([]gin.H, 0, len(rows))
	for i := range rows {
		items = append(items, userDTO(&rows[i], h.deps))
	}
	response.SuccessList(c, items, total, page, pageSize)
}

func (h *UserHandler) ListPending(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var rows []coremodel.User
	if err := db.Where("approval_status = ?", coremodel.ApprovalStatusPending).Order("created_at ASC").Find(&rows).Error; err != nil {
		response.ErrorInternal(c, "failed to list pending users")
		return
	}
	items := make([]gin.H, 0, len(rows))
	for i := range rows {
		items = append(items, userDTO(&rows[i], h.deps))
	}
	response.Success(c, items)
}

func (h *UserHandler) Get(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorBadRequest(c, "invalid user id")
		return
	}
	var user coremodel.User
	if err := db.First(&user, id).Error; err != nil {
		response.ErrorNotFound(c, "user not found")
		return
	}
	response.Success(c, userDTO(&user, h.deps))
}

func (h *UserHandler) Create(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var req createUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	name := strings.TrimSpace(req.Name)
	if email == "" || name == "" || len(req.Password) < 8 {
		response.ErrorBadRequest(c, "email, name, and password (min 8 chars) are required")
		return
	}
	role := coremodel.SystemRoleUser
	if req.SystemRole == string(coremodel.SystemRoleSuperAdmin) || req.SystemRole == "PLATFORM_ADMIN" {
		role = coremodel.SystemRoleSuperAdmin
	}
	perms, err := model.NormalizePermissions(req.Permissions)
	if err != nil {
		response.ErrorBadRequest(c, err.Error())
		return
	}
	var existing int64
	if err := db.Model(&coremodel.User{}).Where("LOWER(email) = ?", email).Count(&existing).Error; err != nil {
		response.ErrorInternal(c, "failed to verify email uniqueness")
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
		SystemRole:     role,
		Permissions:    perms,
		StorageFolder:  uuid.NewString(),
		IsActive:       true,
		ApprovalStatus: coremodel.ApprovalStatusApproved,
		TokenVersion:   1,
	}
	if err := db.Create(&user).Error; err != nil {
		response.ErrorInternal(c, "failed to create user")
		return
	}
	response.SuccessCreated(c, userDTO(&user, h.deps))
}

func (h *UserHandler) Update(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorBadRequest(c, "invalid user id")
		return
	}
	var req updateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	var user coremodel.User
	if err := db.First(&user, id).Error; err != nil {
		response.ErrorNotFound(c, "user not found")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		user.Name = strings.TrimSpace(*req.Name)
	}
	if req.SystemRole != nil {
		if *req.SystemRole == string(coremodel.SystemRoleSuperAdmin) || *req.SystemRole == "PLATFORM_ADMIN" {
			user.SystemRole = coremodel.SystemRoleSuperAdmin
		} else {
			user.SystemRole = coremodel.SystemRoleUser
		}
		user.TokenVersion = auth.EffectiveTokenVersion(user.TokenVersion) + 1
	}
	if req.IsActive != nil {
		user.IsActive = *req.IsActive
		if !user.IsActive {
			user.TokenVersion = auth.EffectiveTokenVersion(user.TokenVersion) + 1
		}
	}
	if req.Permissions != nil {
		perms, err := model.NormalizePermissions(*req.Permissions)
		if err != nil {
			response.ErrorBadRequest(c, err.Error())
			return
		}
		user.Permissions = perms
	}
	if err := db.Save(&user).Error; err != nil {
		response.ErrorInternal(c, "failed to update user")
		return
	}
	response.Success(c, userDTO(&user, h.deps))
}

func (h *UserHandler) Delete(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorBadRequest(c, "invalid user id")
		return
	}
	res := db.Delete(&coremodel.User{}, id)
	if res.Error != nil {
		response.ErrorInternal(c, "failed to delete user")
		return
	}
	if res.RowsAffected == 0 {
		response.ErrorNotFound(c, "user not found")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func (h *UserHandler) Approve(c *gin.Context) {
	h.setApproval(c, coremodel.ApprovalStatusApproved, true)
}

func (h *UserHandler) Reject(c *gin.Context) {
	h.setApproval(c, coremodel.ApprovalStatusRejected, false)
}

func (h *UserHandler) setApproval(c *gin.Context, status coremodel.ApprovalStatus, active bool) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorBadRequest(c, "invalid user id")
		return
	}
	var user coremodel.User
	if err := db.First(&user, id).Error; err != nil {
		response.ErrorNotFound(c, "user not found")
		return
	}
	user.ApprovalStatus = status
	user.IsActive = active
	if !active {
		user.TokenVersion = auth.EffectiveTokenVersion(user.TokenVersion) + 1
	}
	if err := db.Save(&user).Error; err != nil {
		response.ErrorInternal(c, "failed to update approval status")
		return
	}
	response.Success(c, userDTO(&user, h.deps))
}
