package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestDefaultConfigAndNormalize(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.AutoCleanThresholdPercent != 80 {
		t.Fatalf("expected default auto clean threshold 80, got %d", cfg.AutoCleanThresholdPercent)
	}
	if cfg.AlertFreeThresholdPercent != 15 {
		t.Fatalf("expected default alert free threshold 15, got %d", cfg.AlertFreeThresholdPercent)
	}
	if cfg.AlertCooldownMinutes != 10 {
		t.Fatalf("expected default alert cooldown 10, got %d", cfg.AlertCooldownMinutes)
	}
	if !cfg.RespectFullscreen {
		t.Fatalf("expected respect fullscreen default true")
	}

	bad := Config{
		AutoCleanThresholdPercent: 10,
		AlertFreeThresholdPercent: 90,
		AutoCleanCooldownSeconds:  5,
		AlertCooldownMinutes:      0,
		PollIntervalSeconds:       999,
		WhitelistApps:             []string{" Chrome ", "chrome", "", "VS Code", "  "},
	}
	bad.Normalize()

	if bad.AutoCleanThresholdPercent != 50 {
		t.Fatalf("expected min clamp 50, got %d", bad.AutoCleanThresholdPercent)
	}
	if bad.AlertFreeThresholdPercent != 50 {
		t.Fatalf("expected max clamp 50, got %d", bad.AlertFreeThresholdPercent)
	}
	if bad.AutoCleanCooldownSeconds != 30 {
		t.Fatalf("expected min cooldown 30s, got %d", bad.AutoCleanCooldownSeconds)
	}
	if bad.AlertCooldownMinutes != 1 {
		t.Fatalf("expected min alert cooldown 1m, got %d", bad.AlertCooldownMinutes)
	}
	if bad.PollIntervalSeconds != 30 {
		t.Fatalf("expected max poll interval 30s, got %d", bad.PollIntervalSeconds)
	}
	wantWL := []string{"Chrome", "VS Code"}
	if !reflect.DeepEqual(bad.WhitelistApps, wantWL) {
		t.Fatalf("expected whitelist %v, got %v", wantWL, bad.WhitelistApps)
	}
}

func TestSaveAndLoadFrom(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "MemoryGuard", "config.json")

	// 文件不存在时应返回默认配置
	loaded, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom missing file returned err: %v", err)
	}
	if loaded.AutoCleanThresholdPercent != 80 {
		t.Fatalf("expected default threshold 80, got %d", loaded.AutoCleanThresholdPercent)
	}

	custom := DefaultConfig()
	custom.AutoCleanThresholdPercent = 78
	custom.AlertFreeThresholdPercent = 20
	custom.AlertCooldownMinutes = 15
	custom.DeepCleanMode = true
	custom.StartOnBoot = true
	custom.WhitelistApps = []string{"Spotify", "spotify", "WeChat"}

	if err := SaveTo(path, custom); err != nil {
		t.Fatalf("SaveTo failed: %v", err)
	}

	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom saved file failed: %v", err)
	}
	if got.AutoCleanThresholdPercent != 78 || got.AlertFreeThresholdPercent != 20 || got.AlertCooldownMinutes != 15 {
		t.Fatalf("unexpected numeric config: %+v", got)
	}
	if !got.DeepCleanMode || !got.StartOnBoot {
		t.Fatalf("unexpected boolean config: %+v", got)
	}
	wantWL := []string{"Spotify", "WeChat"}
	if !reflect.DeepEqual(got.WhitelistApps, wantWL) {
		t.Fatalf("expected whitelist %v, got %v", wantWL, got.WhitelistApps)
	}
}
