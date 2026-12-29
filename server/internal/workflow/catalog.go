// Package workflow defines the ZhiJi somatic workflow and pipeline catalog
// aligned with SchemaBio/schema-somatic and web/src/lib/oncology-pipelines.ts.
package workflow

import (
	"fmt"
	"strings"
)

// Entry describes one somatic workflow template exposed by /api/v1/templates
// and /api/v1/pipelines.
type Entry struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	BasePipelineID    string   `json:"base_pipeline_id"`
	BaseType          string   `json:"base_type"`
	Template          string   `json:"template"`
	Workflow          string   `json:"workflow"`
	WDLFile           string   `json:"wdl_file"`
	ReferenceGenome   string   `json:"reference_genome"`
	IsBuiltin         bool     `json:"is_builtin"`
	Status            string   `json:"status"`
	Version           string   `json:"version,omitempty"`
	ResourceError     string   `json:"resource_error,omitempty"`
	ResourceAvailable bool     `json:"resource_available"`
	Planned           bool     `json:"planned"`
	Description       string   `json:"description"`
	Capabilities      []string `json:"result_capabilities"`
	InputFields       []string `json:"input_fields"`
}

var catalog = []Entry{
	{
		ID:                "builtin-tumor-paired-hg19",
		Name:              "Tumor-Normal Paired (hg19)",
		BasePipelineID:    "builtin-tumor-paired-hg19",
		BaseType:          "tumor_paired",
		Template:          "tumor_paired",
		Workflow:          "PairCancer",
		WDLFile:           "main_pair.wdl",
		ReferenceGenome:   "hg19",
		IsBuiltin:         true,
		Status:            "active",
		ResourceAvailable: true,
		Planned:           false,
		Description:       "Matched tumor-normal somatic DNA workflow (SNV/InDel, Gene/Exon/Segment CNV, DNA SV/Fusion, MSI, chemotherapy PGx).",
		Capabilities:      []string{"snv-indel", "cnv-gene", "cnv-exon", "cnv-chrom", "fusion", "chemotherapy", "hotspot", "biomarkers", "germline", "qc"},
		InputFields:       []string{"prefix", "read_1", "read_2", "normal", "normal_1", "normal_2", "bed", "msi_list"},
	},
	{
		ID:                "builtin-tumor-paired-hg38",
		Name:              "Tumor-Normal Paired (hg38)",
		BasePipelineID:    "builtin-tumor-paired-hg38",
		BaseType:          "tumor_paired",
		Template:          "tumor_paired",
		Workflow:          "PairCancer",
		WDLFile:           "main_pair.wdl",
		ReferenceGenome:   "hg38",
		IsBuiltin:         true,
		Status:            "active",
		ResourceAvailable: true,
		Planned:           false,
		Description:       "Matched tumor-normal somatic DNA workflow (SNV/InDel, Gene/Exon/Segment CNV, DNA SV/Fusion, MSI, chemotherapy PGx).",
		Capabilities:      []string{"snv-indel", "cnv-gene", "cnv-exon", "cnv-chrom", "fusion", "chemotherapy", "hotspot", "biomarkers", "germline", "qc"},
		InputFields:       []string{"prefix", "read_1", "read_2", "normal", "normal_1", "normal_2", "bed", "msi_list"},
	},
	{
		ID:                "builtin-tumor-single-hg19",
		Name:              "Tumor-Only (hg19)",
		BasePipelineID:    "builtin-tumor-single-hg19",
		BaseType:          "tumor_single",
		Template:          "tumor_single",
		Workflow:          "TumorOnlyCancer",
		WDLFile:           "main_tumor_only.wdl",
		ReferenceGenome:   "hg19",
		IsBuiltin:         true,
		Status:            "active",
		ResourceAvailable: true,
		Planned:           false,
		Description:       "Tumor-only somatic DNA workflow (SNV/InDel, Gene/Exon/Segment CNV, DNA SV/Fusion, MSI, chemotherapy PGx).",
		Capabilities:      []string{"snv-indel", "cnv-gene", "cnv-exon", "cnv-chrom", "fusion", "chemotherapy", "hotspot", "biomarkers", "qc"},
		InputFields:       []string{"prefix", "read_1", "read_2", "bed", "cnvkit_reference", "msi_list", "msi_baseline"},
	},
	{
		ID:                "builtin-tumor-single-hg38",
		Name:              "Tumor-Only (hg38)",
		BasePipelineID:    "builtin-tumor-single-hg38",
		BaseType:          "tumor_single",
		Template:          "tumor_single",
		Workflow:          "TumorOnlyCancer",
		WDLFile:           "main_tumor_only.wdl",
		ReferenceGenome:   "hg38",
		IsBuiltin:         true,
		Status:            "active",
		ResourceAvailable: true,
		Planned:           false,
		Description:       "Tumor-only somatic DNA workflow (SNV/InDel, Gene/Exon/Segment CNV, DNA SV/Fusion, MSI, chemotherapy PGx).",
		Capabilities:      []string{"snv-indel", "cnv-gene", "cnv-exon", "cnv-chrom", "fusion", "chemotherapy", "hotspot", "biomarkers", "qc"},
		InputFields:       []string{"prefix", "read_1", "read_2", "bed", "cnvkit_reference", "msi_list", "msi_baseline"},
	},
	{
		ID:                "builtin-rna-fusion-hg19",
		Name:              "RNA Fusion (hg19)",
		BasePipelineID:    "builtin-rna-fusion-hg19",
		BaseType:          "rna_fusion",
		Template:          "rna_fusion",
		Workflow:          "RnaFusion",
		WDLFile:           "rna_fusion.wdl",
		ReferenceGenome:   "hg19",
		IsBuiltin:         true,
		Status:            "inactive",
		ResourceAvailable: false,
		Planned:           true,
		Description:       "RNA-seq gene fusion workflow powered by fastp, STAR, and STAR-Fusion.",
		Capabilities:      []string{"fusion", "qc"},
		InputFields:       []string{"prefix", "read_1", "read_2", "genome_lib_dir", "arriba_blacklist"},
	},
	{
		ID:                "builtin-rna-fusion-hg38",
		Name:              "RNA Fusion (hg38)",
		BasePipelineID:    "builtin-rna-fusion-hg38",
		BaseType:          "rna_fusion",
		Template:          "rna_fusion",
		Workflow:          "RnaFusion",
		WDLFile:           "rna_fusion.wdl",
		ReferenceGenome:   "hg38",
		IsBuiltin:         true,
		Status:            "inactive",
		ResourceAvailable: false,
		Planned:           true,
		Description:       "RNA-seq gene fusion workflow powered by fastp, STAR, and STAR-Fusion.",
		Capabilities:      []string{"fusion", "qc"},
		InputFields:       []string{"prefix", "read_1", "read_2", "genome_lib_dir", "arriba_blacklist"},
	},
	{
		ID:                "builtin-vcf2anno-hg19",
		Name:              "VCF Annotation (hg19)",
		BasePipelineID:    "builtin-vcf2anno-hg19",
		BaseType:          "vcf_annotation",
		Template:          "vcf2anno",
		Workflow:          "VCF2Anno",
		WDLFile:           "vcf2anno.wdl",
		ReferenceGenome:   "hg19",
		IsBuiltin:         true,
		Status:            "active",
		ResourceAvailable: true,
		Planned:           false,
		Description:       "VCF-based somatic SNP/InDel annotation workflow.",
		Capabilities:      []string{"snv-indel"},
		InputFields:       []string{"prefix", "vcf"},
	},
	{
		ID:                "builtin-vcf2anno-hg38",
		Name:              "VCF Annotation (hg38)",
		BasePipelineID:    "builtin-vcf2anno-hg38",
		BaseType:          "vcf_annotation",
		Template:          "vcf2anno",
		Workflow:          "VCF2Anno",
		WDLFile:           "vcf2anno.wdl",
		ReferenceGenome:   "hg38",
		IsBuiltin:         true,
		Status:            "active",
		ResourceAvailable: true,
		Planned:           false,
		Description:       "VCF-based somatic SNP/InDel annotation workflow.",
		Capabilities:      []string{"snv-indel"},
		InputFields:       []string{"prefix", "vcf"},
	},
}

// List returns a deep copy of the somatic pipeline catalog.
func List() []Entry {
	out := make([]Entry, len(catalog))
	for i, e := range catalog {
		e.Capabilities = append([]string{}, e.Capabilities...)
		e.InputFields = append([]string{}, e.InputFields...)
		out[i] = e
	}
	return out
}

// Lookup finds a workflow entry by pipeline ID or template name.
func Lookup(nameOrID string) (Entry, bool) {
	needle := strings.TrimSpace(strings.ToLower(nameOrID))
	for _, e := range catalog {
		if strings.ToLower(e.ID) == needle || strings.ToLower(e.Template) == needle {
			e.Capabilities = append([]string{}, e.Capabilities...)
			e.InputFields = append([]string{}, e.InputFields...)
			return e, true
		}
	}
	return Entry{}, false
}

// ValidateTemplate ensures a task template belongs to the somatic catalog.
// Germline-only templates (e.g. single, trio, baseline_fix) are rejected.
func ValidateTemplate(template string) error {
	if _, ok := Lookup(template); !ok {
		return fmt.Errorf("unsupported somatic template: %q", template)
	}
	return nil
}

// ResultCapabilities returns the expected result tabs for a somatic template.
func ResultCapabilities(template string) []string {
	if entry, ok := Lookup(template); ok {
		return entry.Capabilities
	}
	return []string{}
}
