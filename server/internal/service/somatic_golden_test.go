package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/parquet-go/parquet-go"
)

// TestGolden202411PairAndTumorOnlyBenchmark verifies Phase 5 golden benchmark criteria
// directly against the local NCCL 2024 EQA outputs when available on the host.
func TestGolden202411PairAndTumorOnlyBenchmark(t *testing.T) {
	pairRoot := `E:\SchemaBio\somatic_test\out_pair\20261225_092155_PairCancer`
	gencodeBed := `E:\SchemaBio\database\hg19\schema_bundle\Gencode.GRCh37.cnvkit.target.bed`
	snvVcf := filepath.Join(pairRoot, `call-SubSNV\call-AnnotateVep\work\202411.vep.vcf`)
	svReport := filepath.Join(pairRoot, `call-SubSV\call-FormatSvReport\work\202411.sv.anno.tsv`)
	cnvRaw := filepath.Join(pairRoot, `call-SubCNV\call-CNVKitFix\work\202411.cnvkit.cnr`)
	cnvCns := filepath.Join(pairRoot, `call-SubCNV\call-CNVKitCall\work\202411.call.cns`)
	chemoTsv := filepath.Join(pairRoot, `call-ChemotherapySites\work\2024NC.chemotherapy.tsv`)
	tumorQC := filepath.Join(pairRoot, `call-SubQCTumor\call-QCReport\work\202411.qc.json`)
	normalQC := filepath.Join(pairRoot, `call-SubQCNormal\call-QCReport\work\2024NC.qc.json`)

	if !fileExists(snvVcf) || !fileExists(svReport) || !fileExists(cnvRaw) || !fileExists(gencodeBed) {
		t.Skip("local 202411 golden dataset work files not present; skipping benchmark test")
	}

	tmp := t.TempDir()
	summary := SummaryManifest{
		Prefix:             "202411",
		Normal:             "2024NC",
		Status:             "Success",
		Pipeline:           "Cancer_Pair",
		Version:            "v0.0.1",
		TumorQC:            tumorQC,
		NormalQC:           normalQC,
		SNVAnnotated:       snvVcf,
		SVReport:           svReport,
		CNVRaw:             cnvRaw,
		CNVSegmentCalls:    cnvCns,
		ChemotherapyReport: chemoTsv,
	}
	raw, _ := json.Marshal(summary)
	sumPath := filepath.Join(tmp, "pair_summary.json")
	if err := os.WriteFile(sumPath, raw, 0o640); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(tmp, "pair_out")
	rep, err := ImportSomaticSummary(context.Background(), nil, ImportOptions{
		TaskUUID:       "golden-202411-pair",
		SummaryPath:    sumPath,
		OutputDir:      outDir,
		GencodeBedPath: gencodeBed,
		Assembly:       "hg19",
	})
	if err != nil {
		t.Fatalf("ImportSomaticSummary(pair) failed: %v", err)
	}

	// 1. Full unfiltered import counts
	if rep.Tables["snv-indel"].Rows < 140052 {
		t.Fatalf("expected >= 140052 unfiltered SNV rows, got %d", rep.Tables["snv-indel"].Rows)
	}
	if rep.Tables["fusion"].Rows < 1180 {
		t.Fatalf("expected >= 1180 unfiltered fusion rows, got %d", rep.Tables["fusion"].Rows)
	}
	if rep.Tables["cnv-gene"].Rows < 600 {
		t.Fatalf("expected >= 600 panel genes in cnv-gene, got %d", rep.Tables["cnv-gene"].Rows)
	}

	// 2. Strict default preset exact truth reproduction: SNV 29/29, CNV Exon 3/3, Fusion 4/4 (0 FP, 0 FN)
	if rep.Tables["snv-indel"].FilteredRows != 29 {
		t.Fatalf("expected exact 29/29 strict SNV+InDel, got %d", rep.Tables["snv-indel"].FilteredRows)
	}
	if rep.Tables["cnv-exon"].FilteredRows != 3 {
		t.Fatalf("expected exact 3/3 strict CNV exons (RARB/SMC3/SMAD2), got %d", rep.Tables["cnv-exon"].FilteredRows)
	}
	if rep.Tables["fusion"].FilteredRows != 4 {
		t.Fatalf("expected exact 4/4 strict reciprocal fusions, got %d", rep.Tables["fusion"].FilteredRows)
	}

	// 3. Verify CEBPA c.933_934insTTC, IKZF1 c.122C>T, and dynamic Tumor_AF >= 0.15 filtering out BRCA2 & SMAD3
	snvRows, err := parquet.ReadFile[SNVParquetRow](rep.Tables["snv-indel"].ParquetPath)
	if err != nil {
		t.Fatalf("read snv parquet: %v", err)
	}
	var strictRows []SNVParquetRow
	var strictAF15 int
	foundCEBPA, foundIKZF1, foundBRCA2, foundSMAD3 := false, false, false, false
	for _, r := range snvRows {
		if !passesStrictDefaultSNV(&r, true) {
			continue
		}
		strictRows = append(strictRows, r)
		if r.TumorAF != nil && *r.TumorAF >= 0.15 {
			strictAF15++
		}
		if r.Gene == "CEBPA" && r.HGVSc == "c.933_934insTTC" {
			foundCEBPA = true
		}
		if r.Gene == "IKZF1" && r.HGVSc == "c.122C>T" {
			foundIKZF1 = true
		}
		if r.Gene == "BRCA2" && r.TumorAF != nil && *r.TumorAF < 0.15 {
			foundBRCA2 = true
		}
		if r.Gene == "SMAD3" && r.TumorAF != nil && *r.TumorAF < 0.15 {
			foundSMAD3 = true
		}
	}
	if len(strictRows) != 29 {
		t.Fatalf("expected 29 strict SNV rows, got %d", len(strictRows))
	}
	if !foundCEBPA {
		t.Fatalf("expected CEBPA c.933_934insTTC in strict SNV rows")
	}
	if !foundIKZF1 {
		t.Fatalf("expected IKZF1 c.122C>T in strict SNV rows")
	}
	if !foundBRCA2 || !foundSMAD3 || strictAF15 != 27 {
		t.Fatalf("expected dynamic Tumor_AF >= 0.15 to filter out BRCA2 & SMAD3 (29 -> 27), got %d (BRCA2=%v, SMAD3=%v)", strictAF15, foundBRCA2, foundSMAD3)
	}

	// 4. Verify exact 3/3 CNV exons (RARB Exon4-7, SMC3 Exon8-25, SMAD2 Exon3-11)
	exonRows, err := parquet.ReadFile[CNVGeneExonRow](rep.Tables["cnv-exon"].ParquetPath)
	if err != nil {
		t.Fatalf("read cnv-exon parquet: %v", err)
	}
	cnvHits := map[string]bool{}
	for _, r := range exonRows {
		if r.SoftFilter == "PASS" {
			cnvHits[r.Gene+":"+r.ExonRange] = true
		}
	}
	for _, want := range []string{"RARB:Exon4-7", "SMC3:Exon8-25", "SMAD2:Exon3-11"} {
		if !cnvHits[want] {
			t.Fatalf("missing expected CNV exon %s; got %v", want, cnvHits)
		}
	}

	// 5. Verify exact 4/4 reciprocal fusions
	fusionRows, err := parquet.ReadFile[FusionParquetRow](rep.Tables["fusion"].ParquetPath)
	if err != nil {
		t.Fatalf("read fusion parquet: %v", err)
	}
	fusHits := map[string]bool{}
	for _, r := range fusionRows {
		if r.Filter == "PASS" {
			fusHits[r.FusionName] = true
		}
	}
	for _, want := range []string{"RUNX1--RUNX1T1", "RUNX1T1--RUNX1", "PAX5--JAK2", "JAK2--PAX5"} {
		if !fusHits[want] {
			t.Fatalf("missing expected fusion %s; got %v", want, fusHits)
		}
	}

	// 6. Verify Tumor-Only golden dataset import if present
	toRoot := `E:\SchemaBio\somatic_test\out_tumor_only\20261224_145744_TumorOnlyCancer`
	toSnv := filepath.Join(toRoot, `call-SubSNV\call-AnnotateVep\work\202411.vep.vcf`)
	toCnr := filepath.Join(toRoot, `call-SubCNV\call-CNVKitFix\work\202411.cnvkit.cnr`)
	if fileExists(toSnv) && fileExists(toCnr) {
		toSum := SummaryManifest{
			Prefix:       "202411",
			Status:       "Success",
			Pipeline:     "Cancer_TumorOnly",
			Version:      "v0.0.1",
			SNVAnnotated: toSnv,
			CNVRaw:       toCnr,
		}
		toBytes, _ := json.Marshal(toSum)
		toPath := filepath.Join(tmp, "tumor_only_summary.json")
		_ = os.WriteFile(toPath, toBytes, 0o640)
		toRep, err := ImportSomaticSummary(context.Background(), nil, ImportOptions{
			TaskUUID:       "golden-202411-tumor-only",
			SummaryPath:    toPath,
			OutputDir:      filepath.Join(tmp, "to_out"),
			GencodeBedPath: gencodeBed,
			Assembly:       "hg19",
		})
		if err != nil {
			t.Fatalf("ImportSomaticSummary(tumor_only) failed: %v", err)
		}
		if toRep.Mode != "tumor_single" || toRep.Tables["snv-indel"].Rows < 1000 || toRep.Tables["cnv-gene"].Rows < 600 {
			t.Fatalf("unexpected tumor_only import report: %+v", toRep)
		}
	}
}
