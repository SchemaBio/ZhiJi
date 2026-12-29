// Package model defines ZhiJi somatic domain models layered on top of
// Octopus pkg/coremodel.
package model

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

const SomaticProduct = "somatic"

// BusinessPermissions lists the self-hosted permission keys aligned with web/src/lib/permissions.ts.
var BusinessPermissions = []string{
	"samples.write",
	"data.manage",
	"tasks.manage",
	"pipelines.manage",
	"gene_lists.manage",
	"bed.manage",
	"baselines.manage",
	"report_services.manage",
	"interpretation_reports.manage",
}

// NormalizePermissions validates and returns permissions in canonical order.
func NormalizePermissions(values []string) ([]string, error) {
	allowed := make(map[string]bool, len(BusinessPermissions))
	for _, p := range BusinessPermissions {
		allowed[p] = true
	}
	seen := make(map[string]bool, len(values))
	for _, p := range values {
		if !allowed[p] {
			return nil, fmt.Errorf("invalid permission: %s", p)
		}
		seen[p] = true
	}
	out := make([]string, 0, len(seen))
	for _, p := range BusinessPermissions {
		if seen[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

// Sample represents a tumor or matched-normal biospecimen tracked by ZhiJi.
type Sample struct {
	Read1AssetID      string         `json:"-" gorm:"size:36"`
	Read2AssetID      string         `json:"-" gorm:"size:36"`
	MatchDisabled     bool           `json:"-" gorm:"default:false"`
	ID                uint           `json:"-" gorm:"primaryKey"`
	UUID              string         `json:"id" gorm:"uniqueIndex;size:36;not null"`
	InternalID        string         `json:"internal_id" gorm:"size:100;index;not null"`
	Gender            string         `json:"gender" gorm:"size:20;default:'unknown'"`
	Age               *int           `json:"age,omitempty"`
	SampleType        string         `json:"sample_type" gorm:"size:64;default:'其他'"`
	CancerType        string         `json:"cancer_type,omitempty" gorm:"size:120;index"`
	CollectionSite    string         `json:"collection_site,omitempty" gorm:"size:120"`
	TumorPurity       *float64       `json:"tumor_purity,omitempty"`
	NormalSampleID    string         `json:"normal_sample_id,omitempty" gorm:"size:36;index"`
	Batch             string         `json:"batch,omitempty" gorm:"size:100;index"`
	ClinicalDiagnosis string         `json:"clinical_diagnosis,omitempty" gorm:"type:text"`
	Remark            string         `json:"remark,omitempty" gorm:"type:text"`
	ProjectID         uint           `json:"project_id,omitempty" gorm:"index"`
	ExternalOrgID     string         `json:"-" gorm:"size:100;index"`
	TenantID          string         `json:"-" gorm:"size:160;index"`
	CreatedBy         uint           `json:"created_by" gorm:"index"`
	ExpiresAt         *time.Time     `json:"expires_at,omitempty" gorm:"index;type:timestamptz"`
	CreatedAt         time.Time      `json:"created_at" gorm:"autoCreateTime;type:timestamptz"`
	UpdatedAt         time.Time      `json:"updated_at" gorm:"autoUpdateTime;type:timestamptz"`
	DeletedAt         gorm.DeletedAt `json:"-" gorm:"index"`
}

func (Sample) TableName() string { return "samples" }

// SomaticModels returns the somatic-specific GORM models merged with Octopus CoreModels.
func SomaticModels() []interface{} {
	return []interface{}{
		&Sample{},
		&GeneList{},
		&PipelinePreset{},
		&ResultDataset{},
		&ResultArtifact{},
		&ResultRowAdjustment{},
		&AssessmentDraft{},
		&ResultRowAdjustmentEvent{},
		&ResultSavedView{},
		&ReportTemplate{},
		&Report{},
	}
}
