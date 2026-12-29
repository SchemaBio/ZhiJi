package model

import "time"

// Gene lists belong to individual accounts on a self-hosted installation.
type GeneList struct {
	ID          string    `json:"id" gorm:"primaryKey;size:36"`
	Owner       uint      `json:"-" gorm:"not null;uniqueIndex:zhiji_gene_list_name"`
	NameKey     string    `json:"-" gorm:"not null;uniqueIndex:zhiji_gene_list_name"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Disease     string    `json:"disease_category"`
	Category    string    `json:"category"`
	Genes       []string  `json:"genes" gorm:"serializer:json;type:jsonb;not null"`
	Revision    uint64    `json:"revision" gorm:"not null"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Pipeline presets only reference server-defined workflows. Tasks record the
// resolved workflow and a snapshot, so editing a preset never changes a retry.
type PipelinePreset struct {
	ID          string    `json:"id" gorm:"primaryKey;size:36"`
	BaseID      string    `json:"base_pipeline_id" gorm:"not null"`
	Name        string    `json:"name"`
	NameKey     string    `json:"-" gorm:"uniqueIndex;not null"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Revision    uint64    `json:"revision" gorm:"not null"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
