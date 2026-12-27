package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
)

// Calendar days in UTC; zero or negative values disable automatic expiry.
func RetentionDeadline(start time.Time, days int) *time.Time {
	if start.IsZero() || days <= 0 || days > 36500 {
		return nil
	}
	deadline := start.UTC().AddDate(0, 0, days)
	return &deadline
}

func BAMDeadline(t *coremodel.Task, days int) *time.Time {
	start := t.ResultImportedAt
	if start == nil {
		start = t.FinishedAt
	}
	if start == nil {
		return nil
	}
	return RetentionDeadline(*start, days)
}

// PurgeBAM is called under the current task row lock. Only the two registered
// alignments and their sidecars under this managed attempt are eligible.
func PurgeBAM(base string, t *coremodel.Task, days int, now time.Time, payload string) error {
	deadline := BAMDeadline(t, days)
	if t.Origin != runtimeOrigin || deadline == nil || now.Before(*deadline) || t.ResultImportStatus != coremodel.ResultImportStatusSuccess ||
		(t.Status != coremodel.TaskStatusCompleted && t.Status != coremodel.TaskStatusPendingInterpretation) {
		return nil
	}
	var manifest struct {
		Tracks []struct{ ID, Format, FilePath, IndexPath string }
	}
	if err := json.Unmarshal([]byte(payload), &manifest); err != nil {
		return err
	}
	dir, err := runtimeDirectory(base, t, false)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var pending []string
	for _, track := range manifest.Tracks {
		if (track.ID != "tumor-bam" && track.ID != "normal-bam") || track.Format != "bam" {
			continue
		}
		if filepath.Ext(track.FilePath) != ".bam" {
			return errors.New("unexpected alignment path")
		}
		for _, path := range []string{track.FilePath, track.IndexPath} {
			if path == "" {
				continue
			}
			if path != track.FilePath {
				ext := filepath.Ext(path)
				if (ext != ".bai" && ext != ".csi") || (path != track.FilePath+ext && path != strings.TrimSuffix(track.FilePath, ".bam")+ext) {
					return errors.New("unexpected alignment index")
				}
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil || !filepath.IsLocal(rel) {
				return errors.New("alignment outside active attempt")
			}
			info, err := root.Lstat(rel)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || !info.Mode().IsRegular() {
				return errors.New("unsafe alignment file")
			}
			pending = append(pending, rel)
		}
	}
	for _, rel := range pending {
		if err := root.Remove(rel); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
