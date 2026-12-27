package config

import (
	"testing"

	octconfig "github.com/SchemaBio/Octopus/pkg/config"
)

func TestLocalRetentionStartup(t *testing.T) {
	for key, value := range map[string]string{
		"STORAGE_PROVIDER": "local", "DEPLOYMENT_EDITION": "opensource", "SERVER_MODE": "debug",
		"DATA_RETENTION_DAYS": "30", "BAM_RETENTION_DAYS": "7", "RETENTION_BACKUP_POLICY_VERIFIED": "true",
		"ZHIJI_LOCAL_UPLOAD_CLEANUP_ENABLED": "true", "ZHIJI_LOCAL_BAM_CLEANUP_ENABLED": "true",
	} {
		t.Setenv(key, value)
	}
	cfg := Load()
	if !cfg.RetentionBackupPolicyVerified || cfg.Storage.BAMRetentionDays != 7 || cfg.Storage.RetentionDays != 30 || cfg.Storage.Provider != "local" || cfg.IsSaaS() {
		t.Fatal("invalid local retention configuration")
	}
	if err := octconfig.ValidateStartup(cfg); err != nil {
		t.Fatal(err)
	}
}
