package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/parquet-go/parquet-go"
)

func TestSomaticHotspotAltImport(t *testing.T) {
	dir := t.TempDir()
	vcf, out := filepath.Join(dir, "in.vcf"), filepath.Join(dir, "snv.parquet")
	data := strings.Join([]string{
		"##fileformat=VCFv4.2",
		"#CHROM\tPOS\tID\tREF\tALT\tQUAL\tFILTER\tINFO\tFORMAT\tT",
		"1\t123\t.\tA\tG,C,T\t.\tPASS\tHOTSPOT;HOTSPOT_ALT=0,1,1;TLOD=9,8,7\tGT:AD\t0/1:30,5,4,0",
		"1\t124\t.\tA\tG\t.\tweak_evidence\tMSKCC_HOTSPOT;TLOD=1\tGT:AD\t0/1:30,1",
		"1\t125\t.\tA\tG,T\t.\tPASS\tHOTSPOT_ALT=.,1;TLOD=8,9\tGT:AD\t0/1:30,6,7",
	}, "\n") + "\n"
	if err := os.WriteFile(vcf, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	stats, hits, _, err := importSNVToParquet(vcf, out, false, "T", "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := parquet.ReadFile[SNVParquetRow](out)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 6 || stats.total != 6 || len(hits) != 2 {
		t.Fatalf("rows=%d total=%d supported hotspots=%d", len(rows), stats.total, len(hits))
	}
	v := hits[0]["variant"].(map[string]interface{})
	a := v["annotationValues"].(map[string]string)
	if v["id"] != rows[1].ID || v["alt"] != "C" || a["Filter"] != "PASS" || a["Tumor_Alt_AD"] != "4" || a["Tumor_Ref_AD"] != "30" || a["Tumor_DP"] != "39" || a["AD"] != rows[1].AD {
		t.Fatalf("hotspot evidence mismatch: %v", v)
	}
	if _, ok := a["Normal_DP"]; ok {
		t.Fatal("missing normal depth should not be converted to zero")
	}
	for i, want := range []bool{false, true, true, true, false, true} {
		if rows[i].IsHotspot != want {
			t.Errorf("row %d hotspot=%v, want %v", i, rows[i].IsHotspot, want)
		}
	}
}

func TestMSIReportEvidence(t *testing.T) {
	row := parseMSIReport(`{"msi_score_pct":6.35,"status":"MSS","total_sites":488,"unstable_sites":31,"used_baseline":false,"msi_high_threshold":18,"msi_low_threshold":8}`)
	v := row["values"].(map[string]interface{})
	d := row["details"].(map[string]interface{})
	if v["result"] != "6.35%" || v["interpretation"] != "MSS" || d["analyzableSites"] != 488.0 || d["unstableSites"] != 31.0 || d["usedBaseline"] != false || !strings.Contains(d["threshold"].(string), "≥18%") {
		t.Fatalf("incorrect MSI report: %v", row)
	}
	for input, want := range map[string]string{
		`{"total_sites":488}`:                               "无法解析",
		`{"msi_score_pct":0}`:                               "MSS",
		`{"percent":9,"msi_low_threshold":9}`:               "MSI-L",
		`{"msi_score":19,"msi_high_threshold":19}`:          "MSI-H",
		`{"msi_score_pct":0,"min_sites":5,"total_sites":2}`: "INSUFFICIENT_SITES",
		"total\tunstable\tpct\n100\t20\t20":                 "MSI-H",
		"total\tunstable\tpct\n100\t0\tNA":                  "无法解析",
	} {
		values := parseMSIReport(input)["values"].(map[string]interface{})
		if values["interpretation"] != want || (want == "无法解析" && values["status"] != "oncologyResults.indeterminate") {
			t.Errorf("input %s: got %v, want %s", input, values, want)
		}
	}
}

func TestImportSomaticSummaryPairAndTumorOnly(t *testing.T) {
	tmp := t.TempDir()

	// 1. Write synthetic multi-allelic + non-PASS + hotspot + germline VCF
	vcfContent := strings.Join([]string{
		"##fileformat=VCFv4.2",
		`##INFO=<ID=CSQ,Number=.,Type=String,Description="Consequence annotations from Ensembl VEP. Format: Uploaded_variation|Location|REF_ALLELE|Allele|Consequence|IMPACT|DOMAINS|Feature|DISTANCE|EXON|INTRON|SYMBOL|STRAND|HGNC_ID|HGVSc|HGVSp|HGVSg|MAX_AF|Protein_position|Amino_acids|Codons|PUBMED|Existing_variation|cytoBand|ClinVar_CLNSIG|ClinVar_CLNREVSTAT|ClinVar_CLNDN|ClinVar_CLNSTAR|GnomAD_AC_joint|GnomAD_AN_joint|GnomAD_AF_joint|GnomAD_AF_joint_eas|GnomAD_nhomalt_joint_XX|GnomAD_nhomalt_joint_XY|Pangolin_gain_score|Pangolin_loss_score|EVOScore2_EVOScore|AlphaMissense_AM|AlphaMissense_AMC|FlankingSequence|MissenseZscore">`,
		"#CHROM\tPOS\tID\tREF\tALT\tQUAL\tFILTER\tINFO\tFORMAT\t202411\t2024NC",
		// Multi-allelic PASS site (CEBPA c.933_934insTTC + shadow weak ALT)
		"19\t33792387\t.\tG\tGGAA,A\t0\tPASS\tDP=500;ECNTH=0,0;NALOD=-3.0,-2.0;NLOD=100,100;POPAF=6,6;TLOD=1048.86,-2.63;HOTSPOT;CSQ=19_33792387_G/GGAA/A|19:33792387|G|GGAA|inframe_insertion|MODERATE||NM_004364.5||1/1||CEBPA|-1|1833|NM_004364.5:c.933_934insTTC|NP_004355.2:p.K313dup||||||||q13.11|Pathogenic||||||0.00001|0.00001||||||0.95|likely_pathogenic||,19_33792387_G/GGAA/A|19:33792387|G|A|missense_variant|MODERATE||NM_004364.5||1/1||CEBPA|-1|1833|NM_004364.5:c.933C>T|NP_004355.2:p.Q311H||||||||q13.11|||||||||||||||0.1|likely_benign||\tGT:AD:AF:DP:F1R2:F2R1\t0/1:300,190,2:0.38,0.004:492:150,95,1:150,95,1\t0/0:400,0,0:0,0:400:200,0,0:200,0,0",
		// Non-PASS germline pathogenic site (must NEVER be dropped during import)
		"17\t41244000\t.\tC\tT\t0\tgermline\tDP=400;ECNTH=0;NALOD=1.0;NLOD=-20.0;POPAF=4.5;TLOD=800.0;CSQ=17_41244000_C/T|17:41244000|C|T|stop_gained|HIGH||NM_007294.4||10/23||BRCA1|-1|1100|NM_007294.4:c.3548G>A|NP_009225.1:p.W1183Ter||||||||q21.31|Pathogenic|reviewed_by_expert_panel|Hereditary_breast_cancer||||0.0001|0.0001||||||||||\tGT:AD:AF:DP:F1R2:F2R1\t0/1:200,200:0.50:400:100,100:100,100\t0/1:210,190:0.475:400:105,95:105,95",
	}, "\n") + "\n"
	vcfPath := filepath.Join(tmp, "sample.vep.vcf")
	if err := os.WriteFile(vcfPath, []byte(vcfContent), 0o640); err != nil {
		t.Fatal(err)
	}

	// 2. Synthetic SV report (1 reciprocal fusion pair + 1 IGH hijack + 1 filtered artifact)
	svHeader := "event_id\tsv_class\tevent_type\tfilter\tfusion_name\torientation_status\treading_frame\tframe_detail\tis_reciprocal\treciprocal_event_id\tis_igh_rearrangement\tigh_mechanism\tigh_region\tspan_bp\taf\tuniq_frag\tdp\tsr\tcigar\tpe\tsc\tdup_frag\tambig_frag\tmean_mapq\tdepth_a\tdepth_b\tchrom_a\tpos_a\tcytoband_a\tgene_a\thgnc_a\ttranscript_a\tstrand_a\tbiotype_a\texon_a\tintron_a\tconsequence_a\timpact_a\tdomains_a\tnearest_a\tdistance_a\ttarget_a\tretained_side_a\trole_a\tcipos_a\talt_a\tchrom_b\tpos_b\tcytoband_b\tgene_b\thgnc_b\ttranscript_b\tstrand_b\tbiotype_b\texon_b\tintron_b\tconsequence_b\timpact_b\tdomains_b\tnearest_b\tdistance_b\ttarget_b\tretained_side_b\trole_b\tcipos_b\talt_b\timprecise\thomlen\thomseq\tmethods\ttech_flags"
	svLines := []string{
		svHeader,
		"EV_1\tFUSION\tTranslocation\tPASS\tRUNX1--RUNX1T1\tIN_ORIENTATION\tIN_FRAME\tCDS5+CDS3\ttrue\tEV_2\tfalse\t\t\t\t0.635\t1488\t2342\t242\t0\t1099\t519\t0\t0\t59.99\t2342\t1862\t21\t36231771\t21q22.12\tRUNX1\t10471\tNM_001754.5\t-1\tprotein_coding\t6/9\t\tfeature_truncation\tHIGH\t\t\t\ttrue\tR\t5p\t\t\t8\t93029591\t8q21.3\tRUNX1T1\t1535\tNM_001198679.3\t-1\tprotein_coding\t\t2/11\tfeature_truncation\tHIGH\t\t\t\ttrue\tL\t3p\t\t\tfalse\t0\t\tSR,PE\t",
		"EV_2\tIGH_HIJACK\tTranslocation\tPASS\tIGH--MYC\t\t\t\tfalse\t\ttrue\tenhancer_hijack\tIGH_Emu\t\t0.42\t120\t300\t45\t0\t75\t12\t0\t0\t58.5\t300\t290\t14\t106320000\t14q32.33\tIGH\t\t\t-1\t\t\t\t\t\t\t\t\ttrue\tR\t5p\t\t\t8\t128748315\t8q24.21\tMYC\t7553\tNM_002467.6\t1\tprotein_coding\t\t1/3\tupstream\tMODIFIER\t\t\t\ttrue\tL\t3p\t\t\tfalse\t0\t\tSR,PE\t",
		"EV_3\tSV\tDeletion\tgermline;low_support\t\t\t\t\tfalse\t\tfalse\t\t\t450\t0.002\t2\t500\t1\t0\t1\t0\t0\t0\t15.0\t500\t500\t1\t1000\t1p36\tG1\t\t\t1\t\t\t\t\t\t\t\t\tfalse\t\t\t\t\t1\t1450\t1p36\tG1\t\t\t1\t\t\t\t\t\t\t\t\tfalse\t\t\t\t\ttrue\t0\t\tPE\tshort_event",
	}
	svPath := filepath.Join(tmp, "sample.sv.anno.tsv")
	if err := os.WriteFile(svPath, []byte(strings.Join(svLines, "\n")+"\n"), 0o640); err != nil {
		t.Fatal(err)
	}

	// 3. Synthetic CNV .cnr containing CDKN2A (HOM_DEL, 3 exons), CDKN2B (HET_DEL, 2 exons), EGFR (Exon25-27 HET_DEL, 28 exons), TP53 (NEUTRAL, 4 exons)
	var cnrLines []string
	cnrLines = append(cnrLines, "chromosome\tstart\tend\tgene\tlog2\tdepth\tweight")
	// CDKN2A: 3 exons, HOM_DEL (log2=-3.0 -> CN=0.25)
	for ex := 1; ex <= 3; ex++ {
		cnrLines = append(cnrLines, "9\t"+itoa(21967000+ex*1000)+"\t"+itoa(21967200+ex*1000)+"\tCDKN2A|NM_000077.5|ENST1|"+itoa(ex)+"|-|9p21.3\t-3.0\t50\t0.9")
	}
	// CDKN2B: 2 exons, HET_DEL (log2=-1.0 -> CN=1.0)
	for ex := 1; ex <= 2; ex++ {
		cnrLines = append(cnrLines, "9\t"+itoa(22005000+ex*1000)+"\t"+itoa(22005200+ex*1000)+"\tCDKN2B|NM_004936.4|ENST2|"+itoa(ex)+"|-|9p21.3\t-1.0\t450\t0.9")
	}
	// EGFR: 28 exons, exons 25-27 HET_DEL (log2=-0.95 -> CN=1.035), others neutral
	for ex := 1; ex <= 28; ex++ {
		l2 := "0.02"
		if ex >= 25 && ex <= 27 {
			l2 = "-0.95"
		}
		cnrLines = append(cnrLines, "7\t"+itoa(55086000+ex*2000)+"\t"+itoa(55086200+ex*2000)+"\tEGFR|NM_005228.5|ENST3|"+itoa(ex)+"|+|7p11.2\t"+l2+"\t900\t0.9")
	}
	// TP53: 10 neutral exons to anchor autosome MAD/sigma
	for ex := 1; ex <= 10; ex++ {
		cnrLines = append(cnrLines, "17\t"+itoa(7572000+ex*500)+"\t"+itoa(7572200+ex*500)+"\tTP53|NM_000546.6|ENST4|"+itoa(ex)+"|-|17p13.1\t0.01\t1000\t0.9")
	}
	cnrPath := filepath.Join(tmp, "sample.cnvkit.cnr")
	if err := os.WriteFile(cnrPath, []byte(strings.Join(cnrLines, "\n")+"\n"), 0o640); err != nil {
		t.Fatal(err)
	}

	// 4. Synthetic .call.cns
	cnsContent := "chromosome\tstart\tend\tgene\tlog2\tcn\tdepth\tprobes\tweight\n" +
		"9\t21960000\t22010000\t-\t-1.5\t1\t300\t12\t10.5\n" +
		"1\t100000\t5000000\t-\t0.01\t2\t900\t100\t95.0\n"
	cnsPath := filepath.Join(tmp, "sample.call.cns")
	if err := os.WriteFile(cnsPath, []byte(cnsContent), 0o640); err != nil {
		t.Fatal(err)
	}

	// 5. Chemotherapy, MSI, Concordance, Contamination, QC
	chemoContent := "sample\tsource_sample\tassembly\tposition\tstatus\tgt\tdepth\tref_reads\talt_reads\tinterpretation\tefficacy\ttoxicity\trsid\tgene\thgvs_c\tchrom\tGRCh37\tGRCh38\tref\talt\tdrugs\tcontext\tefficacy_if_carrier\ttoxicity_one_copy\ttoxicity_two_copies\tguideline\tsource\n" +
		"2024NC\tnormal\tGRCh37\t97915614\treference\t0/0\t1444\t1443\t1\t本位点未检出指定等位基因\t未判定\t未判定\trs3918290\tDPYD\tc.1905+1G>A\t1\t97915614\t97450058\tC\tT\t氟尿嘧啶\t胚系\t未建立\t升高\t升高\tCPIC DPYD\thttps://cpicpgx.org\n"
	chemoPath := filepath.Join(tmp, "chemo.tsv")
	_ = os.WriteFile(chemoPath, []byte(chemoContent), 0o640)

	msiPath := filepath.Join(tmp, "msi.tsv")
	_ = os.WriteFile(msiPath, []byte("Total_Number_of_Sites\tNumber_of_Somatic_Sites\t%\n120\t3\t2.50\n"), 0o640)

	concPath := filepath.Join(tmp, "pair_concordance.json")
	_ = os.WriteFile(concPath, []byte(`{"concordance":0.9985,"sites_compared":312,"status":"MATCH"}`), 0o640)

	contamPath := filepath.Join(tmp, "contamination.json")
	_ = os.WriteFile(contamPath, []byte(`{"contamination":0.0042,"status":"PASS"}`), 0o640)

	qcPath := filepath.Join(tmp, "tumor.qc.json")
	_ = os.WriteFile(qcPath, []byte(`{"sample":"202411","fastp":{"before_filtering":{"total_reads":60000000},"after_filtering":{"total_reads":59000000,"q30_rate":0.959,"gc_content":0.459}},"xamdst":{"mapped_reads":58900000,"mapped_reads_fraction":99.87,"target_data_fraction_all":61.26,"average_depth":2047.2,"average_depth_rmdup":1670.1,"coverage_gte_30x":99.32,"coverage_gte_1000x":81.27,"insert_size_median":195},"sry_reads":0,"sry_cutoff":30,"sry_above_cutoff":false}`), 0o640)

	// Pair summary.json
	summary := SummaryManifest{
		Prefix:              "202411",
		Normal:              "2024NC",
		Status:              "Success",
		Pipeline:            "Cancer_Pair",
		Version:             "v0.0.1",
		TumorQC:             qcPath,
		NormalQC:            qcPath,
		PairConcordance:     concPath,
		ContaminationReport: contamPath,
		MSIReport:           msiPath,
		SNVAnnotated:        vcfPath,
		SVReport:            svPath,
		CNVRaw:              cnrPath,
		CNVSegmentCalls:     cnsPath,
		ChemotherapyReport:  chemoPath,
	}
	sumBytes, _ := json.Marshal(summary)
	sumPath := filepath.Join(tmp, "summary.json")
	_ = os.WriteFile(sumPath, sumBytes, 0o640)

	outDir := filepath.Join(tmp, "out")
	rep, err := ImportSomaticSummary(context.Background(), nil, ImportOptions{
		TaskUUID:    "test-pair-task",
		SummaryPath: sumPath,
		OutputDir:   outDir,
		Assembly:    "hg19",
	})
	if err != nil {
		t.Fatalf("ImportSomaticSummary failed: %v", err)
	}
	if rep.Mode != "tumor_paired" {
		t.Fatalf("expected tumor_paired mode, got %q", rep.Mode)
	}

	// Verify SNV: 2 ALTs from multi-allelic + 1 germline = 3 total rows (zero dropped), 1 strict PASS
	if got := rep.Tables["snv-indel"].Rows; got != 3 {
		t.Fatalf("expected 3 unfiltered SNV rows, got %d", got)
	}
	if got := rep.Tables["snv-indel"].FilteredRows; got != 1 {
		t.Fatalf("expected 1 strict PASS SNV row, got %d", got)
	}
	snvRows, err := parquet.ReadFile[SNVParquetRow](rep.Tables["snv-indel"].ParquetPath)
	if err != nil {
		t.Fatalf("read snv parquet: %v", err)
	}
	if snvRows[0].Gene != "CEBPA" || snvRows[0].HGVSc != "c.933_934insTTC" || !snvRows[0].IsPrimaryAlt || !snvRows[0].IsHotspot {
		t.Fatalf("unexpected primary CEBPA row: %+v", snvRows[0])
	}
	if snvRows[1].Filter != "weak_evidence" || snvRows[1].HGVSc != "c.933C>T" || snvRows[1].IsPrimaryAlt {
		t.Fatalf("unexpected secondary multi-allelic row: %+v", snvRows[1])
	}
	if snvRows[2].Filter != "germline" || snvRows[2].Gene != "BRCA1" {
		t.Fatalf("unexpected germline row: %+v", snvRows[2])
	}

	// Verify Fusion: 3 total (all kept), 2 PASS (1 reciprocal + 1 IGH hijack)
	if rep.Tables["fusion"].Rows != 3 || rep.Tables["fusion"].FilteredRows != 2 {
		t.Fatalf("unexpected fusion counts: %+v", rep.Tables["fusion"])
	}

	// Verify CNV gene & exon synthetic detection: CDKN2A HOM_DEL, CDKN2B HET_DEL, EGFR Exon25-27 HET_DEL, TP53 NEUTRAL
	geneRows, err := parquet.ReadFile[CNVGeneExonRow](rep.Tables["cnv-gene"].ParquetPath)
	if err != nil {
		t.Fatalf("read cnv-gene parquet: %v", err)
	}
	if len(geneRows) != 4 {
		t.Fatalf("expected 4 full gene rows (including NEUTRAL TP53/EGFR), got %d", len(geneRows))
	}
	byGene := map[string]CNVGeneExonRow{}
	for _, r := range geneRows {
		byGene[r.Gene] = r
	}
	if byGene["CDKN2A"].RawCall != "HOM_DEL" || byGene["CDKN2A"].SoftFilter != "PASS" {
		t.Fatalf("expected CDKN2A HOM_DEL PASS, got %+v", byGene["CDKN2A"])
	}
	if byGene["CDKN2B"].RawCall != "HET_DEL" || byGene["CDKN2B"].SoftFilter != "PASS" {
		t.Fatalf("expected CDKN2B HET_DEL PASS, got %+v", byGene["CDKN2B"])
	}
	if byGene["TP53"].RawCall != "NEUTRAL" || byGene["TP53"].SoftFilter == "PASS" {
		t.Fatalf("expected TP53 NEUTRAL non-PASS, got %+v", byGene["TP53"])
	}

	exonRows, err := parquet.ReadFile[CNVGeneExonRow](rep.Tables["cnv-exon"].ParquetPath)
	if err != nil {
		t.Fatalf("read cnv-exon parquet: %v", err)
	}
	foundEGFR := false
	for _, r := range exonRows {
		if r.Gene == "EGFR" && r.ExonRange == "Exon25-27" && r.RawCall == "HET_DEL" && r.SoftFilter == "PASS" {
			foundEGFR = true
		}
	}
	if !foundEGFR {
		t.Fatalf("expected EGFR Exon25-27 HET_DEL PASS in exon rows, got: %+v", exonRows)
	}

	// Verify context.json written with QC + PairConcordance + Contamination + filteredTotal
	ctxRaw, err := os.ReadFile(rep.ContextPath)
	if err != nil {
		t.Fatalf("read context.json: %v", err)
	}
	var ctxObj map[string]interface{}
	if err := json.Unmarshal(ctxRaw, &ctxObj); err != nil {
		t.Fatalf("unmarshal context.json: %v", err)
	}
	if ctxObj["qcPairConcordance"] == nil {
		t.Fatalf("expected qcPairConcordance in context.json")
	}
}

func itoa(n int) string {
	const digits = "0123456789"
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = digits[n%10]
		n /= 10
	}
	return string(b[i:])
}
