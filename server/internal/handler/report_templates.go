package handler

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const localTemplate = "somatic-workbook"
const maxReportSize = 12 << 20
const spreadsheetMIME = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func (h *ResultHandler) RegisterReports(group *gin.RouterGroup) {
	group.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		if requireDB(c, h.deps) == nil {
			c.Abort()
			return
		}
		if c.Request.Method != http.MethodGet {
			limit := int64(64 << 10)
			if strings.HasSuffix(c.FullPath(), "/reports/upload") {
				limit = maxReportSize + (64 << 10)
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
			perm := "interpretation_reports.manage"
			if strings.Contains(c.FullPath(), "/report-templates") {
				perm = "report_services.manage"
			}
			if !hasBusinessPermission(c, h.deps, perm) {
				c.Abort()
				return
			}
		}
	})
	templates := group.Group("/report-templates")
	templates.GET("", h.listTemplates)
	templates.POST("", h.saveTemplate)
	templates.PUT("/:template", h.saveTemplate)
	templates.POST("/validate-endpoint", h.validateRenderer)
	templates.PUT("/:template/status", h.changeTemplate)
	templates.DELETE("/:template", h.changeTemplate)
	tasks := group.Group("/tasks/:id")
	tasks.GET("/report-preview", h.previewReport)
	tasks.GET("/report-generations", h.listReports)
	tasks.GET("/reports", h.listReports)
	tasks.POST("/reports", h.generateReport)
	tasks.POST("/reports/upload", h.uploadReport)
	tasks.GET("/reports/:report/download", h.reportDownload)
	tasks.GET("/reports/:report/download-url", h.reportDownload)
	tasks.PATCH("/reports/:report/status", h.reviewReport)
	tasks.DELETE("/reports/:report", h.reviewReport)
}

type templateInput struct {
	Name             string
	Description      string
	APIEndpoint      string
	APIKey           string
	ExpectedRevision uint
	TemplateID       string
	ContractVersion  string
}

func (h *ResultHandler) ownedTemplates(c *gin.Context) *gorm.DB {
	uid, _, _, _ := middleware.GetCurrentUser(c)
	org, _ := middleware.GetCurrentOrg(c)
	return h.deps.DB.WithContext(c.Request.Context()).Where("owner = ? AND org = ?", uid, org)
}
func templateDTO(t model.ReportTemplate) gin.H {
	return gin.H{"id": t.ID, "name": t.Name, "description": t.Description, "isActive": t.Active, "revision": t.Revision, "apiEndpoint": t.Endpoint, "hasApiKey": len(t.Credential) > 0, "contractVersion": t.Contract, "createdAt": t.CreatedAt, "updatedAt": t.UpdatedAt, "canMaintain": true, "scope": "personal"}
}
func (h *ResultHandler) listTemplates(c *gin.Context) {
	q := h.ownedTemplates(c)
	if c.Query("include_inactive") != "true" {
		q = q.Where("active = true")
	}
	var rows []model.ReportTemplate
	if err := q.Order("created_at DESC").Find(&rows).Error; err != nil {
		response.ErrorInternal(c, "cannot load templates")
		return
	}
	out := []gin.H{{"id": localTemplate, "name": "ZhiJi · Somatic XLSX", "description": "SNV / InDel · CNV · Fusion", "contractVersion": model.ReportContract, "scope": "builtin", "canMaintain": false, "revision": 1, "isActive": true}}
	for _, t := range rows {
		out = append(out, templateDTO(t))
	}
	response.Success(c, out)
}

// Only the deployment operator can designate a recipient of report snapshots.
func rendererAllowed(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return false
	}
	for _, allowed := range strings.Split(os.Getenv("ZHIJI_REPORT_ENDPOINTS"), ",") {
		if strings.TrimSpace(allowed) == endpoint {
			return true
		}
	}
	return false
}

func (h *ResultHandler) reportCipher() (cipher.AEAD, error) {
	secret := h.deps.Config.JWT.Secret
	if len(secret) < 32 {
		return nil, errors.New("missing report key")
	}
	key, err := hkdf.Key(sha256.New, []byte(secret), nil, "zhiji/report-service/v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (h *ResultHandler) saveTemplate(c *gin.Context) {
	var in templateInput
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Name) == "" || len(in.Name) > 200 || len(in.Description) > 2000 || in.ContractVersion != model.ReportContract || !rendererAllowed(in.APIEndpoint) {
		response.ErrorBadRequest(c, "invalid report service or endpoint not enabled in ZHIJI_REPORT_ENDPOINTS")
		return
	}
	var t model.ReportTemplate
	id := c.Param("template")
	if id == "" {
		t.ID = uuid.NewString()
		t.Owner, _, _, _ = middleware.GetCurrentUser(c)
		t.Org, _ = middleware.GetCurrentOrg(c)
		t.Contract = model.ReportContract
		t.Active = true
	} else if h.ownedTemplates(c).First(&t, "id = ?", id).Error != nil {
		response.ErrorNotFound(c, "template not found")
		return
	} else if in.ExpectedRevision != t.Revision {
		response.ErrorConflict(c, "template changed")
		return
	}
	if strings.TrimSpace(in.APIKey) == "" {
		if in.APIEndpoint != t.Endpoint || len(t.Credential) == 0 {
			response.ErrorBadRequest(c, "a new endpoint requires an API key")
			return
		}
	} else {
		aead, err := h.reportCipher()
		if err != nil {
			response.ErrorInternal(c, "report credential encryption unavailable")
			return
		}
		t.Credential = aead.Seal(nil, nil, []byte(strings.TrimSpace(in.APIKey)), []byte(t.ID+in.APIEndpoint))
	}
	t.Endpoint = in.APIEndpoint
	t.Name = strings.TrimSpace(in.Name)
	t.Description = strings.TrimSpace(in.Description)
	t.Revision++
	if id == "" {
		if h.deps.DB.WithContext(c.Request.Context()).Create(&t).Error != nil {
			response.ErrorInternal(c, "cannot save template")
			return
		}
		response.SuccessCreated(c, templateDTO(t))
		return
	}
	res := h.ownedTemplates(c).Model(&t).Where("revision = ?", in.ExpectedRevision).Select("name", "description", "endpoint", "revision", "credential", "updated_at").Updates(&t)
	if res.Error != nil || res.RowsAffected != 1 {
		response.ErrorConflict(c, "template changed")
		return
	}
	response.Success(c, templateDTO(t))
}
func (h *ResultHandler) changeTemplate(c *gin.Context) {
	var t model.ReportTemplate
	if h.ownedTemplates(c).First(&t, "id = ?", c.Param("template")).Error != nil {
		response.ErrorNotFound(c, "template not found")
		return
	}
	q := h.ownedTemplates(c).Model(&t).Where("revision = ?", t.Revision)
	var res *gorm.DB
	if c.Request.Method == "DELETE" {
		res = q.Where("active = false").Delete(&t)
	} else {
		var in struct {
			Active *bool `json:"isActive"`
		}
		if c.ShouldBindJSON(&in) != nil || in.Active == nil {
			response.ErrorBadRequest(c, "missing template status")
			return
		}
		res = q.Updates(map[string]any{"active": *in.Active, "revision": t.Revision + 1})
	}
	if res.Error != nil || res.RowsAffected != 1 {
		response.ErrorConflict(c, "disable the template before deletion or refresh")
		return
	}
	response.Success(c, templateDTO(t))
}

func (h *ResultHandler) callRenderer(c *gin.Context, t model.ReportTemplate, key, id string, body []byte) (*http.Response, error) {
	if !rendererAllowed(t.Endpoint) {
		return nil, errors.New("report endpoint disabled")
	}
	if key == "" {
		aead, err := h.reportCipher()
		if err != nil {
			return nil, err
		}
		data, err := aead.Open(nil, nil, t.Credential, []byte(t.ID+t.Endpoint))
		if err != nil {
			return nil, err
		}
		key = string(data)
	}
	method := http.MethodHead
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), method, t.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", id)
	}
	client := http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client.Do(req)
}
func (h *ResultHandler) validateRenderer(c *gin.Context) {
	var in templateInput
	if c.ShouldBindJSON(&in) != nil || !rendererAllowed(in.APIEndpoint) {
		response.ErrorBadRequest(c, "endpoint not enabled in ZHIJI_REPORT_ENDPOINTS")
		return
	}
	t := model.ReportTemplate{Endpoint: in.APIEndpoint}
	if in.APIKey == "" && (in.TemplateID == "" || h.ownedTemplates(c).Where("endpoint = ?", in.APIEndpoint).First(&t, "id = ?", in.TemplateID).Error != nil) {
		response.ErrorBadRequest(c, "API key required")
		return
	}
	res, err := h.callRenderer(c, t, in.APIKey, "", nil)
	if err != nil {
		response.Error(c, 502, "report service unreachable")
		return
	}
	defer res.Body.Close()
	response.Success(c, gin.H{"reachable": true, "status_code": res.StatusCode, "authenticated": res.StatusCode/100 == 2, "protocol_verified": false, "head_supported": res.StatusCode != 405 && res.StatusCode != 501})
}

func reportBytes(r io.Reader) ([]byte, string, string, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxReportSize+1))
	if err == nil && len(data) <= maxReportSize {
		if bytes.HasPrefix(data, []byte("%PDF-")) && bytes.Contains(data, []byte("%%EOF")) {
			return data, "application/pdf", ".pdf", nil
		}
		if validWorkbook(data) {
			return data, spreadsheetMIME, ".xlsx", nil
		}
	}
	return nil, "", "", errors.New("expected PDF or XLSX up to 12 MiB")
}
