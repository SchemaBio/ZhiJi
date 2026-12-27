package handler

import (
	cm "github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type sampleMatch struct {
	model.Sample
	MatchStatus string            `json:"match_status"`
	MatchedPair map[string]string `json:"matched_pair"`
	one, two    *cm.DataAsset
	ambiguous   bool
}

func eligibleReads(db *gorm.DB) *gorm.DB {
	return localAssets(db).Where("status = ? AND validation_status = ? AND read_type IN ? AND (expires_at IS NULL OR expires_at > ?)", cm.FileStatusCompleted, "valid", []string{"read1", "read2"}, time.Now())
}

func samePair(a, b *cm.DataAsset) bool {
	return a.LocalImportPairID == nil && b.LocalImportPairID == nil || a.LocalImportPairID != nil && b.LocalImportPairID != nil && *a.LocalImportPairID == *b.LocalImportPairID
}

// One asset query per page. Explicit pairs stay stable when a new run arrives.
func sampleMatches(db *gorm.DB, samples []model.Sample) ([]sampleMatch, error) {
	ids := make([]string, 0, len(samples))
	for _, s := range samples {
		if !s.MatchDisabled {
			ids = append(ids, s.InternalID)
		}
	}
	type key struct{ org, id string }
	grouped := map[key][]*cm.DataAsset{}
	if len(ids) > 0 {
		var files []cm.DataAsset
		if err := eligibleReads(db).Where("internal_id IN ?", ids).Find(&files).Error; err != nil {
			return nil, err
		}
		for i := range files {
			a := &files[i]
			k := key{a.ExternalOrgID, a.InternalID}
			grouped[k] = append(grouped[k], a)
		}
	}
	items := make([]sampleMatch, 0, len(samples))
	for _, s := range samples {
		m := sampleMatch{Sample: s, MatchStatus: "unmatched"}
		if !s.MatchDisabled {
			for _, a := range grouped[key{s.ExternalOrgID, s.InternalID}] {
				target, id := &m.one, s.Read1AssetID
				if a.ReadType == cm.ReadTypeRead2 {
					target, id = &m.two, s.Read2AssetID
				}
				if id != "" && id != a.UUID {
					continue
				}
				if *target != nil {
					m.ambiguous = true
					break
				}
				*target = a
			}
			if m.one != nil && m.two != nil && !samePair(m.one, m.two) {
				m.ambiguous = true
			}
			if m.ambiguous {
				m.one = nil
				m.two = nil
			}
			if m.one != nil && m.two != nil {
				m.MatchedPair = map[string]string{"r1_path": m.one.FileName, "r2_path": m.two.FileName}
				m.MatchStatus = "matched"
			}
		}
		items = append(items, m)
	}
	return items, nil
}

func (h dataHandler) dataLink(c *gin.Context) {
	db := h.db(c)
	var s model.Sample
	if err := db.First(&s, "uuid = ?", c.Param("id")).Error; err != nil {
		uploadFailure(c, err)
		return
	}
	rows, err := sampleMatches(db, []model.Sample{s})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	m := rows[0]
	response.Success(c, gin.H{"read1": m.one, "read2": m.two, "unavailable": m.ambiguous || (s.Read1AssetID != "" && m.MatchedPair == nil)})
}

func (h dataHandler) clearPair(c *gin.Context) { h.setPair(c, true) }
func (h dataHandler) bindPair(c *gin.Context)  { h.setPair(c, false) }
func (h dataHandler) setPair(c *gin.Context, clear bool) {
	var req struct {
		One string `json:"read1_asset_id"`
		Two string `json:"read2_asset_id"`
		Job string `json:"upload_job_id"`
	}
	if !clear && (c.ShouldBindJSON(&req) != nil || req.Job == "" && (req.One == "" || req.Two == "")) {
		response.ErrorBadRequest(c, "expected FASTQ pair or upload job")
		return
	}
	db := h.db(c)
	err := db.Transaction(func(tx *gorm.DB) error {
		var s model.Sample
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, "uuid = ?", c.Param("id")).Error; err != nil {
			return err
		}
		if !clear {
			q := eligibleReads(tx).Where("external_org_id = ? AND internal_id = ?", s.ExternalOrgID, s.InternalID)
			if req.Job != "" {
				q = q.Where("upload_file_id IN (?)", tx.Model(&cm.UploadFile{}).Select("id").Where("job_uuid = ?", req.Job))
			} else {
				q = q.Where("uuid IN ?", []string{req.One, req.Two})
			}
			var files []cm.DataAsset
			if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).Order("id").Find(&files).Error; err != nil {
				return err
			}
			if len(files) != 2 {
				return errAssetConflict
			}
			a, b := &files[0], &files[1]
			if a.ReadType == cm.ReadTypeRead2 {
				a, b = b, a
			}
			if a.ReadType != cm.ReadTypeRead1 || b.ReadType != cm.ReadTypeRead2 || !samePair(a, b) || req.Job == "" && (a.UUID != req.One || b.UUID != req.Two) {
				return errAssetConflict
			}
			req.One, req.Two = a.UUID, b.UUID
		}
		return tx.Model(&s).Updates(map[string]any{"read1_asset_id": req.One, "read2_asset_id": req.Two, "match_disabled": clear}).Error
	})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	NewSampleHandler(h.deps).Get(c)
}
