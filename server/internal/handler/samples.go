package handler

import (
	"strings"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// SampleHandler manages somatic tumor and matched-normal biospecimens.
type SampleHandler struct {
	deps *octapp.CoreDeps
}

func NewSampleHandler(deps *octapp.CoreDeps) *SampleHandler {
	return &SampleHandler{deps: deps}
}

type sampleRequest struct {
	InternalID        string   `json:"internal_id"`
	InternalIDCamel   string   `json:"internalId"`
	Gender            string   `json:"gender"`
	Age               *int     `json:"age"`
	SampleType        string   `json:"sample_type"`
	SampleTypeCamel   string   `json:"sampleType"`
	CancerType        string   `json:"cancer_type"`
	CancerTypeCamel   string   `json:"cancerType"`
	CollectionSite    string   `json:"collection_site"`
	CollectionCamel   string   `json:"collectionSite"`
	TumorPurity       *float64 `json:"tumor_purity"`
	TumorPurityCamel  *float64 `json:"tumorPurity"`
	NormalSampleID    string   `json:"normal_sample_id"`
	NormalSampleCamel string   `json:"normalSampleId"`
	Batch             string   `json:"batch"`
	ClinicalDiagnosis string   `json:"clinical_diagnosis"`
	ClinicalCamel     string   `json:"clinicalDiagnosis"`
	Remark            string   `json:"remark"`
	ProjectID         uint     `json:"project_id"`
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (h *SampleHandler) List(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	page, pageSize, offset := parsePagination(c)
	q := applyOrgScope(db.Model(&model.Sample{}), c, h.deps)
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		q = q.Where("LOWER(internal_id) LIKE ? OR LOWER(cancer_type) LIKE ? OR LOWER(batch) LIKE ?", like, like, like)
	}
	if cancerType := strings.TrimSpace(c.Query("cancer_type")); cancerType != "" {
		q = q.Where("cancer_type = ?", cancerType)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		response.ErrorInternal(c, "failed to count samples")
		return
	}
	var rows []model.Sample
	if err := q.Order("created_at DESC").Limit(pageSize).Offset(offset).Find(&rows).Error; err != nil {
		response.ErrorInternal(c, "failed to list samples")
		return
	}
	items, err := sampleMatches(db, rows)
	if err != nil {
		response.ErrorInternal(c, "failed to load sample data")
		return
	}
	response.SuccessList(c, items, total, page, pageSize)
}

func (h *SampleHandler) Get(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var sample model.Sample
	if err := applyOrgScope(db, c, h.deps).Where("uuid = ?", id).First(&sample).Error; err != nil {
		response.ErrorNotFound(c, "sample not found")
		return
	}
	items, err := sampleMatches(db, []model.Sample{sample})
	if err != nil {
		response.ErrorInternal(c, "failed to load sample data")
		return
	}
	response.Success(c, items[0])
}

func (h *SampleHandler) Create(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "samples.write") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var req sampleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	internalID := firstNonEmpty(req.InternalID, req.InternalIDCamel)
	if internalID == "" {
		response.ErrorBadRequest(c, "internal_id is required")
		return
	}
	purity := req.TumorPurity
	if purity == nil {
		purity = req.TumorPurityCamel
	}
	if purity != nil && (*purity < 0 || *purity > 1) {
		response.ErrorBadRequest(c, "tumor_purity must be between 0 and 1")
		return
	}
	gender := firstNonEmpty(req.Gender, "unknown")
	if gender != "male" && gender != "female" && gender != "unknown" {
		response.ErrorBadRequest(c, "gender must be male, female, or unknown")
		return
	}
	uid, _, _, _ := middleware.GetCurrentUser(c)
	orgID, _ := middleware.GetCurrentOrg(c)
	sample := model.Sample{
		UUID:              uuid.NewString(),
		InternalID:        internalID,
		Gender:            gender,
		Age:               req.Age,
		SampleType:        firstNonEmpty(req.SampleType, req.SampleTypeCamel, "其他"),
		CancerType:        firstNonEmpty(req.CancerType, req.CancerTypeCamel),
		CollectionSite:    firstNonEmpty(req.CollectionSite, req.CollectionCamel),
		TumorPurity:       purity,
		NormalSampleID:    firstNonEmpty(req.NormalSampleID, req.NormalSampleCamel),
		Batch:             strings.TrimSpace(req.Batch),
		ClinicalDiagnosis: firstNonEmpty(req.ClinicalDiagnosis, req.ClinicalCamel),
		Remark:            strings.TrimSpace(req.Remark),
		ProjectID:         req.ProjectID,
		ExternalOrgID:     orgID,
		CreatedBy:         uid,
	}
	if err := db.Create(&sample).Error; err != nil {
		response.ErrorInternal(c, "failed to create sample")
		return
	}
	response.SuccessCreated(c, sample)
}

func (h *SampleHandler) Update(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "samples.write") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var sample model.Sample
	if err := applyOrgScope(db, c, h.deps).Where("uuid = ?", id).First(&sample).Error; err != nil {
		response.ErrorNotFound(c, "sample not found")
		return
	}
	var req sampleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	if v := firstNonEmpty(req.InternalID, req.InternalIDCamel); v != "" {
		if sample.InternalID != v {
			sample.Read1AssetID = ""
			sample.Read2AssetID = ""
			sample.MatchDisabled = false
		}
		sample.InternalID = v
	}
	if v := strings.TrimSpace(req.Gender); v != "" {
		if v != "male" && v != "female" && v != "unknown" {
			response.ErrorBadRequest(c, "gender must be male, female, or unknown")
			return
		}
		sample.Gender = v
	}
	if req.Age != nil {
		sample.Age = req.Age
	}
	if v := firstNonEmpty(req.SampleType, req.SampleTypeCamel); v != "" {
		sample.SampleType = v
	}
	if v := firstNonEmpty(req.CancerType, req.CancerTypeCamel); v != "" {
		sample.CancerType = v
	}
	if v := firstNonEmpty(req.CollectionSite, req.CollectionCamel); v != "" {
		sample.CollectionSite = v
	}
	if purity := req.TumorPurity; purity != nil {
		if *purity < 0 || *purity > 1 {
			response.ErrorBadRequest(c, "tumor_purity must be between 0 and 1")
			return
		}
		sample.TumorPurity = purity
	} else if purity := req.TumorPurityCamel; purity != nil {
		if *purity < 0 || *purity > 1 {
			response.ErrorBadRequest(c, "tumor_purity must be between 0 and 1")
			return
		}
		sample.TumorPurity = purity
	}
	if v := firstNonEmpty(req.NormalSampleID, req.NormalSampleCamel); v != "" {
		sample.NormalSampleID = v
	}
	if req.Batch != "" {
		sample.Batch = strings.TrimSpace(req.Batch)
	}
	if v := firstNonEmpty(req.ClinicalDiagnosis, req.ClinicalCamel); v != "" {
		sample.ClinicalDiagnosis = v
	}
	if req.Remark != "" {
		sample.Remark = strings.TrimSpace(req.Remark)
	}
	update := db.Model(&sample).Where("updated_at = ?", sample.UpdatedAt).Select("*").Omit("id", "created_at").Updates(&sample)
	if update.Error == nil && update.RowsAffected == 0 {
		response.ErrorConflict(c, "sample changed, refresh and retry")
		return
	}
	if err := update.Error; err != nil {
		response.ErrorInternal(c, "failed to update sample")
		return
	}
	items, err := sampleMatches(db, []model.Sample{sample})
	if err != nil {
		response.ErrorInternal(c, "failed to load sample data")
		return
	}
	response.Success(c, items[0])
}

func (h *SampleHandler) Delete(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "samples.write") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	res := applyOrgScope(db, c, h.deps).Where("uuid = ?", id).Delete(&model.Sample{})
	if res.Error != nil {
		response.ErrorInternal(c, "failed to delete sample")
		return
	}
	if res.RowsAffected == 0 {
		response.ErrorNotFound(c, "sample not found")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}
