package service

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/resultengine"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/google/uuid"
	"github.com/parquet-go/parquet-go"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SummaryManifest mirrors PairPipelineSummary and TumorOnlyPipelineSummary from schema-somatic
// plus optional SubOther2 extensions.
type SummaryManifest struct {
	Prefix              string `json:"prefix"`
	Normal              string `json:"normal,omitempty"`
	Status              string `json:"status"`
	Pipeline            string `json:"pipeline"`
	Version             string `json:"version"`
	Assembly            string `json:"assembly,omitempty"`
	TumorBAM            string `json:"tumor_bam,omitempty"`
	TumorBAI            string `json:"tumor_bai,omitempty"`
	NormalBAM           string `json:"normal_bam,omitempty"`
	NormalBAI           string `json:"normal_bai,omitempty"`
	BED                 string `json:"bed,omitempty"`
	TumorQC             string `json:"tumor_qc,omitempty"`
	NormalQC            string `json:"normal_qc,omitempty"`
	TumorFingerprint    string `json:"tumor_fingerprint,omitempty"`
	NormalFingerprint   string `json:"normal_fingerprint,omitempty"`
	PairConcordance     string `json:"pair_concordance,omitempty"`
	ContaminationReport string `json:"contamination_report,omitempty"`
	MSIReport           string `json:"msi_report,omitempty"`
	SNVVCF              string `json:"snv_vcf,omitempty"`
	SNVVCFIdx           string `json:"snv_vcf_idx,omitempty"`
	SNVAnnotated        string `json:"snv_annotated,omitempty"`
	SVVCF               string `json:"sv_vcf,omitempty"`
	SVVCFIdx            string `json:"sv_vcf_idx,omitempty"`
	SVAnnotated         string `json:"sv_annotated,omitempty"`
	SVReport            string `json:"sv_report,omitempty"`
	CNVRaw              string `json:"cnv_raw,omitempty"`
	CNVSegmentCalls     string `json:"cnv_segment_calls,omitempty"`
	CNVSegment          string `json:"cnv_segment,omitempty"`
	CNVBin              string `json:"cnv_bin,omitempty"`
	CNVGene             string `json:"cnv_gene,omitempty"`
	CNVExon             string `json:"cnv_exon,omitempty"`
	CNVGeneAll          string `json:"cnv_gene_all,omitempty"`
	CNVExonAll          string `json:"cnv_exon_all,omitempty"`
	ChemotherapyReport  string `json:"chemotherapy_report,omitempty"`
	// Optional SubOther2 extensions
	ArmCNV       string `json:"arm_cnv,omitempty"`
	LOH          string `json:"loh,omitempty"`
	HRDJSON      string `json:"hrd_json,omitempty"`
	HLAJSON      string `json:"hla_json,omitempty"`
	LymphgenJSON string `json:"lymphgen_json,omitempty"`
}

// SNVParquetRow is the canonical unfiltered SNV/InDel Parquet schema.
type SNVParquetRow struct {
	ID                  string   `parquet:"id"`
	Chromosome          string   `parquet:"Chromosome"`
	Position            int64    `parquet:"Position"`
	Ref                 string   `parquet:"Ref"`
	Alt                 string   `parquet:"Alt"`
	Type                string   `parquet:"Type"`
	IsMultiallelic      bool     `parquet:"is_multiallelic"`
	IsPrimaryAlt        bool     `parquet:"is_primary_alt"`
	Filter              string   `parquet:"Filter"`
	TLOD                *float64 `parquet:"TLOD,optional"`
	NLOD                *float64 `parquet:"NLOD,optional"`
	NALOD               *float64 `parquet:"NALOD,optional"`
	POPAF               *float64 `parquet:"POPAF,optional"`
	ECNTH               *int32   `parquet:"ECNTH,optional"`
	PON                 bool     `parquet:"PON"`
	STR                 bool     `parquet:"STR"`
	RU                  string   `parquet:"RU"`
	RPA                 string   `parquet:"RPA"`
	IsHotspot           bool     `parquet:"is_hotspot"`
	TumorAF             *float64 `parquet:"Tumor_AF,optional"`
	TumorAltAD          int32    `parquet:"Tumor_Alt_AD"`
	TumorRefAD          int32    `parquet:"Tumor_Ref_AD"`
	TumorDP             int32    `parquet:"Tumor_DP"`
	TumorF1R2Alt        int32    `parquet:"Tumor_F1R2_Alt"`
	TumorF2R1Alt        int32    `parquet:"Tumor_F2R1_Alt"`
	NormalAF            *float64 `parquet:"Normal_AF,optional"`
	NormalAltAD         *int32   `parquet:"Normal_Alt_AD,optional"`
	NormalRefAD         *int32   `parquet:"Normal_Ref_AD,optional"`
	NormalDP            *int32   `parquet:"Normal_DP,optional"`
	NormalArtifactRatio *float64 `parquet:"Normal_Artifact_Ratio,optional"`
	StrandBiasP         *float64 `parquet:"Strand_Bias_P,optional"`
	Gene                string   `parquet:"Gene"`
	Transcript          string   `parquet:"Transcript"`
	Exon                string   `parquet:"Exon"`
	Intron              string   `parquet:"Intron"`
	HGVSc               string   `parquet:"HGVS_c"`
	HGVSp               string   `parquet:"HGVS_p"`
	Consequence         string   `parquet:"Consequence"`
	Impact              string   `parquet:"Impact"`
	Cytoband            string   `parquet:"Cytoband"`
	ClinVarSig          string   `parquet:"ClinVar_Sig"`
	ClinVarRevStat      string   `parquet:"ClinVar_RevStat"`
	ClinVarDN           string   `parquet:"ClinVar_DN"`
	GnomADAF            *float64 `parquet:"GnomAD_AF,optional"`
	GnomADAFEAS         *float64 `parquet:"GnomAD_AF_EAS,optional"`
	AlphaMissenseAM     *float64 `parquet:"AlphaMissense_AM,optional"`
	AlphaMissenseAMC    string   `parquet:"AlphaMissense_AMC"`
	ExistingVariation   string   `parquet:"Existing_Variation"`
	Domains             string   `parquet:"Domains"`
	// Compatibility columns for shared SNV table infrastructure
	VAF      *float64 `parquet:"VAF,optional"`
	Depth    int32    `parquet:"Depth"`
	Genotype string   `parquet:"Genotype"`
	Zygosity string   `parquet:"Zygosity"`
	AD       string   `parquet:"AD"`
}

// FusionParquetRow is the canonical unfiltered DNA SV / Fusion Parquet schema.
type FusionParquetRow struct {
	ID                string   `parquet:"id"`
	SVClass           string   `parquet:"SV_Class"`
	EventType         string   `parquet:"Event_Type"`
	Filter            string   `parquet:"Filter"`
	FusionName        string   `parquet:"Fusion_Name"`
	OrientationStatus string   `parquet:"Orientation_Status"`
	ReadingFrame      string   `parquet:"Reading_Frame"`
	FrameDetail       string   `parquet:"Frame_Detail"`
	IsReciprocal      bool     `parquet:"Is_Reciprocal"`
	ReciprocalEventID string   `parquet:"Reciprocal_Event_Id"`
	IsIGHRearrangement bool    `parquet:"Is_IGH_Rearrangement"`
	IGHMechanism      string   `parquet:"IGH_Mechanism"`
	IGHRegion         string   `parquet:"IGH_Region"`
	SpanBP            *int64   `parquet:"Span_BP,optional"`
	AF                *float64 `parquet:"AF,optional"`
	UniqFrag          int32    `parquet:"Uniq_Frag"`
	DP                int32    `parquet:"DP"`
	SR                int32    `parquet:"SR"`
	PE                int32    `parquet:"PE"`
	SC                int32    `parquet:"SC"`
	DupFrag           int32    `parquet:"Dup_Frag"`
	AmbigFrag         int32    `parquet:"Ambig_Frag"`
	MeanMAPQ          *float64 `parquet:"Mean_MAPQ,optional"`
	DepthA            int32    `parquet:"Depth_A"`
	DepthB            int32    `parquet:"Depth_B"`
	Imprecise         bool     `parquet:"Imprecise"`
	Methods           string   `parquet:"Methods"`
	TechFlags         string   `parquet:"Tech_Flags"`
	ChromA            string   `parquet:"Chrom_A"`
	PosA              int64    `parquet:"Pos_A"`
	CytobandA         string   `parquet:"Cytoband_A"`
	GeneA             string   `parquet:"Gene_A"`
	TranscriptA       string   `parquet:"Transcript_A"`
	ExonA             string   `parquet:"Exon_A"`
	IntronA           string   `parquet:"Intron_A"`
	ConsequenceA      string   `parquet:"Consequence_A"`
	ImpactA           string   `parquet:"Impact_A"`
	DomainsA          string   `parquet:"Domains_A"`
	StrandA           string   `parquet:"Strand_A"`
	RoleA             string   `parquet:"Role_A"`
	ChromB            string   `parquet:"Chrom_B"`
	PosB              int64    `parquet:"Pos_B"`
	CytobandB         string   `parquet:"Cytoband_B"`
	GeneB             string   `parquet:"Gene_B"`
	TranscriptB       string   `parquet:"Transcript_B"`
	ExonB             string   `parquet:"Exon_B"`
	IntronB           string   `parquet:"Intron_B"`
	ConsequenceB      string   `parquet:"Consequence_B"`
	ImpactB           string   `parquet:"Impact_B"`
	DomainsB          string   `parquet:"Domains_B"`
	StrandB           string   `parquet:"Strand_B"`
	RoleB             string   `parquet:"Role_B"`
}

// ImportOptions configures a somatic result import run.
type ImportOptions struct {
	Automated      bool `json:"-"`
	TaskUUID       string
	SummaryPath    string
	OutputDir      string
	GencodeBedPath string
	Assembly       string
	AttemptID      string

	tumorID, normalID string
}

// ImportReport summarizes an executed import.
type ImportReport struct {
	TaskUUID    string                      `json:"taskUuid"`
	AttemptID   string                      `json:"attemptId"`
	DataVersion string                      `json:"dataVersion"`
	Mode        string                      `json:"mode"`
	Tables      map[string]ImportedTableSum `json:"tables"`
	ContextPath string                      `json:"contextPath,omitempty"`
}

type ImportedTableSum struct {
	Rows         int64  `json:"rows"`
	FilteredRows int64  `json:"filteredRows"`
	ParquetPath  string `json:"parquetPath,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
}

// ResolveHostPath maps WSL `/mnt/<drive>/...` paths to Windows `<Drive>:\...` when running on Windows.
func ResolveHostPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if runtime.GOOS == "windows" && strings.HasPrefix(p, "/mnt/") && len(p) >= 7 && p[6] == '/' {
		drive := strings.ToUpper(string(p[5]))
		rest := filepath.FromSlash(p[6:])
		return drive + ":" + rest
	}
	return p
}

var ErrImportLocked = errors.New("interpretation locked or execution attempt changed")

// ImportSomaticSummary ingests a schema-somatic summary.json, writes immutable Parquet datasets
// (unfiltered full records + soft tags), builds ResultContext/Biomarkers/Chemotherapy/IGV JSONs,
// and persists metadata in db (if non-nil).
func ImportSomaticSummary(ctx context.Context, db *gorm.DB, opts ImportOptions) (*ImportReport, error) {
	if db == nil {
		return importSummary(ctx, nil, opts)
	}
	var report *ImportReport
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var task coremodel.Task
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("uuid = ?", opts.TaskUUID).First(&task).Error; err != nil {
			return err
		}
		if opts.Automated {
			if task.Origin != runtimeOrigin || task.Status != coremodel.TaskStatusCompleted ||
				task.ResultImportStatus != coremodel.ResultImportStatusRunning || opts.AttemptID == "" {
				return ErrImportLocked
			}
		} else if task.Origin == runtimeOrigin && (task.Status == coremodel.TaskStatusQueued ||
			task.Status == coremodel.TaskStatusWaitingData || task.Status == coremodel.TaskStatusRunning ||
			task.ResultImportStatus == coremodel.ResultImportStatusRunning || task.ExecutionPhase == "terminating") {
			return ErrImportLocked
		}
		if task.InterpretationCompletedAt != nil || (task.ExecutionAttemptID != "" && opts.AttemptID != "" && task.ExecutionAttemptID != opts.AttemptID) {
			return ErrImportLocked
		}
		if opts.AttemptID == "" {
			opts.AttemptID = task.ExecutionAttemptID
		}
		var err error
		report, err = importSummary(ctx, tx, opts)
		return err
	})
	return report, err
}

func importSummary(ctx context.Context, db *gorm.DB, opts ImportOptions) (*ImportReport, error) {
	summaryFile := ResolveHostPath(opts.SummaryPath)
	rawSummary, err := os.ReadFile(summaryFile)
	if err != nil {
		return nil, fmt.Errorf("read summary %s: %w", summaryFile, err)
	}
	var manifest SummaryManifest
	if err := json.Unmarshal(rawSummary, &manifest); err != nil {
		return nil, fmt.Errorf("parse summary json: %w", err)
	}

	taskUUID := strings.TrimSpace(opts.TaskUUID)
	if taskUUID == "" {
		taskUUID = uuid.NewString()
	}
	attemptID := strings.TrimSpace(opts.AttemptID)
	if attemptID == "" {
		attemptID = taskUUID
	}
	dataVersion := fmt.Sprintf("v-%d", time.Now().UTC().UnixNano())

	outDir := opts.OutputDir
	if strings.TrimSpace(outDir) == "" {
		outDir = filepath.Join(os.TempDir(), "zhiji-results", taskUUID, attemptID)
	}
	if err := os.MkdirAll(outDir, 0o750); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	isPaired := strings.TrimSpace(manifest.Normal) != "" || strings.Contains(strings.ToLower(manifest.Pipeline), "pair")
	mode := "tumor_single"
	if isPaired {
		mode = "tumor_paired"
	}

	// Auto-discover optional sibling artifacts from older runs where summary.json didn't expose them yet.
	summaryBaseDir := filepath.Dir(summaryFile)
	discoverRelative(&manifest, summaryBaseDir, opts.GencodeBedPath)

	assembly := firstNonEmptyStr(opts.Assembly, manifest.Assembly, inferAssemblyFromManifest(&manifest), "hg19")
	gencodeBed := ResolveHostPath(opts.GencodeBedPath)
	if gencodeBed == "" {
		gencodeBed = discoverGencodeBed(summaryBaseDir, assembly)
	}

	report := &ImportReport{
		TaskUUID:    taskUUID,
		AttemptID:   attemptID,
		DataVersion: dataVersion,
		Mode:        mode,
		Tables:      make(map[string]ImportedTableSum),
	}

	var datasets []model.ResultDataset
	artifacts := make(map[string]interface{})

	// 1. SNV / InDel (unfiltered full VCF -> snv-indel.parquet + hotspot/germline views)
	var hotspotRows, germlineRows []map[string]interface{}
	if snvPath := ResolveHostPath(firstNonEmptyStr(manifest.SNVAnnotated, manifest.SNVVCF)); snvPath != "" && fileExists(snvPath) {
		pqPath := filepath.Join(outDir, "snv-indel.parquet")
		snvStats, hs, germ, err := importSNVToParquet(snvPath, pqPath, isPaired, manifest.Prefix, manifest.Normal)
		if err != nil {
			return nil, fmt.Errorf("import snv: %w", err)
		}
		hotspotRows = hs
		germlineRows = germ
		ds, err := buildDatasetRecord(taskUUID, attemptID, "snv-indel", dataVersion, pqPath, snvStats.total, snvStats.filtered, snvAliases())
		if err != nil {
			return nil, err
		}
		datasets = append(datasets, ds)
		report.Tables["snv-indel"] = ImportedTableSum{Rows: ds.RowCount, FilteredRows: ds.FilteredRowCount, ParquetPath: pqPath, SHA256: ds.ObjectSHA256}
	}

	// 2. SV / Fusion (unfiltered full TSV -> fusion.parquet)
	if svPath := ResolveHostPath(manifest.SVReport); svPath != "" && fileExists(svPath) {
		pqPath := filepath.Join(outDir, "fusion.parquet")
		total, filtered, err := importSVToParquet(svPath, pqPath)
		if err != nil {
			return nil, fmt.Errorf("import sv: %w", err)
		}
		ds, err := buildDatasetRecord(taskUUID, attemptID, "fusion", dataVersion, pqPath, total, filtered, fusionAliases())
		if err != nil {
			return nil, err
		}
		datasets = append(datasets, ds)
		report.Tables["fusion"] = ImportedTableSum{Rows: ds.RowCount, FilteredRows: ds.FilteredRowCount, ParquetPath: pqPath, SHA256: ds.ObjectSHA256}
	}

	// 3. CNV Gene & CNV Exon (prefer *.cnv.gene.all.tsv / *.cnv.exon.all.tsv, fallback to computing from .cnr)
	var geneRows, exonRows []CNVGeneExonRow
	inferredSex := "unknown"
	geneAllPath := ResolveHostPath(manifest.CNVGeneAll)
	exonAllPath := ResolveHostPath(manifest.CNVExonAll)
	cnrPath := ResolveHostPath(manifest.CNVRaw)

	if geneAllPath != "" && fileExists(geneAllPath) {
		geneRows, err = ReadCNVGeneExonAllTSV(geneAllPath, "gene")
		if err != nil {
			return nil, fmt.Errorf("read cnv_gene_all: %w", err)
		}
		if len(geneRows) > 0 && geneRows[0].SampleSex != "" {
			inferredSex = geneRows[0].SampleSex
		}
	}
	if exonAllPath != "" && fileExists(exonAllPath) {
		exonRows, err = ReadCNVGeneExonAllTSV(exonAllPath, "exon")
		if err != nil {
			return nil, fmt.Errorf("read cnv_exon_all: %w", err)
		}
	}
	if (len(geneRows) == 0 || len(exonRows) == 0) && cnrPath != "" && fileExists(cnrPath) {
		cg, ce, sex, cErr := ComputeCNVGeneExonFromCNR(cnrPath, gencodeBed)
		if cErr == nil {
			if len(geneRows) == 0 {
				geneRows = cg
			}
			if len(exonRows) == 0 {
				exonRows = ce
			}
			if inferredSex == "unknown" && sex != "" {
				inferredSex = sex
			}
		}
	}
	if len(geneRows) == 0 {
		if p := ResolveHostPath(manifest.CNVGene); p != "" && fileExists(p) {
			geneRows, _ = ReadCNVGeneExonAllTSV(p, "gene")
		}
	}
	if len(exonRows) == 0 {
		if p := ResolveHostPath(manifest.CNVExon); p != "" && fileExists(p) {
			exonRows, _ = ReadCNVGeneExonAllTSV(p, "exon")
		}
	}

	if len(geneRows) > 0 {
		pqPath := filepath.Join(outDir, "cnv-gene.parquet")
		filtered, err := writeCNVGeneExonParquet(pqPath, geneRows)
		if err != nil {
			return nil, fmt.Errorf("write cnv-gene.parquet: %w", err)
		}
		ds, err := buildDatasetRecord(taskUUID, attemptID, "cnv-gene", dataVersion, pqPath, int64(len(geneRows)), filtered, cnvGeneExonAliases())
		if err != nil {
			return nil, err
		}
		datasets = append(datasets, ds)
		report.Tables["cnv-gene"] = ImportedTableSum{Rows: ds.RowCount, FilteredRows: ds.FilteredRowCount, ParquetPath: pqPath, SHA256: ds.ObjectSHA256}
	}
	if len(exonRows) > 0 {
		pqPath := filepath.Join(outDir, "cnv-exon.parquet")
		filtered, err := writeCNVGeneExonParquet(pqPath, exonRows)
		if err != nil {
			return nil, fmt.Errorf("write cnv-exon.parquet: %w", err)
		}
		ds, err := buildDatasetRecord(taskUUID, attemptID, "cnv-exon", dataVersion, pqPath, int64(len(exonRows)), filtered, cnvGeneExonAliases())
		if err != nil {
			return nil, err
		}
		datasets = append(datasets, ds)
		report.Tables["cnv-exon"] = ImportedTableSum{Rows: ds.RowCount, FilteredRows: ds.FilteredRowCount, ParquetPath: pqPath, SHA256: ds.ObjectSHA256}
	}

	// 4. CNV Chrom / Segment (.call.cns + optional arm_cnv / loh)
	cnsPath := ResolveHostPath(manifest.CNVSegmentCalls)
	if cnsPath != "" && fileExists(cnsPath) {
		pqPath := filepath.Join(outDir, "cnv-chrom.parquet")
		total, filtered, err := importCNVChromToParquet(cnsPath, ResolveHostPath(manifest.ArmCNV), ResolveHostPath(manifest.LOH), inferredSex, pqPath)
		if err != nil {
			return nil, fmt.Errorf("import cnv-chrom: %w", err)
		}
		ds, err := buildDatasetRecord(taskUUID, attemptID, "cnv-chrom", dataVersion, pqPath, total, filtered, cnvChromAliases())
		if err != nil {
			return nil, err
		}
		datasets = append(datasets, ds)
		report.Tables["cnv-chrom"] = ImportedTableSum{Rows: ds.RowCount, FilteredRows: ds.FilteredRowCount, ParquetPath: pqPath, SHA256: ds.ObjectSHA256}
	}

	// 5. Chemotherapy report JSON
	chemoRows := []map[string]interface{}{}
	if chemoPath := ResolveHostPath(manifest.ChemotherapyReport); chemoPath != "" && fileExists(chemoPath) {
		chemoRows, err = parseChemotherapyTSV(chemoPath, isPaired)
		if err != nil {
			return nil, fmt.Errorf("parse chemotherapy: %w", err)
		}
	}
	artifacts["chemotherapy"] = map[string]interface{}{
		"rows":           chemoRows,
		"attemptId":      attemptID,
		"datasetVersion": dataVersion,
	}

	// 6. Biomarkers JSON (MSI + optional HRD / Lymphgen / HLA)
	biomarkerRows := buildBiomarkerRows(&manifest)
	artifacts["biomarkers"] = map[string]interface{}{
		"rows":           biomarkerRows,
		"attemptId":      attemptID,
		"datasetVersion": dataVersion,
	}

	// 7. Hotspot & Germline oncology table views (derived from SNV)
	artifacts["hotspot"] = map[string]interface{}{
		"rows":           hotspotRows,
		"attemptId":      attemptID,
		"datasetVersion": dataVersion,
	}
	if isPaired {
		artifacts["germline"] = map[string]interface{}{
			"rows":           germlineRows,
			"attemptId":      attemptID,
			"datasetVersion": dataVersion,
		}
	}

	// 8. QC, Concordance, Contamination, Fingerprint & ResultContext
	// Match VCF columns using the workflow names above, but label results with the original sample IDs.
	if opts.tumorID != "" {
		manifest.Prefix = opts.tumorID
	}
	if opts.normalID != "" {
		manifest.Normal = opts.normalID
	}
	qcMembers, pairConc, members := buildQCSummaries(&manifest, isPaired)
	igvMeta := buildIGVSession(&manifest, taskUUID, attemptID, dataVersion, assembly)
	if manifest.SVVCF != "" {
		igvMeta["fusionVCF"] = map[string]string{"filePath": ResolveHostPath(manifest.SVVCF), "indexPath": ResolveHostPath(manifest.SVVCFIdx)}
	}
	artifacts["igv"] = igvMeta

	parquetTables := make([]string, 0, len(datasets))
	typesMap := make(map[string]interface{}, len(datasets))
	oncologySummary := make(map[string]interface{})
	for _, ds := range datasets {
		parquetTables = append(parquetTables, ds.TableKey)
		typesMap[ds.TableKey] = map[string]interface{}{
			"total":         ds.RowCount,
			"filteredTotal": ds.FilteredRowCount,
			"reviewed":      0,
			"focused":       0,
		}
		if ds.TableKey != "snv-indel" {
			oncologySummary[ds.TableKey] = map[string]interface{}{
				"state":         "ready",
				"total":         ds.RowCount,
				"filteredTotal": ds.FilteredRowCount,
			}
		}
	}
	sort.Strings(parquetTables)
	if gene, ok := oncologySummary["cnv-gene"].(map[string]interface{}); ok {
		gene["sampleSex"] = inferredSex
	}

	if len(chemoRows) > 0 {
		oncologySummary["chemotherapy"] = map[string]interface{}{"state": "ready", "total": len(chemoRows)}
	} else {
		oncologySummary["chemotherapy"] = map[string]interface{}{"state": "notRun"}
	}
	if len(biomarkerRows) > 0 {
		oncologySummary["biomarkers"] = map[string]interface{}{"state": "ready", "total": len(biomarkerRows)}
	} else {
		oncologySummary["biomarkers"] = map[string]interface{}{"state": "notRun"}
	}
	oncologySummary["hotspot"] = map[string]interface{}{"state": "ready", "total": len(hotspotRows)}
	if isPaired {
		oncologySummary["germline"] = map[string]interface{}{"state": "ready", "total": len(germlineRows)}
	}

	resultCtx := map[string]interface{}{
		"taskUuid":           taskUUID,
		"executionAttemptId": attemptID,
		"importStatus":       "success",
		"state":              "ready",
		"version":            dataVersion,
		"mode":               mode,
		"reference": map[string]interface{}{
			"declaredId": assembly,
			"available":  true,
		},
		"members":  members,
		"types":    typesMap,
		"qc":       qcMembers,
		"oncology": oncologySummary,
		"permissions": map[string]bool{
			"canReview": true,
			"canFocus":  true,
		},
		"parquet": map[string]interface{}{
			"available":                  len(parquetTables) > 0,
			"tables":                     parquetTables,
			"preparedTables":             parquetTables,
			"manifestVersion":            "somatic-v1",
			"fieldProfileVersion":        resultengine.DefaultFieldProfile,
			"automaticAssessmentProfile": "somatic-none",
		},
	}
	if pairConc != nil {
		resultCtx["qcPairConcordance"] = pairConc
	}
	artifacts["context"] = resultCtx

	// Write JSON artifacts and dataset metadata snapshot alongside Parquet outputs for offline inspection & local preview
	ctxPath := filepath.Join(outDir, "context.json")
	for kind, payload := range artifacts {
		if b, mErr := json.MarshalIndent(payload, "", "  "); mErr == nil {
			_ = os.WriteFile(filepath.Join(outDir, kind+".json"), b, 0o640)
		}
	}
	type datasetSnapshot struct {
		ID                 string              `json:"id"`
		TaskUUID           string              `json:"task_uuid"`
		ExecutionAttemptID string              `json:"execution_attempt_id"`
		TableKey           string              `json:"table_name"`
		DataVersion        string              `json:"data_version"`
		FilePath           string              `json:"file_path"`
		ObjectSHA256       string              `json:"object_sha256"`
		RowCount           int64               `json:"row_count"`
		FilteredRowCount   int64               `json:"filtered_row_count"`
		Columns            []string            `json:"columns"`
		Aliases            map[string][]string `json:"aliases"`
	}
	snaps := make([]datasetSnapshot, 0, len(datasets))
	for _, ds := range datasets {
		var cols []string
		_ = json.Unmarshal([]byte(ds.ColumnsJSON), &cols)
		var aliases map[string][]string
		_ = json.Unmarshal([]byte(ds.AliasesJSON), &aliases)
		if cols == nil {
			cols = []string{}
		}
		if aliases == nil {
			aliases = map[string][]string{}
		}
		snaps = append(snaps, datasetSnapshot{
			ID:                 ds.ID,
			TaskUUID:           ds.TaskUUID,
			ExecutionAttemptID: ds.ExecutionAttemptID,
			TableKey:           ds.TableKey,
			DataVersion:        ds.DataVersion,
			FilePath:           ds.FilePath,
			ObjectSHA256:       ds.ObjectSHA256,
			RowCount:           ds.RowCount,
			FilteredRowCount:   ds.FilteredRowCount,
			Columns:            cols,
			Aliases:            aliases,
		})
	}
	if dsBytes, mErr := json.MarshalIndent(snaps, "", "  "); mErr == nil {
		_ = os.WriteFile(filepath.Join(outDir, "datasets.json"), dsBytes, 0o640)
	}
	report.ContextPath = ctxPath

	// Persist in database if provided
	if db != nil {
		if err := persistImportedResults(ctx, db, taskUUID, attemptID, dataVersion, &manifest, datasets, artifacts); err != nil {
			return nil, fmt.Errorf("persist imported results: %w", err)
		}
	}

	return report, nil
}

func persistImportedResults(
	ctx context.Context,
	db *gorm.DB,
	taskUUID, attemptID, dataVersion string,
	manifest *SummaryManifest,
	datasets []model.ResultDataset,
	artifacts map[string]interface{},
) error {
	now := time.Now().UTC()
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i := range datasets {
			ds := datasets[i]
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "task_uuid"}, {Name: "execution_attempt_id"}, {Name: "table_name"}},
				DoUpdates: clause.AssignmentColumns([]string{"data_version", "file_path", "object_sha256", "row_count", "filtered_row_count", "columns_json", "aliases_json", "updated_at"}),
			}).Create(&ds).Error; err != nil {
				return err
			}
		}
		for kind, payload := range artifacts {
			raw, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			art := model.ResultArtifact{
				ID:                 hashShort(taskUUID + "/" + attemptID + "/" + kind),
				TaskUUID:           taskUUID,
				ExecutionAttemptID: attemptID,
				Kind:               kind,
				DataVersion:        dataVersion,
				PayloadJSON:        string(raw),
				UpdatedAt:          now,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "task_uuid"}, {Name: "execution_attempt_id"}, {Name: "kind"}},
				DoUpdates: clause.AssignmentColumns([]string{"data_version", "payload_json", "updated_at"}),
			}).Create(&art).Error; err != nil {
				return err
			}
		}
		// Update task record status if it exists
		updates := map[string]interface{}{
			"execution_attempt_id": attemptID,
			"result_import_status": coremodel.ResultImportStatusSuccess,
			"result_imported_at":   now,
			"execution_phase":      "terminal",
			"phase_updated_at":     now,
			"result_import_error":  "",
			"status":               coremodel.TaskStatusPendingInterpretation,
			"progress":             100,
			"finished_at":          now,
		}
		if manifest != nil && manifest.Prefix != "" && manifest.Prefix != taskUUID {
			updates["internal_id"] = manifest.Prefix
		}
		return tx.Model(&coremodel.Task{}).Where("id = ? OR uuid = ?", taskUUID, taskUUID).Updates(updates).Error
	})
}

func discoverRelative(m *SummaryManifest, summaryBaseDir, gencodeBed string) {
	// If cnv_segment_calls is empty, look relative to cnv_raw (e.g. ../cnv_segment_calls/*.call.cns)
	if m.CNVSegmentCalls == "" && m.CNVRaw != "" {
		cnr := ResolveHostPath(m.CNVRaw)
		candDir := filepath.Join(filepath.Dir(filepath.Dir(cnr)), "cnv_segment_calls")
		if matches, _ := filepath.Glob(filepath.Join(candDir, "*.call.cns")); len(matches) > 0 {
			m.CNVSegmentCalls = matches[0]
		}
	}
	if m.CNVGeneAll == "" && m.CNVGene != "" {
		cand := strings.TrimSuffix(ResolveHostPath(m.CNVGene), ".tsv") + ".all.tsv"
		if fileExists(cand) {
			m.CNVGeneAll = cand
		}
	}
	if m.CNVExonAll == "" && m.CNVExon != "" {
		cand := strings.TrimSuffix(ResolveHostPath(m.CNVExon), ".tsv") + ".all.tsv"
		if fileExists(cand) {
			m.CNVExonAll = cand
		}
	}
	_ = summaryBaseDir
	_ = gencodeBed
}

func inferAssemblyFromManifest(m *SummaryManifest) string {
	joined := strings.ToLower(m.CNVSegment + " " + m.SNVAnnotated + " " + m.BED)
	if strings.Contains(joined, "hg38") || strings.Contains(joined, "grch38") {
		return "hg38"
	}
	return "hg19"
}

func discoverGencodeBed(summaryBaseDir, assembly string) string {
	targetName := "Gencode.GRCh37.cnvkit.target.bed"
	if strings.EqualFold(assembly, "hg38") || strings.EqualFold(assembly, "grch38") {
		targetName = "Gencode.GRCh38.cnvkit.target.bed"
	}
	// Try walking up up to 3 levels looking for inputs.json with schema_bundle
	dir := summaryBaseDir
	for i := 0; i < 4; i++ {
		inp := filepath.Join(dir, "inputs.json")
		if raw, err := os.ReadFile(inp); err == nil {
			var kv map[string]interface{}
			if json.Unmarshal(raw, &kv) == nil {
				for k, v := range kv {
					if strings.HasSuffix(k, "schema_bundle") {
						if s, ok := v.(string); ok {
							cand := filepath.Join(ResolveHostPath(s), targetName)
							if fileExists(cand) {
								return cand
							}
						}
					}
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// ---------- SNV / InDel VCF Parser & Parquet Writer ----------

type snvImportStats struct {
	total    int64
	filtered int64
}

func importSNVToParquet(vcfPath, outParquet string, isPaired bool, tumorName, normalName string) (snvImportStats, []map[string]interface{}, []map[string]interface{}, error) {
	rc, err := openPossiblyGzipped(vcfPath)
	if err != nil {
		return snvImportStats{}, nil, nil, err
	}
	defer rc.Close()

	outFile, err := os.Create(outParquet)
	if err != nil {
		return snvImportStats{}, nil, nil, err
	}
	defer outFile.Close()

	writer := parquet.NewGenericWriter[SNVParquetRow](outFile, parquet.Compression(&parquet.Snappy))
	var stats snvImportStats
	hotspotRows := make([]map[string]interface{}, 0)
	germlineRows := make([]map[string]interface{}, 0)
	batch := make([]SNVParquetRow, 0, 2048)

	var csqFields []string
	csqIdx := map[string]int{}
	tumorColIdx := 9
	normalColIdx := -1

	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 256*1024), 32*1024*1024)
	rowSeq := int64(0)

	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "##") {
			if strings.HasPrefix(line, "##INFO=<ID=CSQ,") {
				if pos := strings.Index(line, "Format: "); pos >= 0 {
					fmtStr := line[pos+len("Format: "):]
					fmtStr = strings.TrimSuffix(strings.TrimSuffix(fmtStr, ">"), "\"")
					csqFields = strings.Split(fmtStr, "|")
					for i, name := range csqFields {
						csqIdx[strings.TrimSpace(name)] = i
					}
				}
			}
			continue
		}
		if strings.HasPrefix(line, "#CHROM") {
			cols := strings.Split(line, "\t")
			if len(cols) > 9 {
				// Match tumor / normal columns by sample name if possible
				if tumorName != "" {
					for i := 9; i < len(cols); i++ {
						if cols[i] == tumorName {
							tumorColIdx = i
						}
					}
				}
				if len(cols) > 10 {
					for i := 9; i < len(cols); i++ {
						if i == tumorColIdx {
							continue
						}
						if normalName == "" || cols[i] == normalName {
							normalColIdx = i
							break
						}
					}
					if normalColIdx == -1 && tumorColIdx == 9 {
						normalColIdx = 10
					}
				}
			}
			continue
		}
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 10 {
			continue
		}
		chrom := cols[0]
		pos := parseInt64Default(cols[1], 0)
		ref := cols[3]
		altField := cols[4]
		if altField == "" || altField == "." {
			continue
		}
		alts := strings.Split(altField, ",")
		rawFilter := strings.TrimSpace(cols[6])
		if rawFilter == "" || rawFilter == "." {
			rawFilter = "PASS"
		}
		infoMap := parseVCFInfo(cols[7])
		fmtKeys := strings.Split(cols[8], ":")
		tumorFmt := parseVCFSample(fmtKeys, cols[tumorColIdx])
		var normalFmt map[string]string
		if normalColIdx >= 0 && normalColIdx < len(cols) {
			normalFmt = parseVCFSample(fmtKeys, cols[normalColIdx])
		}

		tlods := parseFloatSlice(infoMap["TLOD"])
		nlods := parseFloatSlice(infoMap["NLOD"])
		nalods := parseFloatSlice(infoMap["NALOD"])
		popafs := parseFloatSlice(infoMap["POPAF"])
		ecnths := parseIntSlice(infoMap["ECNTH"])
		_, hasPON := infoMap["PON"]
		_, hasSTR := infoMap["STR"]
		ru := infoMap["RU"]
		rpa := infoMap["RPA"]
		_, hasHS1 := infoMap["HOTSPOT"]
		_, hasHS2 := infoMap["MSKCC_HOTSPOT"]
		// HOTSPOT_ALT is Number=A. Keep missing entries in place and prefer it
		// over legacy site-wide flags, which cannot distinguish sibling ALTs.
		hotspotField, perAltHotspot := infoMap["HOTSPOT_ALT"]
		var hotspotAlts []string
		if perAltHotspot {
			hotspotAlts = strings.Split(hotspotField, ",")
		}

		// Determine primary ALT index (highest TLOD, fallback 0)
		primaryAltIdx := 0
		if len(tlods) > 1 {
			best := math.Inf(-1)
			for i, v := range tlods {
				if v > best {
					best = v
					primaryAltIdx = i
				}
			}
		}

		// Parse VEP CSQ transcripts once per record
		var csqEntries [][]string
		if rawCSQ := infoMap["CSQ"]; rawCSQ != "" && len(csqFields) > 0 {
			for _, entry := range strings.Split(rawCSQ, ",") {
				csqEntries = append(csqEntries, strings.Split(entry, "|"))
			}
		}

		// Check if VEP trimmed the common first base across REF and all ALTs
		allSharePrefix := len(ref) > 0 && allShareFirstBase(ref, alts)

		tumorAD := parseIntSlice(tumorFmt["AD"])
		tumorAFs := parseFloatSlice(tumorFmt["AF"])
		tumorF1R2 := parseIntSlice(tumorFmt["F1R2"])
		tumorF2R1 := parseIntSlice(tumorFmt["F2R1"])
		tumorADF := parseIntSlice(tumorFmt["ADF"])
		tumorADR := parseIntSlice(tumorFmt["ADR"])
		tumorDP := parseIntDefault(tumorFmt["DP"], 0)
		if tumorDP == 0 {
			for _, a := range tumorAD {
				tumorDP += a
			}
		}
		tumorRefAD := 0
		if len(tumorAD) > 0 {
			tumorRefAD = tumorAD[0]
		}
		tumorGT := tumorFmt["GT"]

		var normalAD []int
		var normalAFs []float64
		normalDP := 0
		normalRefAD := 0
		if normalFmt != nil {
			normalAD = parseIntSlice(normalFmt["AD"])
			normalAFs = parseFloatSlice(normalFmt["AF"])
			normalDP = parseIntDefault(normalFmt["DP"], 0)
			if normalDP == 0 {
				for _, a := range normalAD {
					normalDP += a
				}
			}
			if len(normalAD) > 0 {
				normalRefAD = normalAD[0]
			}
		}

		isMulti := len(alts) > 1
		for altIdx, alt := range alts {
			isHotspot := hasHS1 || hasHS2
			if perAltHotspot {
				isHotspot = altIdx < len(hotspotAlts) && hotspotAlts[altIdx] == "1"
			}
			rowSeq++
			rowID := fmt.Sprintf("%s:%d:%s>%s", chrom, pos, ref, alt)

			tAltAD := 0
			if altIdx+1 < len(tumorAD) {
				tAltAD = tumorAD[altIdx+1]
			}
			var tAF *float64
			if altIdx < len(tumorAFs) {
				v := tumorAFs[altIdx]
				tAF = &v
			} else if tumorDP > 0 {
				v := float64(tAltAD) / float64(tumorDP)
				tAF = &v
			}
			tF1R2Alt := 0
			if altIdx+1 < len(tumorF1R2) {
				tF1R2Alt = tumorF1R2[altIdx+1]
			}
			tF2R1Alt := 0
			if altIdx+1 < len(tumorF2R1) {
				tF2R1Alt = tumorF2R1[altIdx+1]
			}

			var sbP *float64
			if len(tumorF1R2) > altIdx+1 && len(tumorF2R1) > altIdx+1 {
				p := fisherExactTwoSided(tumorF1R2[0], tumorF1R2[altIdx+1], tumorF2R1[0], tumorF2R1[altIdx+1])
				sbP = &p
			} else if len(tumorADF) > altIdx+1 && len(tumorADR) > altIdx+1 {
				p := fisherExactTwoSided(tumorADF[0], tumorADF[altIdx+1], tumorADR[0], tumorADR[altIdx+1])
				sbP = &p
			}

			var nAF, nArtRatio *float64
			var nAltADPtr, nRefADPtr, nDPPtr *int32
			if normalFmt != nil {
				nAlt := 0
				if altIdx+1 < len(normalAD) {
					nAlt = normalAD[altIdx+1]
				}
				vAlt, vRef, vDP := int32(nAlt), int32(normalRefAD), int32(normalDP)
				nAltADPtr, nRefADPtr, nDPPtr = &vAlt, &vRef, &vDP
				var nf float64
				if altIdx < len(normalAFs) {
					nf = normalAFs[altIdx]
					nAF = &nf
				} else if normalDP > 0 {
					nf = float64(nAlt) / float64(normalDP)
					nAF = &nf
				}
				if nAF != nil && tAF != nil && *tAF > 0 {
					r := *nAF / *tAF
					nArtRatio = &r
				}
			}

			tlod := optFloatAt(tlods, altIdx)
			nlod := optFloatAt(nlods, altIdx)
			nalod := optFloatAt(nalods, altIdx)
			popaf := optFloatAt(popafs, altIdx)
			ecnth := optInt32At(ecnths, altIdx)

			// For multi-allelic PASS sites, secondary shadow ALTs below TLOD threshold receive weak_evidence soft tag
			effFilter := rawFilter
			if isMulti && rawFilter == "PASS" && tlod != nil && *tlod < 6.3 {
				effFilter = "weak_evidence"
			}

			// Select best matching RefSeq CSQ annotation for this exact ALT allele
			bestCSQ := pickBestCSQ(csqEntries, csqIdx, ref, alt, allSharePrefix)
			csqVal := func(name string) string {
				if bestCSQ == nil {
					return ""
				}
				idx, ok := csqIdx[name]
				if !ok || idx >= len(bestCSQ) {
					return ""
				}
				return strings.TrimSpace(bestCSQ[idx])
			}

			var gnomadAF, gnomadEAS, amScore *float64
			if v, ok := parseOptionalFloat(firstNonEmptyStr(csqVal("GnomAD_AF_joint"), csqVal("MAX_AF"))); ok {
				gnomadAF = &v
			}
			if v, ok := parseOptionalFloat(csqVal("GnomAD_AF_joint_eas")); ok {
				gnomadEAS = &v
			}
			if v, ok := parseOptionalFloat(csqVal("AlphaMissense_AM")); ok {
				amScore = &v
			}

			hgvsc := stripTranscriptPrefix(csqVal("HGVSc"))
			hgvsp := stripTranscriptPrefix(csqVal("HGVSp"))
			gene := csqVal("SYMBOL")
			tx := csqVal("Feature")
			conseq := csqVal("Consequence")
			impact := csqVal("IMPACT")
			clinSig := csqVal("ClinVar_CLNSIG")
			clinRev := csqVal("ClinVar_CLNREVSTAT")
			clinDN := csqVal("ClinVar_CLNDN")

			row := SNVParquetRow{
				ID:                  rowID,
				Chromosome:          chrom,
				Position:            pos,
				Ref:                 ref,
				Alt:                 alt,
				Type:                classifySNVType(ref, alt),
				IsMultiallelic:      isMulti,
				IsPrimaryAlt:        altIdx == primaryAltIdx,
				Filter:              effFilter,
				TLOD:                tlod,
				NLOD:                nlod,
				NALOD:               nalod,
				POPAF:               popaf,
				ECNTH:               ecnth,
				PON:                 hasPON,
				STR:                 hasSTR,
				RU:                  ru,
				RPA:                 rpa,
				IsHotspot:           isHotspot,
				TumorAF:             tAF,
				TumorAltAD:          int32(tAltAD),
				TumorRefAD:          int32(tumorRefAD),
				TumorDP:             int32(tumorDP),
				TumorF1R2Alt:        int32(tF1R2Alt),
				TumorF2R1Alt:        int32(tF2R1Alt),
				NormalAF:            nAF,
				NormalAltAD:         nAltADPtr,
				NormalRefAD:         nRefADPtr,
				NormalDP:            nDPPtr,
				NormalArtifactRatio: nArtRatio,
				StrandBiasP:         sbP,
				Gene:                gene,
				Transcript:          tx,
				Exon:                csqVal("EXON"),
				Intron:              csqVal("INTRON"),
				HGVSc:               hgvsc,
				HGVSp:               hgvsp,
				Consequence:         conseq,
				Impact:              impact,
				Cytoband:            csqVal("cytoBand"),
				ClinVarSig:          clinSig,
				ClinVarRevStat:      clinRev,
				ClinVarDN:           clinDN,
				GnomADAF:            gnomadAF,
				GnomADAFEAS:         gnomadEAS,
				AlphaMissenseAM:     amScore,
				AlphaMissenseAMC:    csqVal("AlphaMissense_AMC"),
				ExistingVariation:   csqVal("Existing_variation"),
				Domains:             csqVal("DOMAINS"),
				VAF:                 tAF,
				Depth:               int32(tumorDP),
				Genotype:            tumorGT,
				Zygosity:            inferZygosity(tumorGT),
				AD:                  fmt.Sprintf("%d,%d", tumorRefAD, tAltAD),
			}

			stats.total++
			if passesStrictDefaultSNV(&row, isPaired) {
				stats.filtered++
			}
			if isHotspot && tAltAD > 0 && (effFilter == "PASS" || (tlod != nil && *tlod >= 6.3)) {
				hotspotRows = append(hotspotRows, buildOncologySNVRow(&row, "hotspot"))
			}
			if isPaired && strings.Contains(effFilter, "germline") && (impact == "HIGH" || strings.Contains(strings.ToLower(clinSig), "pathogenic")) {
				germlineRows = append(germlineRows, buildOncologySNVRow(&row, "germline"))
			}

			batch = append(batch, row)
			if len(batch) >= 2048 {
				if _, err := writer.Write(batch); err != nil {
					return snvImportStats{}, nil, nil, err
				}
				batch = batch[:0]
			}
		}
	}
	if err := sc.Err(); err != nil {
		return snvImportStats{}, nil, nil, err
	}
	if len(batch) > 0 {
		if _, err := writer.Write(batch); err != nil {
			return snvImportStats{}, nil, nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return snvImportStats{}, nil, nil, err
	}
	return stats, hotspotRows, germlineRows, nil
}

// passesStrictDefaultSNV aligns with Section 4.2A default strict somatic metric rules
// (dynamic evaluation on raw metrics + artifact soft tags, recovering Pair sites with NLOD >= 2.2).
func passesStrictDefaultSNV(r *SNVParquetRow, isPaired bool) bool {
	if r.PON {
		return false
	}
	// Exclude technical artifact tags (never hard-exclude 'germline' or 'normal_artifact' in Pair mode
	// when raw metrics NLOD / NALOD / Normal_Artifact_Ratio prove somatic origin).
	for _, tag := range strings.Split(r.Filter, ";") {
		switch strings.TrimSpace(tag) {
		case "panel_of_normals", "strand_bias", "strict_strand", "multiallelic", "clustered_events", "slippage", "weak_evidence":
			return false
		}
	}
	if r.TLOD == nil || *r.TLOD < 6.3 {
		return false
	}
	if r.TumorAF == nil || *r.TumorAF < 0.01 {
		return false
	}
	if r.TumorDP < 20 || r.TumorAltAD < 3 {
		return false
	}
	if isPaired {
		// Pair germline guard: pass if NLOD >= 2.2; otherwise require low population AF (POPAF >= 2.0 and GnomAD_AF <= 0.01) and not tagged germline.
		if r.NLOD == nil || *r.NLOD < 2.2 {
			if strings.Contains(r.Filter, "germline") {
				return false
			}
			if r.POPAF != nil && *r.POPAF < 2.0 {
				return false
			}
			if r.GnomADAF != nil && *r.GnomADAF > 0.01 {
				return false
			}
		}
		// Pair normal artifact guard: NALOD <= 2.3 and (Normal_Alt_AD < 2 or Normal_Artifact_Ratio < 0.20)
		if r.NALOD != nil && *r.NALOD > 2.3 {
			return false
		}
		if r.NormalAltAD != nil && *r.NormalAltAD >= 2 {
			if r.NormalArtifactRatio == nil || *r.NormalArtifactRatio >= 0.20 {
				return false
			}
		}
	} else {
		// Tumor-Only germline guard: require POPAF >= 2.0 and GnomAD_AF <= 0.01 and not tagged germline
		if strings.Contains(r.Filter, "germline") {
			return false
		}
		if r.POPAF != nil && *r.POPAF < 2.0 {
			return false
		}
		if r.GnomADAF != nil && *r.GnomADAF > 0.01 {
			return false
		}
	}
	return true
}

// Keep allele-specific evidence in sync with the Parquet column names used by
// the SNV table. Omit absent optional fields while preserving measured zeros.
func snvAnnotations(row *SNVParquetRow) map[string]string {
	value := reflect.ValueOf(row).Elem()
	annotations := make(map[string]string, value.NumField())
	for i := 0; i < value.NumField(); i++ {
		key, _, _ := strings.Cut(value.Type().Field(i).Tag.Get("parquet"), ",")
		field := reflect.Indirect(value.Field(i))
		if key != "" && field.IsValid() {
			annotations[key] = fmt.Sprint(field.Interface())
		}
	}
	return annotations
}

func buildOncologySNVRow(r *SNVParquetRow, kind string) map[string]interface{} {
	var tVaf, nVaf interface{}
	if r.TumorAF != nil {
		tVaf = *r.TumorAF
	}
	if r.NormalAF != nil {
		nVaf = *r.NormalAF
	}
	var nDP interface{}
	if r.NormalDP != nil {
		nDP = *r.NormalDP
	}
	return map[string]interface{}{
		"id": r.ID,
		"values": map[string]interface{}{
			"gene":           r.Gene,
			"locus":          fmt.Sprintf("%s:%d", r.Chromosome, r.Position),
			"variant":        firstNonEmptyStr(r.HGVSp, r.HGVSc, r.Ref+">"+r.Alt),
			"status":         "oncologyResults.detected",
			"depth":          r.TumorDP,
			"tumorVaf":       tVaf,
			"normalVaf":      nVaf,
			"normalDepth":    nDP,
			"genotype":       r.Genotype,
			"classification": firstNonEmptyStr(r.ClinVarSig, r.Impact),
			"review":         r.Filter,
		},
		"variant": map[string]interface{}{
			"id":                  r.ID,
			"gene":                r.Gene,
			"chromosome":          r.Chromosome,
			"position":            r.Position,
			"ref":                 r.Ref,
			"alt":                 r.Alt,
			"variantType":         r.Type,
			"annotationValues":    snvAnnotations(r),
			"filter":              r.Filter,
			"gnomadAF":            r.GnomADAF,
			"gnomadEasAF":         r.GnomADAFEAS,
			"clinvarRevStat":      r.ClinVarRevStat,
			"clinvarDn":           r.ClinVarDN,
			"alphaMissenseAM":     r.AlphaMissenseAM,
			"alphaMissenseAMC":    r.AlphaMissenseAMC,
			"rsId":                r.ExistingVariation,
			"zygosity":            r.Zygosity,
			"alleleFrequency":     tVaf,
			"depth":               r.TumorDP,
			"transcript":          r.Transcript,
			"hgvsc":               r.HGVSc,
			"hgvsp":               r.HGVSp,
			"consequence":         r.Consequence,
			"clinvarSignificance": r.ClinVarSig,
		},
		"details": map[string]interface{}{
			"filter": r.Filter,
			"impact": r.Impact,
			"kind":   kind,
		},
	}
}

func allShareFirstBase(ref string, alts []string) bool {
	if len(ref) == 0 {
		return false
	}
	first := ref[0]
	for _, a := range alts {
		if len(a) == 0 || a[0] != first {
			return false
		}
	}
	return true
}

func vepAlleleForAlt(ref, alt string, allSharePrefix bool) string {
	if !allSharePrefix {
		return alt
	}
	if len(ref) == 1 && len(alt) == 1 {
		return alt
	}
	if len(alt) <= 1 {
		return "-"
	}
	return alt[1:]
}

func impactRank(impact string) int {
	switch strings.ToUpper(strings.TrimSpace(impact)) {
	case "HIGH":
		return 4
	case "MODERATE":
		return 3
	case "LOW":
		return 2
	case "MODIFIER":
		return 1
	default:
		return 0
	}
}

func isClassicRefSeq(feature string) bool {
	// Classic canonical RefSeq transcripts have 6 digits (NM_004364.5, NM_006060.6),
	// whereas later splice isoforms have 9 digits (NM_001285829.2).
	if !strings.HasPrefix(feature, "NM_") {
		return false
	}
	base := feature[3:]
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	return len(base) <= 6
}

func pickBestCSQ(entries [][]string, idx map[string]int, ref, alt string, allSharePrefix bool) []string {
	if len(entries) == 0 {
		return nil
	}
	expectedAllele := vepAlleleForAlt(ref, alt, allSharePrefix)
	alleleCol, hasAllele := idx["Allele"]
	featCol, hasFeat := idx["Feature"]
	impCol, hasImp := idx["IMPACT"]
	hgvsCol, hasHGVS := idx["HGVSc"]

	var best []string
	bestScore := -1
	for _, fields := range entries {
		if hasAllele && alleleCol < len(fields) {
			a := strings.TrimSpace(fields[alleleCol])
			if a != expectedAllele && a != alt {
				continue
			}
		}
		score := 0
		if hasFeat && featCol < len(fields) {
			f := strings.TrimSpace(fields[featCol])
			if strings.HasPrefix(f, "NM_") {
				score += 100
				if isClassicRefSeq(f) {
					score += 8
				}
			} else if strings.HasPrefix(f, "NR_") {
				score += 50
			} else if strings.HasPrefix(f, "ENST") {
				score += 20
			}
		}
		if hasImp && impCol < len(fields) {
			score += impactRank(fields[impCol]) * 10
		}
		if hasHGVS && hgvsCol < len(fields) && strings.TrimSpace(fields[hgvsCol]) != "" {
			score += 5
		}
		if score > bestScore {
			bestScore = score
			best = fields
		}
	}
	if best == nil && len(entries) > 0 {
		return entries[0]
	}
	return best
}

// ---------- SV / Fusion TSV -> Parquet ----------

func importSVToParquet(tsvPath, outParquet string) (int64, int64, error) {
	f, err := os.Open(tsvPath)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil {
		if err == io.EOF {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	get := func(rec []string, key string) string {
		i, ok := colIdx[key]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}

	outFile, err := os.Create(outParquet)
	if err != nil {
		return 0, 0, err
	}
	defer outFile.Close()
	writer := parquet.NewGenericWriter[FusionParquetRow](outFile, parquet.Compression(&parquet.Snappy))

	var total, filtered int64
	batch := make([]FusionParquetRow, 0, 512)
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, err
		}
		total++
		var spanPtr *int64
		if s := get(rec, "span_bp"); s != "" {
			if v, err := strconv.ParseInt(s, 10, 64); err == nil {
				spanPtr = &v
			}
		}
		var afPtr, mapqPtr *float64
		if v, ok := parseOptionalFloat(get(rec, "af")); ok {
			afPtr = &v
		}
		if v, ok := parseOptionalFloat(get(rec, "mean_mapq")); ok {
			mapqPtr = &v
		}
		flt := get(rec, "filter")
		if flt == "" {
			flt = "PASS"
		}
		row := FusionParquetRow{
			ID:                 firstNonEmptyStr(get(rec, "event_id"), fmt.Sprintf("SV_%d", total)),
			SVClass:            get(rec, "sv_class"),
			EventType:          get(rec, "event_type"),
			Filter:             flt,
			FusionName:         get(rec, "fusion_name"),
			OrientationStatus:  get(rec, "orientation_status"),
			ReadingFrame:       get(rec, "reading_frame"),
			FrameDetail:        get(rec, "frame_detail"),
			IsReciprocal:       strings.EqualFold(get(rec, "is_reciprocal"), "true"),
			ReciprocalEventID:  get(rec, "reciprocal_event_id"),
			IsIGHRearrangement: strings.EqualFold(get(rec, "is_igh_rearrangement"), "true"),
			IGHMechanism:       get(rec, "igh_mechanism"),
			IGHRegion:          get(rec, "igh_region"),
			SpanBP:             spanPtr,
			AF:                 afPtr,
			UniqFrag:           int32(parseIntDefault(get(rec, "uniq_frag"), 0)),
			DP:                 int32(parseIntDefault(get(rec, "dp"), 0)),
			SR:                 int32(parseIntDefault(get(rec, "sr"), 0)),
			PE:                 int32(parseIntDefault(get(rec, "pe"), 0)),
			SC:                 int32(parseIntDefault(get(rec, "sc"), 0)),
			DupFrag:            int32(parseIntDefault(get(rec, "dup_frag"), 0)),
			AmbigFrag:          int32(parseIntDefault(get(rec, "ambig_frag"), 0)),
			MeanMAPQ:           mapqPtr,
			DepthA:             int32(parseIntDefault(get(rec, "depth_a"), 0)),
			DepthB:             int32(parseIntDefault(get(rec, "depth_b"), 0)),
			Imprecise:          strings.EqualFold(get(rec, "imprecise"), "true"),
			Methods:            get(rec, "methods"),
			TechFlags:          get(rec, "tech_flags"),
			ChromA:             get(rec, "chrom_a"),
			PosA:               parseInt64Default(get(rec, "pos_a"), 0),
			CytobandA:          get(rec, "cytoband_a"),
			GeneA:              get(rec, "gene_a"),
			TranscriptA:        get(rec, "transcript_a"),
			ExonA:              get(rec, "exon_a"),
			IntronA:            get(rec, "intron_a"),
			ConsequenceA:       get(rec, "consequence_a"),
			ImpactA:            get(rec, "impact_a"),
			DomainsA:           get(rec, "domains_a"),
			StrandA:            get(rec, "strand_a"),
			RoleA:              get(rec, "role_a"),
			ChromB:             get(rec, "chrom_b"),
			PosB:               parseInt64Default(get(rec, "pos_b"), 0),
			CytobandB:          get(rec, "cytoband_b"),
			GeneB:              get(rec, "gene_b"),
			TranscriptB:        get(rec, "transcript_b"),
			ExonB:              get(rec, "exon_b"),
			IntronB:            get(rec, "intron_b"),
			ConsequenceB:       get(rec, "consequence_b"),
			ImpactB:            get(rec, "impact_b"),
			DomainsB:           get(rec, "domains_b"),
			StrandB:            get(rec, "strand_b"),
			RoleB:              get(rec, "role_b"),
		}
		if row.Filter == "PASS" && !strings.EqualFold(row.EventType, "Deletion") && !strings.EqualFold(row.EventType, "Duplication") {
			filtered++
		}
		batch = append(batch, row)
		if len(batch) >= 512 {
			if _, err := writer.Write(batch); err != nil {
				return 0, 0, err
			}
			batch = batch[:0]
		}
	}
	if len(batch) > 0 {
		if _, err := writer.Write(batch); err != nil {
			return 0, 0, err
		}
	}
	if err := writer.Close(); err != nil {
		return 0, 0, err
	}
	return total, filtered, nil
}

// ---------- CNV Parquet Writers ----------

func writeCNVGeneExonParquet(outParquet string, rows []CNVGeneExonRow) (int64, error) {
	outFile, err := os.Create(outParquet)
	if err != nil {
		return 0, err
	}
	defer outFile.Close()
	writer := parquet.NewGenericWriter[CNVGeneExonRow](outFile, parquet.Compression(&parquet.Snappy))
	var filtered int64
	for _, r := range rows {
		if r.SoftFilter == "PASS" {
			filtered++
		}
	}
	if len(rows) > 0 {
		if _, err := writer.Write(rows); err != nil {
			return 0, err
		}
	}
	if err := writer.Close(); err != nil {
		return 0, err
	}
	return filtered, nil
}

func importCNVChromToParquet(cnsPath, armPath, lohPath, sampleSex, outParquet string) (int64, int64, error) {
	rows := make([]CNVChromRow, 0, 128)
	f, err := os.Open(cnsPath)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil && err != io.EOF {
		return 0, 0, err
	}
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	get := func(rec []string, key string) string {
		i, ok := colIdx[key]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}

	seq := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, err
		}
		seq++
		rawChrom := get(rec, "chromosome")
		chrom, isPrim := normalizePrimaryChrom(rawChrom)
		start := parseInt64Default(get(rec, "start"), 0)
		end := parseInt64Default(get(rec, "end"), 0)
		gene := get(rec, "gene")
		isAnti := strings.EqualFold(gene, "Antitarget")
		l2 := parseFloatDefault(get(rec, "log2"), 0)
		cn := int32(parseIntDefault(get(rec, "cn"), 2))
		depth := parseFloatDefault(get(rec, "depth"), 0)
		probes := int32(parseIntDefault(get(rec, "probes"), 0))
		weight := parseFloatDefault(get(rec, "weight"), 0)

		refCN, expCN := 2.0, 2.0
		if chrom == "Y" {
			refCN, expCN = 1.0, 1.0
		} else if chrom == "X" && sampleSex == "male" {
			refCN, expCN = 2.0, 1.0
		}
		cnExact := roundTo(refCN*math.Pow(2.0, math.Min(l2, 20.0)), 3)
		event := classifyCN(cnExact, expCN, 0.70, 1.35, 2.80, 4.00)
		scale := expCN / 2.0
		var reasons []string
		if !isPrim {
			reasons = append(reasons, "non_primary_chrom")
		}
		if isAnti {
			reasons = append(reasons, "antitarget")
		}
		if probes < 3 {
			reasons = append(reasons, "low_probes")
		}
		if cnExact > 1.2*scale && cnExact < 3.0*scale {
			reasons = append(reasons, "neutral_cn")
		}
		sf := "PASS"
		if len(reasons) > 0 {
			sf = strings.Join(reasons, ";")
		}
		rows = append(rows, CNVChromRow{
			ID:             fmt.Sprintf("seg:%s:%d-%d:%d", chrom, start, end, seq),
			Level:          "SEGMENT",
			Chromosome:     chrom,
			Start:          start,
			End:            end,
			Length:         maxInt64(0, end-start),
			IsPrimaryChrom: isPrim,
			IsAntitarget:   isAnti,
			Log2Ratio:      roundTo(l2, 4),
			CNExact:        cnExact,
			ExpectedCN:     int32(expCN),
			Copies:         cn,
			Probes:         probes,
			Depth:          roundTo(depth, 1),
			Weight:         roundTo(weight, 2),
			Event:          event,
			SoftFilter:     sf,
		})
	}
	_ = armPath
	_ = lohPath

	outFile, err := os.Create(outParquet)
	if err != nil {
		return 0, 0, err
	}
	defer outFile.Close()
	writer := parquet.NewGenericWriter[CNVChromRow](outFile, parquet.Compression(&parquet.Snappy))
	var filtered int64
	for _, row := range rows {
		if row.SoftFilter == "PASS" {
			filtered++
		}
	}
	if len(rows) > 0 {
		if _, err := writer.Write(rows); err != nil {
			return 0, 0, err
		}
	}
	if err := writer.Close(); err != nil {
		return 0, 0, err
	}
	return int64(len(rows)), filtered, nil
}

// ---------- Chemotherapy / Biomarkers / QC / IGV ----------

func parseChemotherapyTSV(path string, isPaired bool) ([]map[string]interface{}, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil {
		if err == io.EOF {
			return nil, nil
		}
		return nil, err
	}
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	get := func(rec []string, key string) string {
		i, ok := colIdx[key]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	rows := make([]map[string]interface{}, 0)
	seq := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		seq++
		gene := get(rec, "gene")
		rsid := get(rec, "rsid")
		rawStatus := strings.ToLower(get(rec, "status"))
		status := "oncologyResults.detected"
		switch rawStatus {
		case "no_coverage", "low_coverage":
			status = "oncologyResults.lowCoverage"
		case "reference":
			status = "chemotherapyCatalog.resultProvided"
		case "carrier", "heterozygous", "homozygous", "detected":
			status = "oncologyResults.detected"
		}
		gt := get(rec, "gt")
		ref := get(rec, "ref")
		alt := get(rec, "alt")
		fwdGT := ""
		if gt == "0/0" && ref != "" {
			fwdGT = ref + "/" + ref
		} else if (gt == "0/1" || gt == "1/0") && ref != "" && alt != "" {
			fwdGT = ref + "/" + alt
		} else if gt == "1/1" && alt != "" {
			fwdGT = alt + "/" + alt
		}
		srcSample := get(rec, "source_sample")
		sampleSourceLabel := "normal"
		if !isPaired || strings.EqualFold(srcSample, "tumor") {
			sampleSourceLabel = "tumor (待胚系确认)"
		}
		toxRaw := get(rec, "toxicity")
		var toxKey interface{}
		if strings.Contains(toxRaw, "升高") || strings.Contains(strings.ToLower(toxRaw), "elevated") {
			toxKey = "chemotherapyCatalog.elevatedRisk"
		} else if strings.Contains(toxRaw, "降低") || strings.Contains(toxRaw, "常规") || strings.Contains(toxRaw, "正常") {
			toxKey = "chemotherapyCatalog.relativeLowerRisk"
		}
		values := map[string]interface{}{
			"gene":         gene,
			"locus":        rsid,
			"genotype":     firstNonEmptyStr(fwdGT, gt),
			"hgvs":         get(rec, "hgvs_c"),
			"drug":         get(rec, "drugs"),
			"guideline":    get(rec, "guideline"),
			"status":       status,
			"sampleSource": sampleSourceLabel,
			"phenotype":    get(rec, "interpretation"),
			"efficacy":     get(rec, "efficacy"),
			"qc":           fmt.Sprintf("%s×", get(rec, "depth")),
		}
		if toxKey != nil {
			values["toxicityRisk"] = toxKey
		}
		rows = append(rows, map[string]interface{}{
			"id":                 fmt.Sprintf("chemo:%s:%s:%d", gene, rsid, seq),
			"values":             values,
			"pgxForwardGenotype": fwdGT,
			"details": map[string]interface{}{
				"assembly":       get(rec, "assembly"),
				"chrom":          get(rec, "chrom"),
				"position":       get(rec, "position"),
				"assaySample":    get(rec, "sample"),
				"depth":          parseIntDefault(get(rec, "depth"), 0),
				"alleles":        fmt.Sprintf("%s/%s (ref=%s, alt=%s)", ref, alt, get(rec, "ref_reads"), get(rec, "alt_reads")),
				"interpretation": get(rec, "interpretation"),
				"context":        get(rec, "context"),
				"database":       get(rec, "source"),
			},
		})
	}
	return rows, nil
}

func buildBiomarkerRows(m *SummaryManifest) []map[string]interface{} {
	rows := make([]map[string]interface{}, 0, 4)

	// 1. MSI
	if msiPath := ResolveHostPath(m.MSIReport); msiPath != "" && fileExists(msiPath) {
		if raw, err := os.ReadFile(msiPath); err == nil {
			msiRow := parseMSIReport(string(raw))
			rows = append(rows, msiRow)
		}
	} else {
		rows = append(rows, map[string]interface{}{
			"id": "MSI",
			"values": map[string]interface{}{
				"metric":         "MSI",
				"result":         nil,
				"interpretation": "未运行",
				"status":         "oncologyResults.notRun",
				"method":         "MSIsensor-pro",
			},
		})
	}

	// 2. HRD (SubOther2 extension)
	if p := ResolveHostPath(m.HRDJSON); p != "" && fileExists(p) {
		if raw, err := os.ReadFile(p); err == nil {
			var obj map[string]interface{}
			if json.Unmarshal(raw, &obj) == nil {
				rows = append(rows, map[string]interface{}{
					"id": "HRD",
					"values": map[string]interface{}{
						"metric":         "HRD (GIS)",
						"result":         obj["gis"],
						"interpretation": firstNonEmptyStr(fmt.Sprint(obj["status"]), "已评估"),
						"status":         "oncologyResults.ready",
						"method":         "Schema HRD (LOH+LST+TAI)",
					},
					"details": map[string]interface{}{
						"loh":        obj["loh"],
						"detail.LST": obj["lst"],
						"detail.TAI": obj["tai"],
						"confidence": obj["confidence"],
					},
				})
			}
		}
	}

	// 3. DLBCL / LymphgenRS (SubOther2 extension)
	if p := ResolveHostPath(m.LymphgenJSON); p != "" && fileExists(p) {
		if raw, err := os.ReadFile(p); err == nil {
			var obj map[string]interface{}
			if json.Unmarshal(raw, &obj) == nil {
				rows = append(rows, map[string]interface{}{
					"id": "DLBCL",
					"values": map[string]interface{}{
						"metric":         "DLBCL 分子分型",
						"result":         obj["subtype"],
						"interpretation": firstNonEmptyStr(fmt.Sprint(obj["subtype"]), "已评估"),
						"status":         "oncologyResults.ready",
						"method":         "LymphgenRS",
					},
					"details": obj,
				})
			}
		}
	}

	// 4. HLA (SubOther2 extension)
	if p := ResolveHostPath(m.HLAJSON); p != "" && fileExists(p) {
		if raw, err := os.ReadFile(p); err == nil {
			var obj map[string]interface{}
			if json.Unmarshal(raw, &obj) == nil {
				rows = append(rows, map[string]interface{}{
					"id": "HLA",
					"values": map[string]interface{}{
						"metric":         "HLA-I 分型",
						"result":         obj["summary"],
						"interpretation": "HLA-A/B/C 分型完成",
						"status":         "oncologyResults.ready",
						"method":         "OptiTypeRs",
					},
					"details": obj,
				})
			}
		}
	}

	return rows
}

func parseMSIReport(content string) map[string]interface{} {
	var obj map[string]interface{}
	if json.Unmarshal([]byte(content), &obj) != nil {
		obj = nil
		lines := strings.Split(strings.TrimSpace(content), "\n")
		if len(lines) >= 2 {
			cols := strings.Split(strings.TrimSpace(lines[1]), "\t")
			if len(cols) >= 3 {
				total, e1 := strconv.Atoi(cols[0])
				unstable, e2 := strconv.Atoi(cols[1])
				if e1 == nil && e2 == nil && total > 0 && unstable >= 0 && unstable <= total {
					obj = map[string]interface{}{"total_sites": total, "unstable_sites": unstable, "percent": cols[2]}
				}
			}
		}
	}
	values := map[string]interface{}{"metric": "MSI", "result": nil, "interpretation": "无法解析", "status": "oncologyResults.indeterminate", "method": "MSIsensor-pro"}
	details := map[string]interface{}{"analyzableSites": obj["total_sites"], "unstableSites": obj["unstable_sites"], "usedBaseline": obj["used_baseline"]}
	row := map[string]interface{}{"id": "MSI", "values": values, "details": details}
	// Legacy JSON and TSV reports did not include method thresholds.
	high, low := 20.0, 10.0
	for key, dst := range map[string]*float64{"msi_high_threshold": &high, "msi_low_threshold": &low} {
		if raw, exists := obj[key]; exists {
			n, ok := toFloat(raw)
			if !ok || n < 0 || n > 100 {
				return row
			}
			*dst = n
		}
	}
	if low >= high {
		return row
	}
	details["threshold"] = fmt.Sprintf("≥%g%% MSI-H, ≥%g%% & <%g%% MSI-L", high, low, high)
	var score interface{}
	for _, key := range []string{"msi_score_pct", "percent", "msi_score"} {
		if obj[key] != nil {
			score = obj[key]
			break
		}
	}
	pct, ok := toFloat(score)
	status := strings.TrimSpace(asString(obj["status"]))
	if !ok || !(pct >= 0 && pct <= 100) {
		if status != "" {
			values["interpretation"] = status
		}
		return row
	}
	values["result"] = fmt.Sprintf("%.2f%%", pct)
	total, hasTotal := toFloat(obj["total_sites"])
	minSites, _ := toFloat(obj["min_sites"])
	if status == "" {
		switch {
		case hasTotal && (total <= 0 || total < minSites):
			status = "INSUFFICIENT_SITES"
		case pct >= high:
			status = "MSI-H"
		case pct >= low:
			status = "MSI-L"
		default:
			status = "MSS"
		}
	}
	values["interpretation"] = status
	switch status {
	case "MSI-H", "MSI-L", "MSS":
		values["status"] = "oncologyResults.ready"
	}
	return row
}

func buildQCSummaries(m *SummaryManifest, isPaired bool) ([]map[string]interface{}, map[string]interface{}, []map[string]interface{}) {
	qcList := make([]map[string]interface{}, 0, 2)
	members := make([]map[string]interface{}, 0, 2)

	// Parse contamination report if present
	var contamRate *float64
	contamStatus := ""
	if cp := ResolveHostPath(m.ContaminationReport); cp != "" && fileExists(cp) {
		if raw, err := os.ReadFile(cp); err == nil {
			var cObj map[string]interface{}
			if json.Unmarshal(raw, &cObj) == nil {
				if v, ok := toFloat(cObj["contamination"]); ok {
					contamRate = &v
				} else if v, ok := toFloat(cObj["contamination_rate"]); ok {
					contamRate = &v
				}
				rawStatus := strings.ToLower(asString(cObj["status"]))
				switch {
				case strings.Contains(rawStatus, "pass"):
					contamStatus = "pass"
				case strings.Contains(rawStatus, "warn") || strings.Contains(rawStatus, "high"):
					contamStatus = "warning"
				case rawStatus != "":
					contamStatus = "indeterminate"
				}
			}
		}
	}

	addMember := func(role, name, qcPath, fpPath string, attachContam bool) {
		if name == "" {
			name = role
		}
		members = append(members, map[string]interface{}{
			"id":         name,
			"internalId": name,
			"role":       role,
			"sampleId":   name,
		})
		summary := map[string]interface{}{
			"memberId":   name,
			"memberRole": role,
			"sampleId":   name,
			"sexMethod":  "SRY reads",
			"metrics":    []map[string]interface{}{},
		}
		metrics := make([]map[string]interface{}, 0, 20)
		if p := ResolveHostPath(qcPath); p != "" && fileExists(p) {
			if raw, err := os.ReadFile(p); err == nil {
				var q map[string]interface{}
				if json.Unmarshal(raw, &q) == nil {
					metrics = append(metrics, extractQCMetrics(q)...)
					if cutoff, ok := toFloat(q["sry_cutoff"]); ok {
						summary["sryCutoff"] = int(cutoff)
					}
					if above, ok := q["sry_above_cutoff"].(bool); ok {
						if above {
							summary["predictedGender"] = "male"
						} else {
							summary["predictedGender"] = "female"
						}
					}
					if fp, ok := q["fingerprint"].(map[string]interface{}); ok {
						if h := asString(fp["hash"]); h != "" {
							summary["fingerprintHash"] = h
						}
					}
				}
			}
		}
		if p := ResolveHostPath(fpPath); p != "" && fileExists(p) {
			if raw, err := os.ReadFile(p); err == nil {
				var fp map[string]interface{}
				if json.Unmarshal(raw, &fp) == nil {
					if h := firstNonEmptyStr(asString(fp["hash"]), asString(fp["fingerprint_hash"]), asString(fp["signature"])); h != "" {
						summary["fingerprintHash"] = h
					}
				}
			}
		}
		if attachContam && contamRate != nil {
			metrics = append(metrics, map[string]interface{}{
				"key":    "contaminationRate",
				"value":  *contamRate,
				"unit":   "fraction",
				"source": "EstimateContamination",
			})
			if contamStatus != "" {
				summary["contaminationStatus"] = contamStatus
			}
		}
		summary["metrics"] = metrics
		qcList = append(qcList, summary)
	}

	addMember("tumor", m.Prefix, m.TumorQC, m.TumorFingerprint, true)
	if isPaired {
		addMember("normal", m.Normal, m.NormalQC, m.NormalFingerprint, false)
	}

	var pairConc map[string]interface{}
	if p := ResolveHostPath(m.PairConcordance); p != "" && fileExists(p) {
		if raw, err := os.ReadFile(p); err == nil {
			var pc map[string]interface{}
			if json.Unmarshal(raw, &pc) == nil {
				val, hasVal := toFloat(pc["concordance"])
				if !hasVal {
					val, hasVal = toFloat(pc["concordance_rate"])
				}
				sites, _ := toFloat(pc["sites_compared"])
				if sites == 0 {
					sites, _ = toFloat(pc["informative_sites"])
				}
				rawSt := strings.ToLower(asString(pc["status"]))
				st := "indeterminate"
				if strings.Contains(rawSt, "match") && !strings.Contains(rawSt, "mis") || strings.Contains(rawSt, "pass") {
					st = "match"
				} else if strings.Contains(rawSt, "mis") || strings.Contains(rawSt, "fail") {
					st = "mismatch"
				}
				unit := "fraction"
				if hasVal && val > 1.0 {
					unit = "percent"
				}
				var concObj map[string]interface{}
				if hasVal {
					concObj = map[string]interface{}{"value": val, "unit": unit}
				}
				pairConc = map[string]interface{}{
					"status":        st,
					"concordance":   concObj,
					"sitesCompared": int(sites),
					"method":        "PairConcordance (mpileup SNP)",
				}
			}
		}
	}
	return qcList, pairConc, members
}

func extractQCMetrics(q map[string]interface{}) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, 20)
	seen := make(map[string]bool, 24)
	add := func(key string, v interface{}, unit, source string) {
		if seen[key] {
			return
		}
		if f, ok := toFloat(v); ok {
			seen[key] = true
			out = append(out, map[string]interface{}{"key": key, "value": f, "unit": unit, "source": source})
		}
	}
	if fastp, ok := q["fastp"].(map[string]interface{}); ok {
		if before, ok := fastp["before_filtering"].(map[string]interface{}); ok {
			add("beforeTotalReads", before["total_reads"], "reads", "fastp")
		}
		if after, ok := fastp["after_filtering"].(map[string]interface{}); ok {
			add("totalReads", after["total_reads"], "reads", "fastp")
			add("q30Rate", after["q30_rate"], "fraction", "fastp")
			add("gcContent", after["gc_content"], "fraction", "fastp")
		}
	}
	if xam, ok := q["xamdst"].(map[string]interface{}); ok {
		add("mappedReads", xam["mapped_reads"], "reads", "xamdst")
		add("mappedReadsFraction", xam["mapped_reads_fraction"], "percent", "xamdst")
		add("targetDataFraction", xam["target_data_fraction_all"], "percent", "xamdst")
		add("averageDepth", xam["average_depth"], "×", "xamdst")
		add("dedupDepth", xam["average_depth_rmdup"], "×", "xamdst")
		add("coverageGt02Avg", xam["coverage_gt_0_2_avg"], "percent", "xamdst")
		add("coverageGte30x", xam["coverage_gte_30x"], "percent", "xamdst")
		add("coverageGte100x", xam["coverage_gte_100x"], "percent", "xamdst")
		add("coverageGte200x", xam["coverage_gte_200x"], "percent", "xamdst")
		add("coverageGte500x", xam["coverage_gte_500x"], "percent", "xamdst")
		add("coverageGte1000x", xam["coverage_gte_1000x"], "percent", "xamdst")
		add("coverageGte3000x", xam["coverage_gte_3000x"], "percent", "xamdst")
		add("coverageGte10000x", xam["coverage_gte_10000x"], "percent", "xamdst")
		add("insertSizeMedian", xam["insert_size_median"], "bp", "xamdst")
	}
	// Coverage custom thresholds (200x, 500x, 1000x, 3000x, 10000x)
	if cov, ok := q["coverage"].(map[string]interface{}); ok {
		if tgt, ok := cov["target"].(map[string]interface{}); ok {
			if rmdup, ok := tgt["coverage_rmdup"].(map[string]interface{}); ok {
				if custom, ok := rmdup["custom"].(map[string]interface{}); ok {
					for _, thr := range []string{"200", "500", "1000", "3000", "10000"} {
						if v, ok := custom["gte_"+thr+"x"]; ok {
							add("coverageGte"+thr+"x", v, "percent", "xamdst")
						}
					}
				}
			}
		}
	}
	// Capture HsMetrics
	if capArr, ok := q["capture"].([]interface{}); ok && len(capArr) > 0 {
		if row, ok := capArr[0].(map[string]interface{}); ok {
			add("meanTargetCoverage", row["MEAN_TARGET_COVERAGE"], "×", "HsMetrics")
			add("pctTargetBases30x", row["PCT_TARGET_BASES_30X"], "fraction", "HsMetrics")
		}
	}
	// Duplicate rate from duplicate_metrics text if present
	if dupStr, ok := q["duplicate_metrics"].(string); ok && dupStr != "" {
		if rate, ok := parseDuplicateRate(dupStr); ok {
			add("duplicateRate", rate, "fraction", "markdup")
		}
	}
	add("sryCount", q["sry_reads"], "reads", "sry")
	return out
}

func parseDuplicateRate(text string) (float64, bool) {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.Contains(line, "PERCENT_DUPLICATION") && i+1 < len(lines) {
			hdrs := strings.Split(line, "\t")
			vals := strings.Split(lines[i+1], "\t")
			for j, h := range hdrs {
				if strings.TrimSpace(h) == "PERCENT_DUPLICATION" && j < len(vals) {
					return parseOptionalFloat(vals[j])
				}
			}
		}
	}
	return 0, false
}

func buildIGVSession(m *SummaryManifest, taskUUID, attemptID, dataVersion, assembly string) map[string]interface{} {
	tracks := make([]map[string]interface{}, 0, 4)
	if m.CNVRaw != "" {
		tracks = append(tracks, map[string]any{"id": "tumor-cnr", "name": "CNVkit CNR", "type": "cnv", "format": "cnr", "filePath": ResolveHostPath(m.CNVRaw)})
	}
	if m.TumorBAM != "" {
		tracks = append(tracks, map[string]interface{}{
			"id":         "tumor-bam",
			"name":       firstNonEmptyStr(m.Prefix, "Tumor") + " (Tumor BAM)",
			"type":       "alignment",
			"format":     "bam",
			"memberId":   m.Prefix,
			"memberRole": "tumor",
			"filePath":   ResolveHostPath(m.TumorBAM),
			"indexPath":  ResolveHostPath(m.TumorBAI),
			"hasIndex":   m.TumorBAI != "",
			"available":  fileExists(ResolveHostPath(m.TumorBAM)),
		})
	}
	if m.NormalBAM != "" {
		tracks = append(tracks, map[string]interface{}{
			"id":         "normal-bam",
			"name":       firstNonEmptyStr(m.Normal, "Normal") + " (Normal BAM)",
			"type":       "alignment",
			"format":     "bam",
			"memberId":   m.Normal,
			"memberRole": "normal",
			"filePath":   ResolveHostPath(m.NormalBAM),
			"indexPath":  ResolveHostPath(m.NormalBAI),
			"hasIndex":   m.NormalBAI != "",
			"available":  fileExists(ResolveHostPath(m.NormalBAM)),
		})
	}
	if m.SNVVCF != "" {
		tracks = append(tracks, map[string]interface{}{
			"id":        "snv-vcf",
			"name":      "Somatic SNV/InDel VCF",
			"type":      "variant",
			"format":    "vcf",
			"filePath":  ResolveHostPath(m.SNVVCF),
			"indexPath": ResolveHostPath(m.SNVVCFIdx),
			"hasIndex":  m.SNVVCFIdx != "",
			"available": fileExists(ResolveHostPath(m.SNVVCF)),
		})
	}
	return map[string]interface{}{
		"transport":          "api",
		"taskUuid":           taskUUID,
		"executionAttemptId": attemptID,
		"version":            dataVersion,
		"available":          len(tracks) > 0,
		"reference": map[string]interface{}{
			"id":        assembly,
			"available": true,
		},
		"tracks": tracks,
	}
}

// ---------- Dataset Metadata & Helpers ----------

func buildDatasetRecord(taskUUID, attemptID, tableKey, dataVersion, pqPath string, rowCount, filteredCount int64, aliases map[string][]string) (model.ResultDataset, error) {
	sha, err := sha256File(pqPath)
	if err != nil {
		return model.ResultDataset{}, err
	}
	cols, err := readParquetColumns(pqPath)
	if err != nil {
		return model.ResultDataset{}, err
	}
	colsBytes, _ := json.Marshal(cols)
	aliasBytes, _ := json.Marshal(aliases)
	return model.ResultDataset{
		ID:                 hashShort(taskUUID + "/" + attemptID + "/" + tableKey),
		TaskUUID:           taskUUID,
		ExecutionAttemptID: attemptID,
		TableKey:           tableKey,
		DataVersion:        dataVersion,
		FilePath:           pqPath,
		ObjectSHA256:       sha,
		RowCount:           rowCount,
		FilteredRowCount:   filteredCount,
		ColumnsJSON:        string(colsBytes),
		AliasesJSON:        string(aliasBytes),
	}, nil
}

func readParquetColumns(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	pf, err := parquet.OpenFile(f, stat.Size())
	if err != nil {
		return nil, err
	}
	fields := pf.Schema().Fields()
	cols := make([]string, 0, len(fields))
	for _, field := range fields {
		cols = append(cols, field.Name())
	}
	return cols, nil
}

func snvAliases() map[string][]string {
	return map[string][]string{
		"Chromosome":        {"chromosome"},
		"Position":          {"position"},
		"Ref":               {"ref"},
		"Alt":               {"alt"},
		"Type":              {"variantType"},
		"Gene":              {"gene"},
		"Transcript":        {"transcript"},
		"HGVS_c":            {"hgvsc"},
		"HGVS_p":            {"hgvsp"},
		"Consequence":       {"consequence"},
		"ClinVar_Sig":       {"clinvarSignificance"},
		"ClinVar_RevStat":   {"clinvarRevStat"},
		"ClinVar_DN":        {"clinvarDn"},
		"GnomAD_AF":         {"gnomadAF"},
		"GnomAD_AF_EAS":     {"gnomadEasAF"},
		"AlphaMissense_AM":  {"alphaMissenseAM"},
		"AlphaMissense_AMC": {"alphaMissenseAMC"},
		"Depth":             {"depth"},
		"VAF":               {"alleleFrequency", "vaf"},
		"Zygosity":          {"zygosity"},
		"Genotype":          {"genotype"},
		"Existing_Variation": {"rsId"},
	}
}

func cnvGeneExonAliases() map[string][]string {
	return map[string][]string{
		"Chromosome":         {"chromosome"},
		"Start":              {"startPosition"},
		"End":                {"endPosition"},
		"Gene":               {"gene"},
		"Transcript":         {"transcript"},
		"Cytoband":           {"cytoband"},
		"Raw_Call":           {"event", "type"},
		"Scope":              {"scope"},
		"Exon_Range":         {"exonRange", "exon"},
		"Affected_Exons":     {"affectedExons"},
		"Total_Exons":        {"totalExons"},
		"Affected_Fraction":  {"affectedFraction", "geneCoverage"},
		"Log2_Mean":          {"logRatio", "log2Ratio"},
		"Delta_Vs_Gene_Log2": {"deltaVsGeneLog2"},
		"CN_Exact":           {"copies", "copyNumber"},
		"Expected_CN":        {"expectedCn"},
		"Z_Score":            {"zScore"},
		"Mean_Depth":         {"meanDepth"},
		"Soft_Filter":        {"qc", "softFilter"},
	}
}

func cnvChromAliases() map[string][]string {
	return map[string][]string{
		"Chromosome":   {"chromosome"},
		"Start":        {"startPosition"},
		"End":          {"endPosition"},
		"Length":       {"length"},
		"Fraction":     {"fraction"},
		"Log2_Ratio":   {"logRatio", "log2Ratio"},
		"CN_Exact":     {"cnExact"},
		"Copies":       {"copies", "copyNumber"},
		"Minor_Copies": {"minorCopies"},
		"Probes":       {"supportingBins", "probes"},
		"Event":        {"event", "type"},
		"LOH_State":    {"loh"},
		"Soft_Filter":  {"qc", "softFilter"},
	}
}

func fusionAliases() map[string][]string {
	return map[string][]string{
		"SV_Class":            {"svClass"},
		"Event_Type":          {"eventType"},
		"Filter":              {"filter", "qc"},
		"Fusion_Name":         {"fusionName"},
		"Reading_Frame":       {"frame", "readingFrame"},
		"Is_Reciprocal":       {"isReciprocal"},
		"Reciprocal_Event_Id": {"reciprocalEventId"},
		"Is_IGH_Rearrangement": {"isIghRearrangement"},
		"IGH_Region":          {"ighRegion"},
		"AF":                  {"af"},
		"Uniq_Frag":           {"uniqFrag"},
		"DP":                  {"dp"},
		"SR":                  {"splitReads", "sr"},
		"PE":                  {"spanningPairs", "pe"},
		"SC":                  {"sc"},
		"Mean_MAPQ":           {"meanMapq"},
		"Span_BP":             {"spanBp"},
		"Gene_A":              {"gene5", "geneA"},
		"Gene_B":              {"gene3", "geneB"},
		"Exon_A":              {"exon5", "exonA"},
		"Exon_B":              {"exon3", "exonB"},
		"Transcript_A":        {"transcript5", "transcriptA"},
		"Transcript_B":        {"transcript3", "transcriptB"},
	}
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashShort(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func openPossiblyGzipped(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(strings.ToLower(path), ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		return struct {
			io.Reader
			io.Closer
		}{Reader: gz, Closer: multiCloser{gz, f}}, nil
	}
	return f, nil
}

type multiCloser []io.Closer

func (m multiCloser) Close() error {
	var first error
	for _, c := range m {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func parseVCFInfo(info string) map[string]string {
	out := make(map[string]string, 16)
	for _, part := range strings.Split(info, ";") {
		if part == "" {
			continue
		}
		if eq := strings.IndexByte(part, '='); eq >= 0 {
			out[part[:eq]] = part[eq+1:]
		} else {
			out[part] = "true"
		}
	}
	return out
}

func parseVCFSample(keys []string, raw string) map[string]string {
	vals := strings.Split(raw, ":")
	out := make(map[string]string, len(keys))
	for i, k := range keys {
		if i < len(vals) {
			out[k] = vals[i]
		}
	}
	return out
}

func parseFloatSlice(raw string) []float64 {
	if raw == "" || raw == "." {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			out = append(out, math.NaN())
		} else {
			out = append(out, v)
		}
	}
	return out
}

func parseIntSlice(raw string) []int {
	if raw == "" || raw == "." {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			out = append(out, 0)
		} else {
			out = append(out, v)
		}
	}
	return out
}

func optFloatAt(vals []float64, idx int) *float64 {
	if len(vals) == 0 {
		return nil
	}
	if idx >= len(vals) {
		idx = 0
	}
	v := vals[idx]
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

func optInt32At(vals []int, idx int) *int32 {
	if len(vals) == 0 {
		return nil
	}
	if idx >= len(vals) {
		idx = 0
	}
	v := int32(vals[idx])
	return &v
}

func parseOptionalFloat(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "." || strings.EqualFold(s, "na") || strings.EqualFold(s, "nan") {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func parseFloatDefault(raw string, def float64) float64 {
	if v, ok := parseOptionalFloat(raw); ok {
		return v
	}
	return def
}

func parseIntDefault(raw string, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return v
}

func parseInt64Default(raw string, def int64) int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return def
	}
	return v
}

func classifySNVType(ref, alt string) string {
	if len(ref) == 1 && len(alt) == 1 {
		return "SNV"
	}
	if len(alt) > len(ref) && strings.HasPrefix(alt, ref) {
		return "INS"
	}
	if len(ref) > len(alt) && strings.HasPrefix(ref, alt) {
		return "DEL"
	}
	return "DELINS"
}

func inferZygosity(gt string) string {
	switch strings.ReplaceAll(gt, "|", "/") {
	case "0/0":
		return "Reference"
	case "0/1", "1/0", "0/2", "2/0", "1/2", "2/1":
		return "Heterozygous"
	case "1/1", "2/2":
		return "Homozygous"
	case "1":
		return "Hemizygous"
	default:
		return "Unknown"
	}
}

func stripTranscriptPrefix(hgvs string) string {
	if idx := strings.IndexByte(hgvs, ':'); idx >= 0 {
		return strings.TrimSpace(hgvs[idx+1:])
	}
	return strings.TrimSpace(hgvs)
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func asString(v interface{}) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func toFloat(v interface{}) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return float64(x), !math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0)
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		return parseOptionalFloat(x)
	default:
		return 0, false
	}
}

// fisherExactTwoSided computes a 2-sided Fisher's exact test p-value for a 2x2 contingency table.
func fisherExactTwoSided(a, b, c, d int) float64 {
	if a < 0 || b < 0 || c < 0 || d < 0 {
		return 1.0
	}
	n := a + b + c + d
	if n == 0 {
		return 1.0
	}
	r1, r2 := a+b, c+d
	c1, c2 := a+c, b+d
	logHyper := func(x int) float64 {
		y := r1 - x
		z := c1 - x
		w := r2 - z
		return logFact(r1) + logFact(r2) + logFact(c1) + logFact(c2) - logFact(n) - logFact(x) - logFact(y) - logFact(z) - logFact(w)
	}
	pObs := math.Exp(logHyper(a))
	lo := maxInt(0, c1-r2)
	hi := minInt(r1, c1)
	pSum := 0.0
	for x := lo; x <= hi; x++ {
		p := math.Exp(logHyper(x))
		if p <= pObs+1e-12 {
			pSum += p
		}
	}
	if pSum > 1.0 {
		return 1.0
	}
	return roundTo(pSum, 6)
}

func logFact(n int) float64 {
	v, _ := math.Lgamma(float64(n + 1))
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
