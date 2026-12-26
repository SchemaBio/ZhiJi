package handler

import (
	"net/http"
	"strconv"
	"strings"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func requireDB(c *gin.Context, deps *octapp.CoreDeps) *gorm.DB {
	if deps == nil || deps.DB == nil {
		response.Error(c, http.StatusServiceUnavailable, "database unavailable")
		return nil
	}
	return deps.DB.WithContext(c.Request.Context())
}

func parsePagination(c *gin.Context) (page, pageSize, offset int) {
	page = 1
	pageSize = 20
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			page = n
		}
	}
	if raw := strings.TrimSpace(c.Query("page_size")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			if n > 200 {
				n = 200
			}
			pageSize = n
		}
	}
	return page, pageSize, (page - 1) * pageSize
}

func userDTO(u *coremodel.User, deps *octapp.CoreDeps) gin.H {
	perms := []string{}
	if deps != nil && deps.Users != nil {
		perms = deps.Users.EffectivePermissions(u)
	}
	return gin.H{
		"id":              strconv.FormatUint(uint64(u.ID), 10),
		"email":           u.Email,
		"name":            u.Name,
		"permissions":     perms,
		"system_role":     string(u.SystemRole),
		"is_active":       u.IsActive,
		"approval_status": string(u.ApprovalStatus),
		"created_at":      u.CreatedAt,
		"updated_at":      u.UpdatedAt,
	}
}

func hasBusinessPermission(c *gin.Context, deps *octapp.CoreDeps, permission string) bool {
	if deps == nil || deps.Config == nil {
		return false
	}
	if deps.Config.IsSaaS() {
		return true
	}
	uid, _, role, ok := middleware.GetCurrentUser(c)
	if !ok {
		response.ErrorUnauthorized(c, "authentication required")
		return false
	}
	if role == string(coremodel.SystemRoleSuperAdmin) {
		return true
	}
	if deps.DB == nil || deps.Users == nil {
		response.ErrorForbidden(c, "permission denied")
		return false
	}
	var user coremodel.User
	if err := deps.DB.WithContext(c.Request.Context()).First(&user, uid).Error; err != nil {
		response.ErrorForbidden(c, "permission denied")
		return false
	}
	for _, granted := range deps.Users.EffectivePermissions(&user) {
		if granted == permission {
			return true
		}
	}
	response.ErrorForbidden(c, "permission denied")
	return false
}

func applyOrgScope(q *gorm.DB, c *gin.Context, deps *octapp.CoreDeps) *gorm.DB {
	if deps != nil && deps.Config != nil && deps.Config.IsSaaS() {
		if orgID, ok := middleware.GetCurrentOrg(c); ok {
			return q.Where("external_org_id = ?", orgID)
		}
		// Never fall back to an unscoped query when the gateway did not supply an organization.
		return q.Where("1 = 0")
	}
	return q
}
