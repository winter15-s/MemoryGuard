package monitor

import (
	"testing"
	"time"

	"memory-tool/internal/config"
	"memory-tool/internal/sysmem"
)

func makeStats(usedPct float64) sysmem.MemoryStats {
	const total = 32 * 1024 * 1024 * 1024
	used := uint64(float64(total) * usedPct / 100.0)
	avail := total - used
	return sysmem.MemoryStats{
		TotalBytes:     total,
		AvailableBytes: avail,
		UsedBytes:      used,
		UsedPercent:    usedPct,
		FreePercent:    100.0 - usedPct,
		MemoryLoad:     uint32(usedPct),
	}
}

func TestTieredAutoCleanWithoutAlert(t *testing.T) {
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.Local)
	current := makeStats(82.0) // >= 80% 触发自动释放，但余量 18% > 15% 不应弹窗
	cleanCount := 0
	alertCount := 0

	eng := NewEngine(config.DefaultConfig(), Deps{
		ReadMemory: func() (sysmem.MemoryStats, error) { return current, nil },
		ListTopApps: func(wl []string, limit int) ([]sysmem.AppMemoryUsage, error) {
			return []sysmem.AppMemoryUsage{{Name: "Blender", MemoryBytes: 10 << 30}}, nil
		},
		CleanMemory: func(deep bool) (sysmem.CleanResult, error) {
			cleanCount++
			current = makeStats(74.0)
			return sysmem.CleanResult{Before: makeStats(82.0), After: current, FreedBytes: 2 << 30}, nil
		},
		IsFullscreen:  func() bool { return false },
		Now:           func() time.Time { return now },
		PostCleanWait: func() {},
	}, Callbacks{
		OnAlertTriggered: func(p AlertPayload) { alertCount++ },
	})

	eng.EvaluateStep()

	if cleanCount != 1 {
		t.Fatalf("expected 1 silent clean, got %d", cleanCount)
	}
	if alertCount != 0 {
		t.Fatalf("expected 0 alerts when usage drops below threshold, got %d", alertCount)
	}
}

func TestAutoCleanRecoversHighUsagePreventsAlert(t *testing.T) {
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.Local)
	current := makeStats(88.0) // 初始余量 12% <= 15%，但先释放后恢复到 79%（余量 21%）
	cleanCount := 0
	alertCount := 0

	eng := NewEngine(config.DefaultConfig(), Deps{
		ReadMemory: func() (sysmem.MemoryStats, error) { return current, nil },
		ListTopApps: func(wl []string, limit int) ([]sysmem.AppMemoryUsage, error) {
			return nil, nil
		},
		CleanMemory: func(deep bool) (sysmem.CleanResult, error) {
			cleanCount++
			current = makeStats(79.0)
			return sysmem.CleanResult{Before: makeStats(88.0), After: current, FreedBytes: 3 << 30}, nil
		},
		IsFullscreen:  func() bool { return false },
		Now:           func() time.Time { return now },
		PostCleanWait: func() {},
	}, Callbacks{
		OnAlertTriggered: func(p AlertPayload) { alertCount++ },
	})

	eng.EvaluateStep()

	if cleanCount != 1 {
		t.Fatalf("expected 1 auto clean, got %d", cleanCount)
	}
	if alertCount != 0 {
		t.Fatalf("expected 0 alerts after clean recovered free memory to 21%%, got %d", alertCount)
	}
}

func TestAlertTriggersAndRespectsCooldownAndFullscreen(t *testing.T) {
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.Local)
	current := makeStats(87.0) // 释放后仍为 86%（余量 14% <= 15%）
	fullscreen := false
	alertCount := 0
	var lastPayload AlertPayload

	eng := NewEngine(config.DefaultConfig(), Deps{
		ReadMemory: func() (sysmem.MemoryStats, error) { return current, nil },
		ListTopApps: func(wl []string, limit int) ([]sysmem.AppMemoryUsage, error) {
			return []sysmem.AppMemoryUsage{
				{Name: "Blender", MemoryBytes: 23 << 30},
				{Name: "ChatGPT", MemoryBytes: 8 << 30},
			}, nil
		},
		CleanMemory: func(deep bool) (sysmem.CleanResult, error) {
			current = makeStats(86.0)
			return sysmem.CleanResult{Before: makeStats(87.0), After: current, FreedBytes: 300 << 20}, nil
		},
		IsFullscreen:  func() bool { return fullscreen },
		Now:           func() time.Time { return now },
		PostCleanWait: func() {},
	}, Callbacks{
		OnAlertTriggered: func(p AlertPayload) {
			alertCount++
			lastPayload = p
		},
	})

	// 1. 首次触发释放并弹窗
	eng.EvaluateStep()
	if alertCount != 1 {
		t.Fatalf("expected 1 alert, got %d", alertCount)
	}
	if len(lastPayload.TopApps) != 2 || lastPayload.Manual {
		t.Fatalf("unexpected alert payload: %+v", lastPayload)
	}

	// 2. 用户点击关闭，进入 10 分钟冷却期
	eng.MarkAlertDismissed()
	now = now.Add(5 * time.Minute)
	eng.EvaluateStep()
	if alertCount != 1 {
		t.Fatalf("expected no alert during 10m cooldown, got %d", alertCount)
	}

	// 3. 冷却结束，但处于全屏演示模式，不弹窗
	fullscreen = true
	now = now.Add(6 * time.Minute)
	eng.EvaluateStep()
	if alertCount != 1 {
		t.Fatalf("expected no alert while fullscreen is active, got %d", alertCount)
	}

	// 4. 退出全屏后立刻弹窗
	fullscreen = false
	eng.EvaluateStep()
	if alertCount != 2 {
		t.Fatalf("expected alert after leaving fullscreen, got %d", alertCount)
	}

	// 5. 手动暂停提醒 30 分钟
	eng.Snooze(30 * time.Minute)
	now = now.Add(20 * time.Minute)
	eng.EvaluateStep()
	if alertCount != 2 {
		t.Fatalf("expected no alert during snooze, got %d", alertCount)
	}
	now = now.Add(15 * time.Minute)
	eng.EvaluateStep()
	if alertCount != 3 {
		t.Fatalf("expected alert after snooze expired, got %d", alertCount)
	}
}
