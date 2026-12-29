package model

import (
	"time"
)

// ResultDataset tracks one immutable Parquet table imported for a task execution attempt.
type ResultDataset struct {
	ID                 string    `json:"id" gorm:"primaryKey;size:64"`
	TaskUUID           string    `json:"task_uuid" gorm:"size:36;index;uniqueIndex:idx_result_dataset_attempt_table"`
	ExecutionAttemptID string    `json:"execution_attempt_id" gorm:"size:64;index;uniqueIndex:idx_result_dataset_attempt_table"`
	TableKey           string    `json:"table_name" gorm:"column:table_name;size:64;uniqueIndex:idx_result_dataset_attempt_table"`
	DataVersion        string    `json:"data_version" gorm:"size:64;not null"`
	FilePath           string    `json:"-" gorm:"type:text;not null"`
	ObjectSHA256       string    `json:"object_sha256" gorm:"size:64;not null"`
	RowCount           int64     `json:"row_count" gorm:"not null;default:0"`
	FilteredRowCount   int64     `json:"filtered_row_count" gorm:"not null;default:0"`
	ColumnsJSON        string    `json:"-" gorm:"type:text;not null;default:'[]'"`
	AliasesJSON        string    `json:"-" gorm:"type:text;not null;default:'{}'"`
	CreatedAt          time.Time `json:"created_at" gorm:"autoCreateTime;type:timestamptz"`
	UpdatedAt          time.Time `json:"updated_at" gorm:"autoUpdateTime;type:timestamptz"`
}

func (ResultDataset) TableName() string { return "result_datasets" }

// ResultArtifact stores attempt-scoped JSON artifacts (context, biomarkers, chemotherapy, igv, etc.).
type ResultArtifact struct {
	ID                 string    `json:"id" gorm:"primaryKey;size:64"`
	TaskUUID           string    `json:"task_uuid" gorm:"size:36;index;uniqueIndex:idx_result_artifact_attempt_kind"`
	ExecutionAttemptID string    `json:"execution_attempt_id" gorm:"size:64;index;uniqueIndex:idx_result_artifact_attempt_kind"`
	Kind               string    `json:"kind" gorm:"size:64;uniqueIndex:idx_result_artifact_attempt_kind"`
	DataVersion        string    `json:"data_version" gorm:"size:64;not null"`
	PayloadJSON        string    `json:"-" gorm:"type:text;not null;default:'{}'"`
	UpdatedAt          time.Time `json:"updated_at" gorm:"autoUpdateTime;type:timestamptz"`
}

// ResultRowAdjustment stores mutable user interpretation overlays layered on top of immutable Parquet rows.
type ResultRowAdjustment struct {
	ID                 uint      `json:"-" gorm:"primaryKey"`
	TaskUUID           string    `json:"task_uuid" gorm:"size:36;index;uniqueIndex:idx_result_row_adj"`
	ExecutionAttemptID string    `json:"execution_attempt_id" gorm:"size:64;index;uniqueIndex:idx_result_row_adj"`
	DatasetVersion     string    `json:"dataset_version" gorm:"size:64;not null"`
	TableKey           string    `json:"table" gorm:"column:table_key;size:64;uniqueIndex:idx_result_row_adj"`
	RowID              string    `json:"row_id" gorm:"size:128;uniqueIndex:idx_result_row_adj"`
	RowOrdinal         *int64    `json:"row_ordinal,omitempty"`
	Version            uint64    `json:"version" gorm:"not null;default:0"`
	Revision           uint64    `json:"revision" gorm:"not null;default:0;index"`
	AdjustmentsJSON    string    `json:"-" gorm:"type:text;not null;default:'{}'"`
	UpdatedBy          string    `json:"updated_by" gorm:"size:200"`
	UpdatedAt          time.Time `json:"updated_at" gorm:"autoUpdateTime;type:timestamptz"`
}

// ResultRowAdjustmentEvent records an audit trail of row adjustment edits.
type ResultRowAdjustmentEvent struct {
	ID                 string    `json:"id" gorm:"primaryKey;size:36"`
	TaskUUID           string    `json:"task_uuid" gorm:"size:36;index"`
	ExecutionAttemptID string    `json:"execution_attempt_id" gorm:"size:64;index"`
	TableKey           string    `json:"table" gorm:"column:table_key;size:64;index"`
	RowID              string    `json:"row_id" gorm:"size:128;index"`
	BeforeJSON         string    `json:"-" gorm:"type:text;not null;default:'{}'"`
	AfterJSON          string    `json:"-" gorm:"type:text;not null;default:'{}'"`
	Reason             string    `json:"reason" gorm:"size:500"`
	Actor              string    `json:"actor" gorm:"size:200"`
	CreatedAt          time.Time `json:"created_at" gorm:"autoCreateTime;type:timestamptz"`
}

// ResultSavedView stores user/organization filter presets and column configurations per table.
type ResultSavedView struct {
	ID        string    `json:"id" gorm:"primaryKey;size:36"`
	TenantID  string    `json:"-" gorm:"size:160;index;uniqueIndex:idx_saved_view_owner_name"`
	TaskUUID  string    `json:"taskUuid" gorm:"size:36;index;uniqueIndex:idx_saved_view_owner_name"`
	UserID    uint      `json:"userId" gorm:"index;uniqueIndex:idx_saved_view_owner_name"`
	TableKey  string    `json:"table" gorm:"column:table_key;size:64;uniqueIndex:idx_saved_view_owner_name"`
	Name      string    `json:"name" gorm:"size:100;uniqueIndex:idx_saved_view_owner_name"`
	Scope     string    `json:"scope" gorm:"size:20;default:'personal'"`
	Version   uint64    `json:"version" gorm:"not null;default:1"`
	StateJSON string    `json:"stateJson" gorm:"type:text;not null;default:'{}'"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"autoUpdateTime;type:timestamptz"`
}

// AssessmentDraft is separate from reviewed adjustments and report data.
type AssessmentDraft struct {
	ID                 string `gorm:"primaryKey;size:64"`
	TaskUUID           string `gorm:"index;size:36"`
	ExecutionAttemptID string
	TableKey           string
	RowID              string
	RequestedBy        string
	ResultJSON         string
	CreatedAt          time.Time
}
