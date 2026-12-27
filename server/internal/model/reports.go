package model

import "time"

const ReportContract = "report-snapshot-v2"

type ReportTemplate struct {
	ID          string    `gorm:"primaryKey;size:36" json:"id"`
	Owner       uint      `gorm:"index" json:"-"`
	Org         string    `gorm:"index" json:"-"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Endpoint    string    `json:"apiEndpoint"`
	Credential  []byte    `json:"-"`
	Revision    uint      `json:"revision"`
	Active      bool      `json:"isActive"`
	Contract    string    `json:"contractVersion"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Report struct {
	ID               string    `gorm:"primaryKey;size:36" json:"id"`
	TaskUUID         string    `gorm:"index;uniqueIndex:report_request" json:"taskId"`
	Attempt          string    `gorm:"index;uniqueIndex:report_request" json:"attemptId"`
	RequestID        string    `gorm:"uniqueIndex:report_request" json:"-"`
	CreatedBy        uint      `gorm:"uniqueIndex:report_request" json:"createdBy"`
	TemplateID       string    `json:"templateId"`
	TemplateRevision uint      `json:"revision"`
	Contract         string    `json:"contractVersion"`
	SnapshotHash     string    `json:"-"`
	FileName         string    `json:"fileName"`
	ContentType      string    `json:"-"`
	Body             []byte    `json:"-"`
	State            string    `json:"state"`
	Status           string    `json:"status"`
	ErrorCode        string    `json:"errorCode"`
	ReviewedBy       uint      `json:"reviewedBy,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}
