package service

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// CNVGeneExonRow is the canonical Parquet schema for both cnv-gene.parquet and cnv-exon.parquet.
type CNVGeneExonRow struct {
	ID               string  `parquet:"id"`
	Chromosome       string  `parquet:"Chromosome"`
	Start            int64   `parquet:"Start"`
	End              int64   `parquet:"End"`
	Gene             string  `parquet:"Gene"`
	Transcript       string  `parquet:"Transcript"`
	Cytoband         string  `parquet:"Cytoband"`
	IsPrimaryChrom   bool    `parquet:"Is_Primary_Chrom"`
	SampleSex        string  `parquet:"Sample_Sex"`
	RawCall          string  `parquet:"Raw_Call"`
	Scope            string  `parquet:"Scope"`
	ExonRange        string  `parquet:"Exon_Range"`
	AffectedExons    int32   `parquet:"Affected_Exons"`
	TotalExons       int32   `parquet:"Total_Exons"`
	AffectedFraction float64 `parquet:"Affected_Fraction"`
	Log2Mean         float64 `parquet:"Log2_Mean"`
	DeltaVsGeneLog2  float64 `parquet:"Delta_Vs_Gene_Log2"`
	CNExact          float64 `parquet:"CN_Exact"`
	ExpectedCN       int32   `parquet:"Expected_CN"`
	ZScore           float64 `parquet:"Z_Score"`
	MeanDepth        float64 `parquet:"Mean_Depth"`
	WeightSum        float64 `parquet:"Weight_Sum"`
	SoftFilter       string  `parquet:"Soft_Filter"`
}

// CNVChromRow is the canonical Parquet schema for cnv-chrom.parquet (segments + optional arms/LOH).
type CNVChromRow struct {
	ID             string   `parquet:"id"`
	Level          string   `parquet:"Level"`
	Chromosome     string   `parquet:"Chromosome"`
	Arm            string   `parquet:"Arm"`
	Start          int64    `parquet:"Start"`
	End            int64    `parquet:"End"`
	Length         int64    `parquet:"Length"`
	Fraction       *float64 `parquet:"Fraction,optional"`
	IsPrimaryChrom bool     `parquet:"Is_Primary_Chrom"`
	IsAntitarget   bool     `parquet:"Is_Antitarget"`
	Log2Ratio      float64  `parquet:"Log2_Ratio"`
	CNExact        float64  `parquet:"CN_Exact"`
	ExpectedCN     int32    `parquet:"Expected_CN"`
	Copies         int32    `parquet:"Copies"`
	MinorCopies    *int32   `parquet:"Minor_Copies,optional"`
	Probes         int32    `parquet:"Probes"`
	Depth          float64  `parquet:"Depth"`
	Weight         float64  `parquet:"Weight"`
	LOHState       string   `parquet:"LOH_State"`
	Event          string   `parquet:"Event"`
	SoftFilter     string   `parquet:"Soft_Filter"`
}

var primaryChromRe = regexp.MustCompile(`^([1-9]|1[0-9]|2[0-2]|X|Y)$`)

func normalizePrimaryChrom(chrom string) (string, bool) {
	base := strings.TrimSpace(chrom)
	if strings.HasPrefix(strings.ToLower(base), "chr") {
		base = base[3:]
	}
	if primaryChromRe.MatchString(base) {
		return base, true
	}
	return base, false
}

func isAutosome(chrom string) bool {
	if chrom == "X" || chrom == "Y" {
		return false
	}
	n, err := strconv.Atoi(chrom)
	return err == nil && n >= 1 && n <= 22
}

func chromSortOrder(chrom string) int {
	base, _ := normalizePrimaryChrom(chrom)
	if n, err := strconv.Atoi(base); err == nil {
		return n
	}
	switch base {
	case "X":
		return 23
	case "Y":
		return 24
	case "M", "MT":
		return 25
	default:
		return 100
	}
}

func medianFloat(vals []float64) (float64, bool) {
	if len(vals) == 0 {
		return 0, false
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	m := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[m], true
	}
	return 0.5 * (cp[m-1] + cp[m]), true
}

func weightedMeanPairs(vals, weights []float64) float64 {
	var wsum, sum float64
	for i := range vals {
		w := weights[i]
		if w < 1e-6 {
			w = 1e-6
		}
		wsum += w
		sum += vals[i] * w
	}
	if wsum <= 0 {
		return 0
	}
	return sum / wsum
}

func roundTo(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}

func classifyCN(cnExact, expCN, homDelCN, hetDelCN, gainCN, ampCN float64) string {
	if expCN == 2.0 {
		if cnExact <= homDelCN {
			return "HOM_DEL"
		}
		if cnExact <= hetDelCN {
			return "HET_DEL"
		}
		if cnExact >= ampCN {
			return "AMP"
		}
		if cnExact >= gainCN {
			return "GAIN"
		}
		return "NEUTRAL"
	}
	if cnExact <= homDelCN*0.5 {
		return "HOM_DEL"
	}
	if cnExact >= math.Max(ampCN*0.5, 2.5) {
		return "AMP"
	}
	if cnExact >= math.Max(gainCN*0.5, 1.8) {
		return "GAIN"
	}
	return "NEUTRAL"
}

func formatExonRange(nums []int) string {
	if len(nums) == 0 {
		return ""
	}
	uniq := make([]int, 0, len(nums))
	seen := make(map[int]bool, len(nums))
	for _, n := range nums {
		if !seen[n] {
			seen[n] = true
			uniq = append(uniq, n)
		}
	}
	sort.Ints(uniq)
	if len(uniq) == 1 {
		return fmt.Sprintf("Exon%d", uniq[0])
	}
	ranges := make([]string, 0)
	start, prev := uniq[0], uniq[0]
	for _, e := range uniq[1:] {
		if e == prev+1 {
			prev = e
			continue
		}
		if start == prev {
			ranges = append(ranges, fmt.Sprintf("Exon%d", start))
		} else {
			ranges = append(ranges, fmt.Sprintf("Exon%d-%d", start, prev))
		}
		start, prev = e, e
	}
	if start == prev {
		ranges = append(ranges, fmt.Sprintf("Exon%d", start))
	} else {
		ranges = append(ranges, fmt.Sprintf("Exon%d-%d", start, prev))
	}
	return strings.Join(ranges, ",")
}

type gencodeLabel struct {
	gene       string
	transcript string
	ensembl    string
	exon       int
	strand     string
	cytoband   string
}

func parseGencodeLabel(raw string) (gencodeLabel, bool) {
	label := strings.TrimSpace(raw)
	if label == "" || label == "-" || label == "Antitarget" || label == "." {
		return gencodeLabel{}, false
	}
	if idx := strings.IndexByte(label, ','); idx >= 0 {
		label = strings.TrimSpace(label[:idx])
	}
	parts := strings.Split(label, "|")
	if len(parts) < 4 {
		return gencodeLabel{}, false
	}
	gene := strings.TrimSpace(parts[0])
	if gene == "" {
		return gencodeLabel{}, false
	}
	ex, err := strconv.Atoi(strings.TrimSpace(parts[3]))
	if err != nil {
		return gencodeLabel{}, false
	}
	out := gencodeLabel{
		gene:       gene,
		transcript: strings.TrimSpace(parts[1]),
		ensembl:    strings.TrimSpace(parts[2]),
		exon:       ex,
	}
	if len(parts) > 4 {
		out.strand = strings.TrimSpace(parts[4])
	}
	if len(parts) > 5 {
		out.cytoband = strings.TrimSpace(parts[5])
	}
	return out, true
}

type gencodeInterval struct {
	start int64
	end   int64
	label string
}

type gencodeIndex map[string][]gencodeInterval

func loadGencodeIndex(path string) (gencodeIndex, error) {
	idx := make(gencodeIndex)
	if strings.TrimSpace(path) == "" {
		return idx, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		if len(cols) < 4 {
			continue
		}
		c, ok := normalizePrimaryChrom(cols[0])
		if !ok {
			continue
		}
		s, err1 := strconv.ParseInt(cols[1], 10, 64)
		e, err2 := strconv.ParseInt(cols[2], 10, 64)
		if err1 != nil || err2 != nil || e <= s {
			continue
		}
		idx[c] = append(idx[c], gencodeInterval{start: s, end: e, label: cols[3]})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for c := range idx {
		sort.Slice(idx[c], func(i, j int) bool {
			if idx[c][i].start != idx[c][j].start {
				return idx[c][i].start < idx[c][j].start
			}
			return idx[c][i].end < idx[c][j].end
		})
	}
	return idx, nil
}

func lookupGencodeLabels(idx gencodeIndex, chrom string, start, end int64) []string {
	intervals := idx[chrom]
	if len(intervals) == 0 {
		return nil
	}
	pos := sort.Search(len(intervals), func(i int) bool {
		return intervals[i].start > end
	})
	type hit struct {
		ov    int64
		label string
	}
	hits := make([]hit, 0, 2)
	for i := pos - 1; i >= 0 && intervals[i].start >= start-100000; i-- {
		iv := intervals[i]
		ov := minInt64(end, iv.end) - maxInt64(start, iv.start)
		if ov <= 0 {
			continue
		}
		exonLen := iv.end - iv.start
		if exonLen < 1 {
			exonLen = 1
		}
		if ov >= minInt64(30, exonLen) || float64(ov)/float64(exonLen) >= 0.50 {
			hits = append(hits, hit{ov: ov, label: iv.label})
		}
	}
	if len(hits) == 0 {
		return nil
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].ov > hits[j].ov })
	seen := make(map[string]bool, len(hits))
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		if !seen[h.label] {
			seen[h.label] = true
			out = append(out, h.label)
		}
	}
	return out
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// ReadCNVGeneExonAllTSV parses a *.cnv.gene.all.tsv or *.cnv.exon.all.tsv produced by call_gene_exon_cnv.py --emit-all.
func ReadCNVGeneExonAllTSV(path string, kind string) ([]CNVGeneExonRow, error) {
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
	rows := make([]CNVGeneExonRow, 0, 256)
	rowNum := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		rowNum++
		chrom := get(rec, "chrom")
		if chrom == "" {
			chrom = get(rec, "chromosome")
		}
		normChrom, isPrimary := normalizePrimaryChrom(chrom)
		if rawPrim := get(rec, "is_primary_chrom"); rawPrim != "" {
			isPrimary = strings.EqualFold(rawPrim, "true") || rawPrim == "1"
		}
		rawCall := get(rec, "raw_call")
		if rawCall == "" {
			rawCall = get(rec, "cnv_call")
		}
		softFilter := get(rec, "soft_filter")
		if softFilter == "" {
			softFilter = "PASS"
		}
		aff := int32(parseIntDefault(get(rec, "affected_exons"), 0))
		tot := int32(parseIntDefault(get(rec, "total_exons"), 0))
		frac := parseFloatDefault(get(rec, "affected_fraction"), 0)
		if frac == 0 && tot > 0 {
			frac = roundTo(float64(aff)/float64(tot), 4)
		}
		gene := get(rec, "gene")
		exRange := get(rec, "exon_range")
		id := fmt.Sprintf("%s:%s:%s:%s:%d", kind, normChrom, gene, exRange, rowNum)
		rows = append(rows, CNVGeneExonRow{
			ID:               id,
			Chromosome:       normChrom,
			Start:            parseInt64Default(get(rec, "start"), 0),
			End:              parseInt64Default(get(rec, "end"), 0),
			Gene:             gene,
			Transcript:       get(rec, "transcript"),
			Cytoband:         get(rec, "cytoband"),
			IsPrimaryChrom:   isPrimary,
			SampleSex:        get(rec, "sample_sex"),
			RawCall:          rawCall,
			Scope:            get(rec, "scope"),
			ExonRange:        exRange,
			AffectedExons:    aff,
			TotalExons:       tot,
			AffectedFraction: frac,
			Log2Mean:         parseFloatDefault(get(rec, "log2_mean"), 0),
			DeltaVsGeneLog2:  parseFloatDefault(get(rec, "delta_vs_gene_log2"), 0),
			CNExact:          parseFloatDefault(get(rec, "cn_exact"), 2.0),
			ExpectedCN:       int32(parseIntDefault(get(rec, "expected_cn"), 2)),
			ZScore:           parseFloatDefault(get(rec, "z_score"), 0),
			MeanDepth:        parseFloatDefault(get(rec, "mean_depth"), 0),
			WeightSum:        parseFloatDefault(get(rec, "weight_sum"), 0),
			SoftFilter:       softFilter,
		})
	}
	return rows, nil
}

// ComputeCNVGeneExonFromCNR mirrors schema-somatic/scripts/call_gene_exon_cnv.py --emit-all
// directly in Go so historical runs without *.cnv.gene.all.tsv still produce full unfiltered gene & exon tables.
func ComputeCNVGeneExonFromCNR(cnrPath, gencodeBedPath string) ([]CNVGeneExonRow, []CNVGeneExonRow, string, error) {
	const (
		homDelCN    = 0.70
		hetDelCN    = 1.35
		gainCN      = 2.80
		ampCN       = 4.00
		minGeneExon = 2
		minGeneZ    = 3.0
		minExonRunZ = 3.5
	)

	var gcIdx gencodeIndex
	if gencodeBedPath != "" {
		var err error
		gcIdx, err = loadGencodeIndex(gencodeBedPath)
		if err != nil {
			gcIdx = nil
		}
	}

	f, err := os.Open(cnrPath)
	if err != nil {
		return nil, nil, "unknown", err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil {
		return nil, nil, "unknown", err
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

	type binRec struct {
		chrom      string
		start      int64
		end        int64
		log2       float64
		weight     float64
		depth      float64
		gene       string
		transcript string
		exon       int
		cytoband   string
	}
	var xVals, yVals, autoL2 []float64
	type geneKey struct {
		chrom string
		gene  string
	}
	byGene := make(map[geneKey][]binRec)

	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, "unknown", err
		}
		c, ok := normalizePrimaryChrom(get(rec, "chromosome"))
		if !ok {
			continue
		}
		s := parseInt64Default(get(rec, "start"), 0)
		e := parseInt64Default(get(rec, "end"), 0)
		l2, err1 := strconv.ParseFloat(get(rec, "log2"), 64)
		if err1 != nil || math.IsNaN(l2) || math.IsInf(l2, 0) || e <= s {
			continue
		}
		w := parseFloatDefault(get(rec, "weight"), 1.0)
		d := parseFloatDefault(get(rec, "depth"), 0.0)
		if c == "X" && l2 > -15.0 {
			xVals = append(xVals, l2)
		}
		if c == "Y" && l2 > -15.0 {
			yVals = append(yVals, l2)
		}
		rawGene := get(rec, "gene")
		if rawGene == "Antitarget" {
			continue
		}
		var parsed []gencodeLabel
		if lbl, ok := parseGencodeLabel(rawGene); ok {
			parsed = append(parsed, lbl)
		} else if len(gcIdx) > 0 {
			for _, rawLbl := range lookupGencodeLabels(gcIdx, c, s, e) {
				if lbl, ok := parseGencodeLabel(rawLbl); ok {
					parsed = append(parsed, lbl)
				}
			}
		}
		for _, lbl := range parsed {
			if isAutosome(c) && l2 > -15.0 {
				autoL2 = append(autoL2, l2)
			}
			byGene[geneKey{chrom: c, gene: lbl.gene}] = append(byGene[geneKey{chrom: c, gene: lbl.gene}], binRec{
				chrom: c, start: s, end: e, log2: l2, weight: w, depth: d,
				gene: lbl.gene, transcript: lbl.transcript, exon: lbl.exon, cytoband: lbl.cytoband,
			})
		}
	}

	// Infer sex from chrX/chrY log2
	sampleSex := "unknown"
	xMed, hasX := medianFloat(xVals)
	yMed, hasY := medianFloat(yVals)
	if hasX {
		if xMed <= -0.5 {
			sampleSex = "male"
		} else if xMed >= -0.35 && (!hasY || yMed <= -1.0) {
			sampleSex = "female"
		}
	}
	if sampleSex == "unknown" && hasY {
		if yMed >= -0.5 {
			sampleSex = "male"
		} else {
			sampleSex = "female"
		}
	}

	autoMed, _ := medianFloat(autoL2)
	devs := make([]float64, len(autoL2))
	for i, v := range autoL2 {
		devs[i] = math.Abs(v - autoMed)
	}
	autoMAD, okMAD := medianFloat(devs)
	if !okMAD || autoMAD == 0 {
		autoMAD = 0.15
	}
	sigma := math.Max(0.08, math.Min(0.50, 1.4826*autoMAD))

	keys := make([]geneKey, 0, len(byGene))
	for k := range byGene {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		oi, oj := chromSortOrder(keys[i].chrom), chromSortOrder(keys[j].chrom)
		if oi != oj {
			return oi < oj
		}
		if keys[i].chrom != keys[j].chrom {
			return keys[i].chrom < keys[j].chrom
		}
		return keys[i].gene < keys[j].gene
	})

	geneRows := make([]CNVGeneExonRow, 0, len(keys))
	exonRows := make([]CNVGeneExonRow, 0, 256)

	for _, gk := range keys {
		chrom, gene := gk.chrom, gk.gene
		if chrom == "Y" && sampleSex != "male" {
			continue
		}
		refCN, expCN := 2.0, 2.0
		if chrom == "Y" {
			refCN, expCN = 1.0, 1.0
		} else if chrom == "X" && sampleSex == "male" {
			refCN, expCN = 2.0, 1.0
		}
		expLog2 := math.Log2(expCN / refCN)

		rawBins := byGene[gk]
		exMap := make(map[int][]binRec)
		for _, b := range rawBins {
			exMap[b.exon] = append(exMap[b.exon], b)
		}
		exNums := make([]int, 0, len(exMap))
		for n := range exMap {
			exNums = append(exNums, n)
		}
		sort.Ints(exNums)

		type exonObs struct {
			exon       int
			start      int64
			end        int64
			log2       float64
			cnExact    float64
			depth      float64
			weight     float64
			cls        string
			transcript string
			cytoband   string
		}
		exons := make([]exonObs, 0, len(exNums))
		for _, num := range exNums {
			grp := exMap[num]
			vals := make([]float64, len(grp))
			wts := make([]float64, len(grp))
			minS, maxE := grp[0].start, grp[0].end
			var sumD, sumW float64
			for i, x := range grp {
				l2 := x.log2
				if l2 < -6.0 {
					l2 = -6.0
				}
				vals[i] = l2
				wts[i] = x.weight
				if x.start < minS {
					minS = x.start
				}
				if x.end > maxE {
					maxE = x.end
				}
				sumD += x.depth
				sumW += x.weight
			}
			exL2 := weightedMeanPairs(vals, wts)
			exCN := refCN * math.Pow(2.0, math.Min(exL2, 20.0))
			exCls := classifyCN(exCN, expCN, homDelCN, hetDelCN, gainCN, ampCN)
			exons = append(exons, exonObs{
				exon: num, start: minS, end: maxE, log2: exL2, cnExact: exCN,
				depth: sumD / float64(len(grp)), weight: sumW, cls: exCls,
				transcript: grp[0].transcript, cytoband: grp[0].cytoband,
			})
		}

		nExons := len(exons)
		tx := exons[0].transcript
		cyto := exons[0].cytoband
		exonL2s := make([]float64, nExons)
		exonWts := make([]float64, nExons)
		minGeneS, maxGeneE := exons[0].start, exons[0].end
		var sumGeneDepth, sumGeneWeight float64
		for i, e := range exons {
			exonL2s[i] = e.log2
			exonWts[i] = e.weight
			if e.start < minGeneS {
				minGeneS = e.start
			}
			if e.end > maxGeneE {
				maxGeneE = e.end
			}
			sumGeneDepth += e.depth
			sumGeneWeight += e.weight
		}
		geneMedL2, okMed := medianFloat(exonL2s)
		if !okMed {
			geneMedL2 = expLog2
		}

		// Gene-level evaluation
		gL2 := weightedMeanPairs(exonL2s, exonWts)
		gCN := refCN * math.Pow(2.0, math.Min(gL2, 20.0))
		gCls := classifyCN(gCN, expCN, homDelCN, hetDelCN, gainCN, ampCN)
		gZ := (gL2 - expLog2) / (sigma / math.Sqrt(float64(nExons)))
		affNums := make([]int, 0)
		for _, e := range exons {
			if (gCls == "HOM_DEL" || gCls == "HET_DEL") && (e.cls == "HOM_DEL" || e.cls == "HET_DEL") {
				affNums = append(affNums, e.exon)
			} else if (gCls == "GAIN" || gCls == "AMP") && (e.cls == "GAIN" || e.cls == "AMP") {
				affNums = append(affNums, e.exon)
			}
		}
		fracAff := float64(len(affNums)) / float64(nExons)
		var gReasons []string
		if nExons < minGeneExon {
			gReasons = append(gReasons, "low_exon_count")
		}
		if gCls == "NEUTRAL" {
			gReasons = append(gReasons, "neutral_cn")
		}
		if math.Abs(gZ) < minGeneZ {
			gReasons = append(gReasons, "low_z_score")
		}
		if gCls != "NEUTRAL" && fracAff < 0.60 && gCls != "HOM_DEL" && gCls != "AMP" {
			gReasons = append(gReasons, "low_affected_fraction")
		}
		gSoft := "PASS"
		if len(gReasons) > 0 {
			gSoft = strings.Join(gReasons, ";")
		}
		gScope := "PARTIAL_GENE"
		if fracAff >= 0.80 || gCls == "NEUTRAL" {
			gScope = "FULL_GENE"
		}
		rangeNums := affNums
		if len(rangeNums) == 0 {
			rangeNums = exNums
		}
		gRange := formatExonRange(rangeNums)
		geneRows = append(geneRows, CNVGeneExonRow{
			ID:               fmt.Sprintf("gene:%s:%s", chrom, gene),
			Chromosome:       chrom,
			Start:            minGeneS,
			End:              maxGeneE,
			Gene:             gene,
			Transcript:       tx,
			Cytoband:         cyto,
			IsPrimaryChrom:   true,
			SampleSex:        sampleSex,
			RawCall:          gCls,
			Scope:            gScope,
			ExonRange:        gRange,
			AffectedExons:    int32(len(affNums)),
			TotalExons:       int32(nExons),
			AffectedFraction: roundTo(fracAff, 4),
			Log2Mean:         roundTo(gL2, 4),
			DeltaVsGeneLog2:  roundTo(gL2-geneMedL2, 4),
			CNExact:          roundTo(gCN, 3),
			ExpectedCN:       int32(expCN),
			ZScore:           roundTo(gZ, 2),
			MeanDepth:        roundTo(sumGeneDepth/float64(nExons), 1),
			WeightSum:        roundTo(sumGeneWeight, 3),
			SoftFilter:       gSoft,
		})

		// Exon-level run evaluation helper
		evalRun := func(run []exonObs, dir string, allowed map[string]bool) CNVGeneExonRow {
			k := len(run)
			rVals := make([]float64, k)
			rWts := make([]float64, k)
			minS, maxE := run[0].start, run[0].end
			var sumD, sumW float64
			nums := make([]int, k)
			for idx, e := range run {
				rVals[idx] = e.log2
				rWts[idx] = e.weight
				nums[idx] = e.exon
				if e.start < minS {
					minS = e.start
				}
				if e.end > maxE {
					maxE = e.end
				}
				sumD += e.depth
				sumW += e.weight
			}
			rL2 := weightedMeanPairs(rVals, rWts)
			rCN := refCN * math.Pow(2.0, math.Min(rL2, 20.0))
			rCls := classifyCN(rCN, expCN, homDelCN, hetDelCN, gainCN, ampCN)
			rZ := (rL2 - expLog2) / (sigma / math.Sqrt(float64(k)))
			deltaGene := rL2 - geneMedL2
			minFull := int(math.Ceil(0.85 * float64(nExons)))
			if minFull < 1 {
				minFull = 1
			}
			scope := "SUBGENIC_EXON"
			if k >= minFull {
				scope = "FULL_GENE"
			}
			scale := expCN / 2.0
			var reasons []string
			if !allowed[rCls] {
				reasons = append(reasons, "neutral_cn")
			}
			if k >= 3 {
				if math.Abs(rZ) < minExonRunZ {
					reasons = append(reasons, "low_z_score")
				}
			} else if k == 2 {
				if math.Abs(rZ) < minExonRunZ {
					reasons = append(reasons, "low_z_score")
				}
				if allowed[rCls] && scope != "FULL_GENE" && rCls != "HOM_DEL" && rCls != "AMP" {
					if rCls == "HET_DEL" && rCN > 1.20*scale {
						reasons = append(reasons, "subgenic_2exon_cn_threshold")
					} else if rCls == "GAIN" && rCN < 3.20*scale {
						reasons = append(reasons, "subgenic_2exon_cn_threshold")
					}
				}
			} else {
				if rCls == "HOM_DEL" {
					if rCN > 0.45*scale {
						reasons = append(reasons, "single_exon_cn_threshold")
					}
					if math.Abs(rZ) < 5.0 {
						reasons = append(reasons, "low_z_score")
					}
				} else if rCls == "AMP" {
					if rCN < 6.0*scale {
						reasons = append(reasons, "single_exon_cn_threshold")
					}
					if math.Abs(rZ) < 5.0 {
						reasons = append(reasons, "low_z_score")
					}
				} else {
					reasons = append(reasons, "single_exon_non_extreme")
				}
			}
			sf := "PASS"
			if len(reasons) > 0 {
				sf = strings.Join(reasons, ";")
			}
			er := formatExonRange(nums)
			return CNVGeneExonRow{
				ID:               fmt.Sprintf("exon:%s:%s:%s:%s", chrom, gene, dir, er),
				Chromosome:       chrom,
				Start:            minS,
				End:              maxE,
				Gene:             gene,
				Transcript:       tx,
				Cytoband:         cyto,
				IsPrimaryChrom:   true,
				SampleSex:        sampleSex,
				RawCall:          rCls,
				Scope:            scope,
				ExonRange:        er,
				AffectedExons:    int32(k),
				TotalExons:       int32(nExons),
				AffectedFraction: roundTo(float64(k)/float64(nExons), 4),
				Log2Mean:         roundTo(rL2, 4),
				DeltaVsGeneLog2:  roundTo(deltaGene, 4),
				CNExact:          roundTo(rCN, 3),
				ExpectedCN:       int32(expCN),
				ZScore:           roundTo(rZ, 2),
				MeanDepth:        roundTo(sumD/float64(k), 1),
				WeightSum:        roundTo(sumW, 3),
				SoftFilter:       sf,
			}
		}

		seenRuns := make(map[string]bool)
		dirs := []struct {
			dir     string
			allowed map[string]bool
		}{
			{"DEL", map[string]bool{"HOM_DEL": true, "HET_DEL": true}},
			{"AMP", map[string]bool{"GAIN": true, "AMP": true}},
		}
		for _, d := range dirs {
			i := 0
			for i < nExons {
				if !d.allowed[exons[i].cls] {
					i++
					continue
				}
				j := i
				for j+1 < nExons {
					if d.allowed[exons[j+1].cls] {
						j++
					} else if j+2 < nExons && d.allowed[exons[j+2].cls] && (j-i+1) >= 2 &&
						((d.dir == "DEL" && exons[j+1].log2 < expLog2-0.30) || (d.dir == "AMP" && exons[j+1].log2 > expLog2+0.30)) {
						j += 2
					} else {
						break
					}
				}
				row := evalRun(exons[i:j+1], d.dir, d.allowed)
				key := d.dir + ":" + row.ExonRange
				if !seenRuns[key] {
					seenRuns[key] = true
					exonRows = append(exonRows, row)
				}
				i = j + 1
			}
		}
		// Relaxed candidate scan
		scale := expCN / 2.0
		for _, d := range dirs {
			i := 0
			for i < nExons {
				hit := (d.dir == "DEL" && exons[i].cnExact <= 1.50*scale) || (d.dir == "AMP" && exons[i].cnExact >= 2.50*scale)
				if !hit {
					i++
					continue
				}
				j := i
				for j+1 < nExons {
					nextHit := (d.dir == "DEL" && exons[j+1].cnExact <= 1.50*scale) || (d.dir == "AMP" && exons[j+1].cnExact >= 2.50*scale)
					if !nextHit {
						break
					}
					j++
				}
				row := evalRun(exons[i:j+1], d.dir, d.allowed)
				key := d.dir + ":" + row.ExonRange
				if !seenRuns[key] {
					seenRuns[key] = true
					if row.SoftFilter == "PASS" {
						row.SoftFilter = "relaxed_seed"
					}
					exonRows = append(exonRows, row)
				}
				i = j + 1
			}
		}
	}
	return geneRows, exonRows, sampleSex, nil
}
