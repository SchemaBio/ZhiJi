package service

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	cm "github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/upload"
)

// The same validation path handles browser uploads, assembled multipart files,
// and local imports. Limits follow YiJian's guarded gzip reader.
const (
	maxBEDBytes      = 20 << 20
	maxBEDExpanded   = 256 << 20
	maxVCFExpanded   = 64 << 30
	maxFASTQExpanded = 512 << 30
)

type UploadFileSpec struct {
	FileName string      `json:"file_name"`
	FileSize int64       `json:"file_size"`
	ReadType cm.ReadType `json:"read_type"`
}

type UploadSpec struct {
	Name       string            `json:"name"`
	FileType   cm.UploadFileType `json:"file_type"`
	Provider   string            `json:"provider"`
	SampleID   string            `json:"sample_id"`
	InternalID string            `json:"internal_id"`
	Genome     string            `json:"reference_genome"`
	Files      []UploadFileSpec  `json:"files"`
}

var readSuffix = regexp.MustCompile(`(?i)^(.*?)(?:_S\d+)?(?:_L\d{3})?[_.-]R?([12])(?:_\d{3})?$`)

func stem(name string) string {
	for _, ext := range []string{".bgz", ".gz", ".fastq", ".fq", ".vcf", ".bed"} {
		if strings.HasSuffix(strings.ToLower(name), ext) {
			name = name[:len(name)-len(ext)]
		}
	}
	return name
}

func (req *UploadSpec) Normalize(maxBytes int64) error {
	if req.Provider != "" && req.Provider != "local" {
		return errors.New("only local uploads are supported")
	}
	req.Name = strings.TrimSpace(req.Name)
	req.InternalID = strings.TrimSpace(req.InternalID)
	if len(req.Files) == 0 || len(req.Files) > 2 || len(req.Files) == 2 && req.FileType != "fastq_paired" {
		return errors.New("invalid upload file count")
	}
	if req.Name == "" || len(req.Name) > 255 {
		req.Name = req.Files[0].FileName
	}
	if req.FileType == cm.UploadFileTypeBed {
		genome, err := upload.NormalizeReferenceGenome(req.Genome)
		if err != nil {
			return err
		}
		req.Genome = genome
	} else {
		req.Genome = ""
	}
	seen := map[cm.ReadType]bool{}
	var inferred string
	for _, file := range req.Files {
		if file.FileSize <= 0 || maxBytes > 0 && file.FileSize > maxBytes {
			return errors.New("invalid or excessive file size")
		}
		if upload.ValidateFilename(file.FileName) != nil || len(file.FileName) > 210 || strings.TrimSpace(file.FileName) != file.FileName || strings.ContainsAny(file.FileName, ":*?\"<>|") {
			return errors.New("invalid upload filename")
		}
		if seen[file.ReadType] {
			return errors.New("duplicate read type")
		}
		seen[file.ReadType] = true
		name := strings.ToLower(file.FileName)
		plain := strings.TrimSuffix(name, ".gz")
		id := stem(file.FileName)
		if id == "" {
			return errors.New("empty filename stem")
		}
		switch req.FileType {
		case cm.UploadFileTypeVCF:
			if file.ReadType != "vcf" || (!strings.HasSuffix(plain, ".vcf") && !strings.HasSuffix(name, ".vcf.bgz")) {
				return errors.New("VCF file expected")
			}
		case cm.UploadFileTypeBed:
			if file.ReadType != "bed" || !strings.HasSuffix(plain, ".bed") || file.FileSize > maxBEDBytes {
				return errors.New("BED file up to 20 MiB expected")
			}
			id = ""
		case cm.UploadFileTypeFastqSingle, cm.UploadFileTypeFastqPaired:
			if !strings.HasSuffix(plain, ".fastq") && !strings.HasSuffix(plain, ".fq") {
				return errors.New("FASTQ file expected")
			}
			if req.FileType == cm.UploadFileTypeFastqSingle {
				if file.ReadType != "single" {
					return errors.New("single read expected")
				}
			} else {
				if file.ReadType != "read1" && file.ReadType != "read2" {
					return errors.New("read1 or read2 expected")
				}
				if match := readSuffix.FindStringSubmatch(id); match != nil {
					if "read"+match[2] != string(file.ReadType) {
						return errors.New("FASTQ filename and read type disagree")
					}
					id = match[1]
				}
			}
		default:
			return errors.New("unsupported file_type")
		}
		if inferred != "" && id != inferred && req.InternalID == "" {
			return errors.New("paired files need a common internal ID")
		}
		inferred = id
	}
	if req.InternalID == "" && len(inferred) <= 100 {
		req.InternalID = inferred
	}
	if len(req.InternalID) > 100 || strings.ContainsAny(req.InternalID, "\x00\r\n") {
		return errors.New("invalid internal ID")
	}
	return nil
}

type uploadCounter struct {
	r io.Reader
	n int64
}

func (r *uploadCounter) Read(p []byte) (int, error) {
	n, e := r.r.Read(p)
	r.n += int64(n)
	return n, e
}

type uploadReader struct {
	ctx        context.Context
	src        io.Reader
	raw        *uploadCounter
	total, max int64
}

func (r *uploadReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.src.Read(p)
	r.total += int64(n)
	if r.total > r.max || r.total >= 4<<20 && r.total > r.raw.n*100 {
		return 0, errors.New("upload decompression limit exceeded")
	}
	return n, err
}

// ValidateUpload reads through EOF, including gzip checksums and any subsequent
// members. The digest always identifies the stored (possibly compressed) bytes.
func ValidateUpload(ctx context.Context, r io.Reader, name string, read cm.ReadType) (string, error) {
	hash := sha256.New()
	raw := &uploadCounter{r: io.TeeReader(r, hash)}
	input := bufio.NewReaderSize(raw, 64<<10)
	magic, err := input.Peek(2)
	if err != nil {
		return "", errors.New("empty or truncated file")
	}
	low := strings.ToLower(name)
	compressed := strings.HasSuffix(low, ".gz") || strings.HasSuffix(low, ".bgz")
	if compressed != (magic[0] == 0x1f && magic[1] == 0x8b) {
		return "", errors.New("gzip and extension do not match")
	}
	bounded := &uploadReader{ctx: ctx, src: input, raw: raw, max: maxFASTQExpanded}
	if compressed {
		gz, err := gzip.NewReader(input)
		if err != nil {
			return "", errors.New("invalid gzip header")
		}
		defer gz.Close()
		bounded.src = gz
	}
	switch read {
	case "bed":
		bounded.max = maxBEDExpanded
	case "vcf":
		bounded.max = maxVCFExpanded
	case "single", "read1", "read2":
	default:
		return "", errors.New("invalid read type")
	}
	scan := bufio.NewScanner(bounded)
	scan.Buffer(make([]byte, 64<<10), 16<<20)
	var line, bases, records int
	var columnHeader bool
	for scan.Scan() {
		line++
		b := scan.Bytes()
		if bytes.IndexByte(b, 0) >= 0 {
			return "", errors.New("binary upload not allowed")
		}
		switch read {
		case "vcf":
			if line == 1 && !bytes.HasPrefix(b, []byte("##fileformat=VCFv")) {
				return "", errors.New("invalid VCF header")
			}
			if !columnHeader {
				if bytes.HasPrefix(b, []byte("##")) {
					continue
				}
				const columns = "#CHROM\tPOS\tID\tREF\tALT\tQUAL\tFILTER\tINFO"
				if !bytes.Equal(b, []byte(columns)) && !bytes.HasPrefix(b, []byte(columns+"\t")) {
					return "", errors.New("invalid VCF columns")
				}
				columnHeader = true
			} else if len(b) > 0 {
				fields := bytes.SplitN(b, []byte{'\t'}, 9)
				if len(fields) < 8 || len(fields[0]) == 0 || len(fields[3]) == 0 || len(fields[4]) == 0 {
					return "", fmt.Errorf("invalid VCF row %d", line)
				}
				if n, e := strconv.ParseInt(string(fields[1]), 10, 64); e != nil || n < 0 {
					return "", fmt.Errorf("invalid VCF position at line %d", line)
				}
			}
		case "bed":
			b = bytes.TrimSpace(b)
			if len(b) == 0 || b[0] == '#' || bytes.HasPrefix(b, []byte("track ")) || bytes.HasPrefix(b, []byte("browser ")) {
				continue
			}
			fields := bytes.Fields(b)
			if len(fields) < 3 {
				return "", fmt.Errorf("invalid BED row %d", line)
			}
			start, e1 := strconv.ParseInt(string(fields[1]), 10, 64)
			end, e2 := strconv.ParseInt(string(fields[2]), 10, 64)
			if e1 != nil || e2 != nil || start < 0 || end <= start {
				return "", fmt.Errorf("invalid BED coordinates at line %d", line)
			}
			records++
		default:
			if len(b) == 0 {
				return "", errors.New("empty FASTQ line")
			}
			switch (line - 1) % 4 {
			case 0:
				if b[0] != '@' || len(b) < 2 {
					return "", fmt.Errorf("invalid FASTQ header at line %d", line)
				}
			case 1:
				bases = len(b)
				for _, c := range b {
					if !strings.ContainsRune("ACGTURYSWKMBDHVNacgturyswkmbdhvn.", rune(c)) {
						return "", errors.New("invalid FASTQ bases")
					}
				}
			case 2:
				if b[0] != '+' {
					return "", errors.New("invalid FASTQ separator")
				}
			case 3:
				if len(b) != bases {
					return "", errors.New("FASTQ sequence and quality lengths differ")
				}
				for _, c := range b {
					if c < 33 || c > 126 {
						return "", errors.New("invalid FASTQ quality")
					}
				}
				records++
			}
		}
	}
	if err := scan.Err(); err != nil {
		return "", errors.New("corrupted data, oversized record or decompression limit exceeded")
	}
	if read == "vcf" && !columnHeader || read != "vcf" && (records == 0 || read != "bed" && line%4 != 0) {
		return "", errors.New("incomplete or empty upload")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
