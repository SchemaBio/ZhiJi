package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/pathsafe"
	"github.com/SchemaBio/Octopus/pkg/upload"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrWaitingData means a missing upload may still arrive. Invalid, ambiguous or
// deleted inputs require intervention rather than an endless retry loop.
var ErrWaitingData = errors.New("waiting for sequencing data")

// Sample names become filenames and are interpolated into WDL command blocks.
var inputSampleName = regexp.MustCompile("^[\\p{L}\\p{N}_][\\p{L}\\p{N}_.-]{0,99}$")

type taskMatches struct {
	entry         workflow.Entry
	tumor, normal model.Sample
	assets        map[string]coremodel.DataAsset
	options       map[string]any
}

type inputSlot struct {
	role       string
	readType   coremodel.ReadType
	internalID string
}

func (m taskMatches) slots() []inputSlot {
	var result []inputSlot
	if m.entry.Template == "vcf2anno" {
		result = append(result, inputSlot{"vcf", coremodel.ReadTypeVCF, m.tumor.InternalID})
	} else {
		result = append(result, inputSlot{"read_1", coremodel.ReadTypeRead1, m.tumor.InternalID}, inputSlot{"read_2", coremodel.ReadTypeRead2, m.tumor.InternalID})
		if m.entry.Template == "tumor_paired" {
			result = append(result, inputSlot{"normal_1", coremodel.ReadTypeRead1, m.normal.InternalID}, inputSlot{"normal_2", coremodel.ReadTypeRead2, m.normal.InternalID})
		}
		result = append(result, inputSlot{"bed", coremodel.ReadTypeBed, ""})
	}
	return result
}

func inputOption(options map[string]any, key string) (string, error) {
	value, ok := options[key]
	if !ok || value == nil {
		return "", nil
	}
	raw, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return strings.TrimSpace(raw), nil
}

func inputSample(db *gorm.DB, org, id string) (model.Sample, error) {
	var s model.Sample
	if id == "" {
		return s, errors.New("sample ID is required")
	}
	q := db.Where("external_org_id = ?", org)
	err := q.Session(&gorm.Session{}).Where("uuid = ?", id).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return s, errors.New("sample not found")
	}
	if err != nil {
		return s, err
	}
	if !inputSampleName.MatchString(s.InternalID) {
		return s, errors.New("sample identifier must start with a letter, digit or underscore and contain only letters, digits, underscores, dots or hyphens")
	}
	if s.ExpiresAt != nil && !s.ExpiresAt.After(time.Now()) {
		return s, errors.New("sample expired")
	}
	var count int64
	if err := q.Model(&model.Sample{}).Where("internal_id = ?", s.InternalID).Count(&count).Error; err != nil {
		return s, err
	}
	if count != 1 {
		return s, errors.New("multiple samples share an internal ID; cannot match files uniquely")
	}
	return s, nil
}

func resolveTaskMatches(ctx context.Context, deps *octapp.CoreDeps, task *coremodel.Task) (taskMatches, error) {
	m := taskMatches{assets: map[string]coremodel.DataAsset{}}
	if task == nil || deps == nil || deps.Config == nil || deps.DB == nil {
		return m, errors.New("missing task or data source")
	}
	if deps.Config.IsSaaS() && task.ExternalOrgID == "" {
		return m, errors.New("missing organization scope")
	}
	var ok bool
	m.entry, ok = workflow.Lookup(task.Pipeline)
	if !ok || m.entry.Planned || m.entry.ID != task.Pipeline || m.entry.Template != task.Template {
		return m, errors.New("unsupported workflow or mismatched pipeline")
	}
	if task.InputJSON != "" && json.Unmarshal([]byte(task.InputJSON), &m.options) != nil {
		return m, errors.New("invalid task inputs")
	}
	db := deps.DB.WithContext(ctx)
	var err error
	m.tumor, err = inputSample(db, task.ExternalOrgID, task.SampleID)
	if err != nil {
		return m, fmt.Errorf("tumor: %w", err)
	}
	if task.InternalID != "" && task.InternalID != m.tumor.InternalID {
		return m, errors.New("tumor identifier no longer matches sample")
	}
	normalID, err := inputOption(m.options, "normal_sample_id")
	if err != nil {
		return m, err
	}
	normalName, err := inputOption(m.options, "normal_sample_internal_id")
	if err != nil {
		return m, err
	}
	if m.entry.Template == "tumor_paired" {
		if normalID == "" {
			normalID = m.tumor.NormalSampleID
		}
		m.normal, err = inputSample(db, task.ExternalOrgID, normalID)
		if err != nil {
			return m, fmt.Errorf("normal: %w", err)
		}
		if m.normal.UUID == m.tumor.UUID || m.normal.InternalID == m.tumor.InternalID {
			return m, errors.New("tumor and normal must be different samples")
		}
		if normalName != "" && normalName != m.normal.InternalID {
			return m, errors.New("normal identifier no longer matches sample")
		}
	} else if normalID != "" || normalName != "" {
		return m, errors.New("normal sample is only allowed for paired workflows")
	}

	// A task keeps its initial file association across retries and later uploads.
	bound := map[string]uint{}
	if task.UUID != "" {
		var rows []coremodel.TaskDataAsset
		if err := db.Where("task_uuid = ? AND input_index = 0", task.UUID).Find(&rows).Error; err != nil {
			return m, err
		}
		for _, row := range rows {
			bound[row.InputRole] = row.AssetID
		}
	}
	var waiting []string
	for _, slot := range m.slots() {
		explicit, err := inputOption(m.options, slot.role+"_asset_id")
		if err != nil {
			return m, err
		}
		if bound[slot.role] == 0 && explicit == "" && (slot.readType == coremodel.ReadTypeRead1 || slot.readType == coremodel.ReadTypeRead2) {
			sample := m.tumor
			if strings.HasPrefix(slot.role, "normal_") {
				sample = m.normal
			}
			if sample.MatchDisabled {
				waiting = append(waiting, slot.role)
				continue
			}
			explicit = sample.Read1AssetID
			if slot.readType == coremodel.ReadTypeRead2 {
				explicit = sample.Read2AssetID
			}
		}
		// These local FASTQ workflows always run CNV. Neither the paired
		// workflow nor the single-sample launcher supplies precomputed bins.
		if slot.role == "bed" && explicit == "" && bound[slot.role] == 0 {
			return m, errors.New("select a matching target BED (bed_asset_id) for CNV analysis")
		}
		if slot.role == "vcf" && explicit == "" && bound[slot.role] == 0 {
			return m, errors.New("vcf_asset_id is required")
		}
		a, err := matchInputAsset(db, task.ExternalOrgID, m.entry.ReferenceGenome, slot, explicit, bound[slot.role])
		if errors.Is(err, ErrWaitingData) {
			waiting = append(waiting, slot.role)
			continue
		}
		if err != nil {
			return m, fmt.Errorf("%s: %w", slot.role, err)
		}
		if _, err := localInputFile(deps.Config.Storage.LocalDir, a); err != nil {
			return m, fmt.Errorf("%s: %w", slot.role, err)
		}
		m.assets[slot.role] = a
	}
	if err := checkAssetPairs(m.assets); err != nil {
		return m, err
	}
	if len(waiting) > 0 {
		return m, fmt.Errorf("%w: %s", ErrWaitingData, strings.Join(waiting, ", "))
	}
	return m, nil
}

// ResolveTaskAssets is side-effect free. A partially uploaded task can reserve
// its known files while waiting for the other read or the matched normal.
func ResolveTaskAssets(ctx context.Context, deps *octapp.CoreDeps, task *coremodel.Task) (workflow.Entry, map[string]coremodel.DataAsset, error) {
	m, err := resolveTaskMatches(ctx, deps, task)
	if err == nil || errors.Is(err, ErrWaitingData) {
		// Reject invalid options and missing optional resources even if the
		// corresponding reads have not arrived yet.
		if _, validationErr := m.workflowInputs(deps.Config, task.UUID); validationErr != nil {
			return m.entry, nil, validationErr
		}
	}
	return m.entry, m.assets, err
}

func matchInputAsset(db *gorm.DB, org, genome string, slot inputSlot, explicit string, boundID uint) (coremodel.DataAsset, error) {
	var a coremodel.DataAsset
	q := db.Where("external_org_id = ? AND read_type = ? AND provider = ?", org, slot.readType, coremodel.UploadProviderLocal)
	if boundID != 0 {
		q = q.Where("id = ?", boundID)
	}
	if explicit != "" {
		q = q.Where("uuid = ?", explicit)
	}
	if boundID != 0 || explicit != "" {
		err := q.First(&a).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return a, errors.New("selected file not found or incompatible read type")
		}
		if err != nil {
			return a, err
		}
		if slot.internalID != "" && a.InternalID != slot.internalID && !(slot.readType == coremodel.ReadTypeVCF && a.InternalID == "") {
			return a, errors.New("file belongs to a different sample")
		}
		if a.Status == coremodel.FileStatusPending || a.Status == coremodel.FileStatusUploading || a.Status == coremodel.FileStatusCompleted && a.ValidationStatus == "pending" {
			return a, ErrWaitingData
		}
	} else {
		var eligible []coremodel.DataAsset
		if err := q.Where("internal_id = ? AND status = ? AND validation_status = ? AND (expires_at IS NULL OR expires_at > ?)", slot.internalID, coremodel.FileStatusCompleted, "valid", time.Now()).Limit(2).Find(&eligible).Error; err != nil {
			return a, err
		}
		if len(eligible) == 0 {
			return a, ErrWaitingData
		}
		if len(eligible) > 1 {
			return a, errors.New("multiple matching files; specify an asset ID")
		}
		a = eligible[0]
	}
	if err := checkInputStatus(a); err != nil {
		return a, err
	}
	if a.ReferenceGenome != "" || a.ReadType == coremodel.ReadTypeBed {
		expected, err := upload.NormalizeReferenceGenome(genome)
		actual, actualErr := upload.NormalizeReferenceGenome(a.ReferenceGenome)
		if err != nil || actualErr != nil || actual != expected {
			return a, errors.New("reference genome mismatch")
		}
	}
	return a, nil
}

func checkInputStatus(a coremodel.DataAsset) error {
	if a.Provider != coremodel.UploadProviderLocal {
		return errors.New("workflow requires a local data asset")
	}
	if a.Status != coremodel.FileStatusCompleted || a.ValidationStatus != "valid" {
		return errors.New("asset is unavailable or unvalidated")
	}
	if a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now()) {
		return errors.New("asset expired")
	}
	return nil
}

func checkAssetPairs(assets map[string]coremodel.DataAsset) error {
	seen := map[uint]bool{}
	for _, a := range assets {
		if seen[a.ID] {
			return errors.New("a file cannot fill two input roles")
		}
		seen[a.ID] = true
	}
	for _, prefix := range []string{"read_", "normal_"} {
		one, two := assets[prefix+"1"].LocalImportPairID, assets[prefix+"2"].LocalImportPairID
		if assets[prefix+"1"].ID != 0 && assets[prefix+"2"].ID != 0 && ((one == nil) != (two == nil) || one != nil && *one != *two) {
			return errors.New("read 1 and read 2 are from different upload pairs")
		}
	}
	return nil
}

func localInputFile(root string, a coremodel.DataAsset) (string, error) {
	if strings.TrimSpace(root) == "" || !filepath.IsLocal(a.StorageKey) {
		return "", errors.New("invalid asset location")
	}
	path, err := pathsafe.ResolveExistingWithin(root, a.StorageKey)
	if err != nil {
		return "", errors.New("asset path is missing or outside local storage")
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 || (a.FileSize > 0 && st.Size() != a.FileSize) {
		return "", errors.New("asset size changed or file unavailable")
	}
	return path, nil
}

// BindTaskAssets must run in the task transaction. Re-read and lock files in a
// fixed order so concurrent task creation and deletion cannot swap references.
func BindTaskAssets(tx *gorm.DB, task *coremodel.Task, assets map[string]coremodel.DataAsset) error {
	if len(assets) == 0 {
		return nil
	}
	if tx == nil || task == nil || task.UUID == "" {
		return errors.New("missing task binding")
	}
	if err := checkAssetPairs(assets); err != nil {
		return err
	}
	roles := make([]string, 0, len(assets))
	for role := range assets {
		roles = append(roles, role)
	}
	sort.Slice(roles, func(i, j int) bool { return assets[roles[i]].ID < assets[roles[j]].ID })
	for _, role := range roles {
		a := assets[role]
		var current coremodel.DataAsset
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND external_org_id = ?", a.ID, task.ExternalOrgID).First(&current).Error; err != nil {
			return err
		}
		if err := checkInputStatus(current); err != nil {
			return err
		}
		if current.UUID != a.UUID || current.ReadType != a.ReadType || current.InternalID != a.InternalID || current.StorageKey != a.StorageKey || current.FileSize != a.FileSize || current.ReferenceGenome != a.ReferenceGenome || current.ValidationSHA256 != a.ValidationSHA256 {
			return errors.New("data asset changed during task submission")
		}
		link := coremodel.TaskDataAsset{TaskUUID: task.UUID, AssetID: a.ID, InputRole: role, InputIndex: 0}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&link)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			var old coremodel.TaskDataAsset
			if err := tx.Where("task_uuid = ? AND input_role = ? AND input_index = 0", task.UUID, role).First(&old).Error; err != nil {
				return err
			}
			if old.AssetID != a.ID {
				return errors.New("task input is already bound to another file")
			}
		}
	}
	return nil
}
