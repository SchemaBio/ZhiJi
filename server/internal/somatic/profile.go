// Package somatic implements the Octopus pkg/app.Plugin for ZhiJi somatic oncology analysis.
package somatic

import (
	"github.com/SchemaBio/Octopus/pkg/resultengine"
	"github.com/SchemaBio/Octopus/pkg/taskengine"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
)

// AllowedTables defines the somatic Parquet result tables served through Octopus resultengine.
// "germline" is included solely for matched-normal germline finding review in paired tumor-normal tasks.
var AllowedTables = map[string]bool{
	"snv-indel":    true,
	"cnv-gene":     true,
	"cnv-chrom":    true,
	"fusion":       true,
	"chemotherapy": true,
	"hotspot":      true,
	"biomarkers":   true,
	"neoantigen":   true,
	"germline":     true,
	"qc":           true,
}

// NewResultProfile constructs the somatic DomainProfile for Octopus resultengine.
func NewResultProfile() resultengine.DomainProfile {
	return resultengine.DefaultProfile{
		AllowedTables: AllowedTables,
		ExtraOverlayFields: []string{
			"reviewed",
			"focused",
			"pinned",
			"tier",
			"interpretation",
		},
		ExtraNumericFields: map[string]bool{
			"tumor_vaf":        true,
			"normal_vaf":       true,
			"rna_vaf":          true,
			"rna_depth":        true,
			"log_ratio":        true,
			"copies":           true,
			"minor_copies":     true,
			"major_copies":     true,
			"purity":           true,
			"ploidy":           true,
			"tmb":              true,
			"msi_score":        true,
			"split_reads":      true,
			"spanning_pairs":   true,
			"activity_score":   true,
			"binding_affinity": true,
			"rank":             true,
		},
	}
}

// TaskHooks wires somatic template validation and capabilities into Octopus taskengine.
type TaskHooks struct {
	taskengine.BaseHooks
}

func (TaskHooks) Product() string { return model.SomaticProduct }

func (TaskHooks) ValidateTemplate(template string) error {
	return workflow.ValidateTemplate(template)
}

func (TaskHooks) ResultCapabilities(template string) []string {
	return workflow.ResultCapabilities(template)
}
