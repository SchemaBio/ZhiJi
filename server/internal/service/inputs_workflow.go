package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	octconfig "github.com/SchemaBio/Octopus/pkg/config"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/pathsafe"
	"github.com/SchemaBio/Octopus/pkg/taskengine"
	"github.com/SchemaBio/Octopus/pkg/upload"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"gorm.io/gorm"
)

// ResolveWorkflowPaths derives the command from the server catalog only.
// The submitted pipeline name and all user-supplied filenames are untrusted.
func ResolveWorkflowPaths(cfg *octconfig.Config, entry workflow.Entry, executor coremodel.ExecutorType) (string, string, error) {
	canonical, ok := workflow.Lookup(entry.ID)
	if !ok || canonical.Planned || entry.ID != canonical.ID || entry.WDLFile != canonical.WDLFile || entry.Template != canonical.Template || entry.Workflow != canonical.Workflow || entry.ReferenceGenome != canonical.ReferenceGenome {
		return "", "", errors.New("unsupported somatic workflow")
	}
	if cfg == nil || strings.TrimSpace(cfg.Task.TemplateDir) == "" {
		return "", "", errors.New("TEMPLATE_DIR is required")
	}
	switch executor {
	case coremodel.ExecutorLocal, coremodel.ExecutorSlurm, coremodel.ExecutorLSF:
	default:
		return "", "", errors.New("unsupported local executor")
	}
	wdl, err := workflowFile(cfg.Task.TemplateDir, canonical.WDLFile)
	if err != nil {
		return "", "", err
	}
	cfgName := filepath.Base(taskengine.LocalExecutorConfigFile(cfg, executor))
	conf, err := workflowFile(cfg.Task.TemplateDir, filepath.Join("conf", cfgName))
	if err != nil {
		return "", "", err
	}
	if _, err := workflowRuntimeConfig(cfg); err != nil {
		return "", "", err
	}
	if _, err := resolveInputReference(cfg, entry.ReferenceGenome, entry.Template != "vcf2anno"); err != nil {
		return "", "", err
	}
	return wdl, conf, nil
}

func workflowFile(root, rel string) (string, error) {
	path, err := pathsafe.ResolveExistingWithin(root, rel)
	if err != nil || !inputRegularFile(path) {
		return "", fmt.Errorf("missing workflow file: %s", rel)
	}
	return path, nil
}

func inputRegularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

func inputDirectory(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func workflowRuntimeConfig(cfg *octconfig.Config) (string, error) {
	profile := strings.TrimSpace(os.Getenv("ZHIJI_RUNTIME_PROFILE"))
	switch profile {
	case "":
		profile = "16C"
	case "local", "16C", "32C":
	default:
		return "", errors.New("ZHIJI_RUNTIME_PROFILE must be local, 16C or 32C")
	}
	path, err := workflowFile(cfg.Task.TemplateDir, filepath.Join("conf", "runtime."+profile+".json"))
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	var settings map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &settings) != nil || settings == nil {
		return "", errors.New("invalid workflow runtime configuration")
	}
	return path, nil
}

type inputReference struct {
	assembly, fasta, cache, bundle string
}

func resolveInputReference(cfg *octconfig.Config, genome string, useHG19 bool) (inputReference, error) {
	var ref inputReference
	assembly, err := upload.NormalizeReferenceGenome(genome)
	if err != nil {
		return ref, err
	}
	ref.assembly = assembly
	root := strings.TrimSpace(cfg.Task.ReferenceDir)
	if root == "" {
		return ref, errors.New("WORKFLOW_REFERENCE_DIR is required")
	}
	root, err = filepath.Abs(root)
	if err != nil || !inputDirectory(root) {
		return ref, errors.New("workflow reference directory is unavailable")
	}
	// Both a shared reference directory and separate hg19/hg38 trees are supported.
	dirName := "hg19"
	fastaOverride := cfg.IGV.HG19.FASTAPath
	if assembly == "GRCh38" {
		dirName = "hg38"
		fastaOverride = cfg.IGV.HG38.FASTAPath
	}
	name := "Homo_sapiens." + assembly + ".dna.primary_assembly.fa"
	subdir := filepath.Join(root, dirName)
	if inputRegularFile(filepath.Join(subdir, name)) {
		root = subdir
	}
	ref.fasta = filepath.Join(root, name)
	if fastaOverride != "" {
		ref.fasta, err = filepath.Abs(fastaOverride)
		if err != nil {
			return ref, errors.New("invalid FASTA override")
		}
	}
	if !inputRegularFile(ref.fasta) || !inputRegularFile(ref.fasta+".fai") {
		return ref, fmt.Errorf("%s reference FASTA or index unavailable", assembly)
	}
	ref.cache = filepath.Join(root, "vep")
	ref.bundle = filepath.Join(root, "schema_bundle")
	if !inputDirectory(ref.cache) || !inputDirectory(ref.bundle) {
		return ref, fmt.Errorf("%s requires vep and schema_bundle directories", assembly)
	}
	if assembly == "GRCh37" && useHG19 {
		for _, base := range []string{"hg19_gnomad.v4.1.filtered.vcf.gz", "hg19_mskcc_hotspot.v2.vcf.gz"} {
			path := filepath.Join(ref.bundle, base)
			if !inputRegularFile(path) || !inputRegularFile(path+".tbi") {
				return ref, fmt.Errorf("schema_bundle/%s or its index is unavailable", base)
			}
		}
	}
	return ref, nil
}

func (m taskMatches) workflowInputs(cfg *octconfig.Config, taskUUID string) (map[string]any, error) {
	profile, err := workflowRuntimeConfig(cfg)
	if err != nil {
		return nil, err
	}
	prefix := m.entry.Workflow + "."
	values := map[string]any{prefix + "prefix": taskUUID, prefix + "runtime_config": profile}
	if m.entry.Template == "tumor_paired" {
		values[prefix+"normal"] = taskUUID + ".normal"
	}
	useHG19 := m.entry.Template != "vcf2anno"
	if m.entry.Template == "vcf2anno" {
		sample, err := inputOption(m.options, "vcf_sample_name")
		if err != nil {
			return nil, err
		}
		if sample != "" {
			if !inputSampleName.MatchString(sample) {
				return nil, errors.New("invalid VCF sample name")
			}
			values[prefix+"sample_name"] = sample
		}
	} else {
		for _, option := range []string{"use_hg19_snv_resources", "relaxed_snv_candidates"} {
			if raw, exists := m.options[option]; exists {
				b, ok := raw.(bool)
				if !ok {
					return nil, fmt.Errorf("%s must be a boolean", option)
				}
				values[prefix+option] = b
				if option == "use_hg19_snv_resources" {
					useHG19 = b
				}
			}
		}
	}
	ref, err := resolveInputReference(cfg, m.entry.ReferenceGenome, useHG19)
	if err != nil {
		return nil, err
	}
	values[prefix+"assembly"] = ref.assembly
	values[prefix+"fasta"] = ref.fasta
	// schema-somatic uses basename(fasta) relative to the mounted ref_dir.
	values[prefix+"ref_dir"] = filepath.Dir(ref.fasta)
	values[prefix+"cache_dir"] = ref.cache
	values[prefix+"schema_bundle"] = ref.bundle
	for role, a := range m.assets {
		path, err := localInputFile(cfg.Storage.LocalDir, a)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", role, err)
		}
		values[prefix+role] = path
	}
	return values, nil
}

// ResolveTaskInputs is run immediately before execution. Re-match files that
// arrived during waiting_for_data, and persist their associations atomically.
func ResolveTaskInputs(ctx context.Context, deps *octapp.CoreDeps, task *coremodel.Task) (workflow.Entry, map[string]any, error) {
	m, err := resolveTaskMatches(ctx, deps, task)
	if err != nil {
		return m.entry, nil, err
	}
	values, err := m.workflowInputs(deps.Config, task.UUID)
	if err != nil {
		return m.entry, nil, err
	}
	err = deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return BindTaskAssets(tx, task, m.assets)
	})
	if err != nil {
		return m.entry, nil, err
	}
	return m.entry, values, nil
}
