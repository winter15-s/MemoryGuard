package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Config 保存 MemoryGuard 的所有用户可调配置项。
type Config struct {
	// AutoCleanThresholdPercent 当系统内存使用率 >= 该值时，静默执行无损内存释放（默认 80）。
	AutoCleanThresholdPercent int `json:"auto_clean_threshold_percent"`
	// AlertFreeThresholdPercent 当释放后可用内存余量 <= 该值时，弹出提醒窗口（默认 15，即占用 >= 85%）。
	AlertFreeThresholdPercent int `json:"alert_free_threshold_percent"`
	// AutoCleanCooldownSeconds 两次静默自动释放之间的最小间隔秒数（默认 180 秒）。
	AutoCleanCooldownSeconds int `json:"auto_clean_cooldown_seconds"`
	// AlertCooldownMinutes 点击关闭弹窗后，不再重复弹窗的冷却分钟数（默认 10 分钟）。
	AlertCooldownMinutes int `json:"alert_cooldown_minutes"`
	// PollIntervalSeconds 后台采样内存的周期秒数（默认 2 秒）。
	PollIntervalSeconds int `json:"poll_interval_seconds"`
	// RespectFullscreen 检测到全屏游戏或演示模式时是否延后弹窗（默认 true）。
	RespectFullscreen bool `json:"respect_fullscreen"`
	// DeepCleanMode 是否启用深度清理模式（管理员权限，额外清理系统 Standby List）。
	DeepCleanMode bool `json:"deep_clean_mode"`
	// StartOnBoot 是否随 Windows 登录自动启动。
	StartOnBoot bool `json:"start_on_boot"`
	// WhitelistApps 用户自定义白名单（应用显示名或进程名，忽略大小写，不展示在提醒列表中）。
	WhitelistApps []string `json:"whitelist_apps"`
}

// DefaultConfig 返回推荐默认配置。
func DefaultConfig() Config {
	return Config{
		AutoCleanThresholdPercent: 80,
		AlertFreeThresholdPercent: 15,
		AutoCleanCooldownSeconds:  180,
		AlertCooldownMinutes:      10,
		PollIntervalSeconds:       2,
		RespectFullscreen:         true,
		DeepCleanMode:             false,
		StartOnBoot:               false,
		WhitelistApps:             []string{},
	}
}

// Normalize 对配置项进行范围裁剪、清洗和去重，确保始终合法。
func (c *Config) Normalize() {
	if c.AutoCleanThresholdPercent < 50 {
		c.AutoCleanThresholdPercent = 50
	} else if c.AutoCleanThresholdPercent > 95 {
		c.AutoCleanThresholdPercent = 95
	}

	if c.AlertFreeThresholdPercent < 5 {
		c.AlertFreeThresholdPercent = 5
	} else if c.AlertFreeThresholdPercent > 50 {
		c.AlertFreeThresholdPercent = 50
	}

	if c.AutoCleanCooldownSeconds < 30 {
		c.AutoCleanCooldownSeconds = 30
	} else if c.AutoCleanCooldownSeconds > 3600 {
		c.AutoCleanCooldownSeconds = 3600
	}

	if c.AlertCooldownMinutes < 1 {
		c.AlertCooldownMinutes = 1
	} else if c.AlertCooldownMinutes > 240 {
		c.AlertCooldownMinutes = 240
	}

	if c.PollIntervalSeconds < 1 {
		c.PollIntervalSeconds = 1
	} else if c.PollIntervalSeconds > 30 {
		c.PollIntervalSeconds = 30
	}

	seen := make(map[string]struct{}, len(c.WhitelistApps))
	cleaned := make([]string, 0, len(c.WhitelistApps))
	for _, raw := range c.WhitelistApps {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, name)
	}
	c.WhitelistApps = cleaned
}

// AlertUsedThresholdPercent 返回触发弹窗对应的内存使用率下限（例如余量 <= 15% 等价于占用 >= 85%）。
func (c Config) AlertUsedThresholdPercent() float64 {
	return float64(100 - c.AlertFreeThresholdPercent)
}

// DefaultPath 返回默认配置文件路径：%APPDATA%\MemoryGuard\config.json。
func DefaultPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "MemoryGuard", "config.json"), nil
}

// Load 从默认路径读取配置；文件不存在时返回默认配置。
func Load() (Config, error) {
	p, err := DefaultPath()
	if err != nil {
		return DefaultConfig(), err
	}
	return LoadFrom(p)
}

// LoadFrom 从指定路径加载配置；若文件不存在则返回默认配置且不报错。
func LoadFrom(path string) (Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig(), err
	}
	cfg.Normalize()
	return cfg, nil
}

// Save 将配置写入默认路径。
func Save(cfg Config) error {
	p, err := DefaultPath()
	if err != nil {
		return err
	}
	return SaveTo(p, cfg)
}

// SaveTo 将配置原子化写入指定路径。
func SaveTo(path string, cfg Config) error {
	cfg.Normalize()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
