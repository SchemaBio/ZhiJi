// Package somatic implements the Octopus pkg/app.Plugin for ZhiJi somatic oncology analysis.
package somatic

import (
	"strings"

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
	"cnv-exon":     true,
	"cnv-chrom":    true,
	"fusion":       true,
	"chemotherapy": true,
	"hotspot":      true,
	"biomarkers":   true,
	"neoantigen":   true,
	"germline":     true,
	"qc":           true,
}

var somaticNumericFields = map[string]bool{
	// SNV/InDel somatic quality & depth metrics
	"tlod":                  true,
	"nlod":                  true,
	"nalod":                 true,
	"popaf":                 true,
	"ecnth":                 true,
	"tumor_af":              true,
	"tumor_vaf":             true,
	"tumor_alt_ad":          true,
	"tumor_ref_ad":          true,
	"tumor_dp":              true,
	"tumor_f1r2_alt":        true,
	"tumor_f2r1_alt":        true,
	"normal_af":             true,
	"normal_vaf":            true,
	"normal_alt_ad":         true,
	"normal_ref_ad":         true,
	"normal_dp":             true,
	"normal_artifact_ratio": true,
	"strand_bias_p":         true,
	"gnomad_af":             true,
	"gnomad_af_eas":         true,
	"alphamissense_am":      true,
	"rna_vaf":               true,
	"rna_depth":             true,
	// CNV gene / exon / segment metrics
	"log_ratio":          true,
	"log2_ratio":         true,
	"log2_mean":          true,
	"delta_vs_gene_log2": true,
	"cn_exact":           true,
	"expected_cn":        true,
	"z_score":            true,
	"affected_exons":     true,
	"total_exons":        true,
	"affected_fraction":  true,
	"mean_depth":         true,
	"weight_sum":         true,
	"weight":             true,
	"probes":             true,
	"copies":             true,
	"minor_copies":       true,
	"major_copies":       true,
	"purity":             true,
	"ploidy":             true,
	// SV / Fusion metrics
	"af":             true,
	"uniq_frag":      true,
	"dp":             true,
	"sr":             true,
	"pe":             true,
	"sc":             true,
	"dup_frag":       true,
	"ambig_frag":     true,
	"mean_mapq":      true,
	"depth_a":        true,
	"depth_b":        true,
	"span_bp":        true,
	"pos_a":          true,
	"pos_b":          true,
	"split_reads":    true,
	"spanning_pairs": true,
	// Biomarkers / PGx / Neoantigen
	"tmb":              true,
	"msi_score":        true,
	"activity_score":   true,
	"binding_affinity": true,
	"rank":             true,
}

// SomaticProfile extends Octopus DefaultProfile with case-insensitive somatic numeric detection.
type SomaticProfile struct {
	resultengine.DefaultProfile
}

func (p SomaticProfile) IsNumeric(name string) bool {
	if somaticNumericFields[strings.ToLower(strings.TrimSpace(name))] {
		return true
	}
	return p.DefaultProfile.IsNumeric(name)
}

func (p SomaticProfile) FieldType(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "reviewed", "focused", "pinned", "pon", "str", "is_hotspot", "is_multiallelic", "is_primary_alt", "is_primary_chrom", "is_antitarget", "is_reciprocal", "is_igh_rearrangement", "imprecise":
		return "boolean"
	}
	if p.IsNumeric(name) {
		return "number"
	}
	return "text"
}

// NewResultProfile constructs the somatic DomainProfile for Octopus resultengine.
func NewResultProfile() resultengine.DomainProfile {
	return SomaticProfile{
		DefaultProfile: resultengine.DefaultProfile{
			AllowedTables: AllowedTables,
			ExtraOverlayFields: []string{
				"reviewed",
				"focused",
				"pinned",
				"tier",
				"interpretation",
			},
			ExtraNumericFields: somaticNumericFields,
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
