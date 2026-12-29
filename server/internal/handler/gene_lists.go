package handler

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type geneListDTO struct {
	model.GeneList
	Scope       string `json:"scope"`
	CanMaintain bool   `json:"can_maintain"`
}

func geneListView(row model.GeneList) geneListDTO {
	return geneListDTO{row, "personal", true}
}

func (h *TemplateHandler) geneListDB(c *gin.Context) (*gorm.DB, uint) {
	uid, _, _, ok := middleware.GetCurrentUser(c)
	if !ok || uid == 0 {
		response.ErrorUnauthorized(c, "authentication required")
		return nil, 0
	}
	return requireDB(c, h.deps), uid
}

func (h *TemplateHandler) ListGeneLists(c *gin.Context) {
	db, uid := h.geneListDB(c)
	if db == nil {
		return
	}
	page, size, offset := parsePagination(c)
	q := db.Model(&model.GeneList{}).Where("owner = ?", uid)
	if term := strings.ToLower(strings.TrimSpace(c.Query("search"))); term != "" {
		q = q.Where("strpos(lower(concat_ws(' ',name,disease,description,genes::text)), ?) > 0", term)
	}
	var total int64
	var rows []model.GeneList
	if q.Count(&total).Error != nil || q.Order("updated_at DESC, id").Limit(size).Offset(offset).Find(&rows).Error != nil {
		response.ErrorInternal(c, "failed to list gene lists")
		return
	}
	items := make([]geneListDTO, len(rows))
	for i, row := range rows {
		items[i] = geneListView(row)
	}
	response.SuccessList(c, items, total, page, size)
}

func (h *TemplateHandler) GetGeneList(c *gin.Context) {
	db, uid := h.geneListDB(c)
	if db == nil {
		return
	}
	var row model.GeneList
	if err := db.Where("owner = ? AND id = ?", uid, c.Param("id")).First(&row).Error; err != nil {
		resourceError(c, err)
		return
	}
	response.Success(c, geneListView(row))
}

func resourceError(c *gin.Context, err error) {
	var sqlErr interface{ SQLState() string }
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.ErrorNotFound(c, "resource not found")
	case errors.Is(err, gorm.ErrDuplicatedKey) || errors.As(err, &sqlErr) && sqlErr.SQLState() == "23505":
		response.ErrorConflict(c, "name already exists")
	default:
		response.ErrorInternal(c, "resource operation failed")
	}
}

func validResourceText(s string, limit int) bool {
	return !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= limit
}

func (h *TemplateHandler) SaveGeneList(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "gene_lists.manage") {
		return
	}
	db, uid := h.geneListDB(c)
	if db == nil {
		return
	}
	var input struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Disease     string   `json:"disease_category"`
		Category    string   `json:"category"`
		Genes       []string `json:"genes"`
		Expected    uint64   `json:"expected_revision"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	if c.ShouldBindJSON(&input) != nil || len(input.Genes) > 50000 {
		response.ErrorBadRequest(c, "invalid gene list")
		return
	}
	row := model.GeneList{Owner: uid, Name: strings.TrimSpace(input.Name), Description: strings.TrimSpace(input.Description), Disease: strings.TrimSpace(input.Disease), Category: firstNonEmpty(input.Category, "optional"), Revision: 1}
	row.NameKey = strings.ToLower(row.Name)
	if row.Name == "" || !validResourceText(row.Name, 200) || !validResourceText(row.Description, 4000) || !validResourceText(row.Disease, 500) || (row.Category != "core" && row.Category != "important" && row.Category != "optional") {
		response.ErrorBadRequest(c, "invalid gene list fields")
		return
	}
	seen := map[string]bool{}
	for _, s := range input.Genes {
		gene := strings.ToUpper(strings.TrimSpace(s))
		if gene == "" || seen[gene] {
			continue
		}
		if !validResourceText(gene, 100) || strings.IndexFunc(gene, unicode.IsSpace) >= 0 || strings.ContainsAny(gene, ",，;；") {
			response.ErrorBadRequest(c, "invalid gene symbol")
			return
		}
		seen[gene] = true
		row.Genes = append(row.Genes, gene)
	}
	if len(row.Genes) == 0 {
		response.ErrorBadRequest(c, "genes are required")
		return
	}
	if c.Request.Method == http.MethodPost {
		row.ID = uuid.NewString()
		if err := db.Create(&row).Error; err != nil {
			resourceError(c, err)
			return
		}
		response.SuccessCreated(c, geneListView(row))
		return
	}
	row.ID = c.Param("id")
	row.Revision = input.Expected + 1
	result := db.Model(&row).Clauses(clause.Returning{}).Where("owner = ? AND revision = ?", uid, input.Expected).
		Select("Name", "NameKey", "Disease", "Description", "Category", "Genes", "Revision", "UpdatedAt").Updates(&row)
	if result.Error != nil {
		resourceError(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		response.ErrorConflict(c, "gene list changed or unavailable, reload and try again")
		return
	}
	response.Success(c, geneListView(row))
}

func (h *TemplateHandler) DeleteGeneList(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "gene_lists.manage") {
		return
	}
	db, uid := h.geneListDB(c)
	if db == nil {
		return
	}
	result := db.Where("owner = ? AND id = ?", uid, c.Param("id")).Delete(&model.GeneList{})
	if result.Error != nil {
		resourceError(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		response.ErrorNotFound(c, "gene list not found")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}
