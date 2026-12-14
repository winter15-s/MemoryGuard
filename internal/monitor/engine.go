package monitor

import (
	"context"
	"sync"
	"time"

	"memory-tool/internal/config"
	"memory-tool/internal/sysmem"
)

// AlertPayload 封装传递给警告弹窗的实时数据快照。
type AlertPayload struct {
	Stats         sysmem.MemoryStats
	TopApps       []sysmem.AppMemoryUsage
	LastAutoClean *sysmem.CleanResult
	Manual        bool // true 表示用户手动打开（非紧急告警）
}

// Callbacks 定义监控引擎向 UI 层派发的事件回调。
type Callbacks struct {
	OnStatsUpdated   func(stats sysmem.MemoryStats)
	OnAutoCleaned    func(res sysmem.CleanResult)
	OnAlertTriggered func(payload AlertPayload)
	IsAlertVisible   func() bool
}

// Deps 封装可注入的底层依赖，便于单元测试。
type Deps struct {
	ReadMemory   func() (sysmem.MemoryStats, error)
	ListTopApps  func(whitelist []string, limit int) ([]sysmem.AppMemoryUsage, error)
	CleanMemory  func(deepClean bool) (sysmem.CleanResult, error)
	IsFullscreen func() bool
	Now          func() time.Time
	PostCleanWait func()
}

// Engine 负责后台周期采样、阶梯触发自动无损释放以及弹窗防打扰冷却控制。
type Engine struct {
	mu                 sync.RWMutex
	cfg                config.Config
	deps               Deps
	cb                 Callbacks
	lastStats          sysmem.MemoryStats
	lastAutoCleanAt    time.Time
	lastAutoCleanRes   *sysmem.CleanResult
	alertCooldownUntil time.Time
	snoozedUntil       time.Time
	cleaning           bool
}

// NewEngine 创建监控引擎实例；未显式指定的依赖自动回退到真实 Windows 实现。
func NewEngine(cfg config.Config, deps Deps, cb Callbacks) *Engine {
	cfg.Normalize()
	if deps.ReadMemory == nil {
		deps.ReadMemory = sysmem.ReadMemoryStats
	}
	if deps.ListTopApps == nil {
		deps.ListTopApps = sysmem.ListTopApps
	}
	if deps.CleanMemory == nil {
		deps.CleanMemory = sysmem.CleanMemory
	}
	if deps.IsFullscreen == nil {
		deps.IsFullscreen = sysmem.IsFullscreenAppActive
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.PostCleanWait == nil {
		deps.PostCleanWait = func() { time.Sleep(1500 * time.Millisecond) }
	}
	return &Engine{
		cfg:  cfg,
		deps: deps,
		cb:   cb,
	}
}

// Run 启动后台轮询循环，直到 ctx 被取消。
func (e *Engine) Run(ctx context.Context) {
	// 启动时立刻采集一次以初始化托盘图标数字
	e.EvaluateStep()

	for {
		e.mu.RLock()
		interval := time.Duration(e.cfg.PollIntervalSeconds) * time.Second
		e.mu.RUnlock()
		if interval < time.Second {
			interval = time.Second
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
			e.EvaluateStep()
		}
	}
}

// EvaluateStep 执行单次采样、阶梯自动释放和弹窗触发评估。
func (e *Engine) EvaluateStep() {
	stats, err := e.deps.ReadMemory()
	if err != nil {
		return
	}

	e.mu.Lock()
	e.lastStats = stats
	cfg := e.cfg
	e.mu.Unlock()

	if e.cb.OnStatsUpdated != nil {
		e.cb.OnStatsUpdated(stats)
	}

	now := e.deps.Now()
	needAutoClean := stats.UsedPercent >= float64(cfg.AutoCleanThresholdPercent) ||
		stats.FreePercent <= float64(cfg.AlertFreeThresholdPercent)

	var justCleaned *sysmem.CleanResult

	if needAutoClean && e.tryBeginAutoClean(now, cfg) {
		res, cleanErr := e.deps.CleanMemory(cfg.DeepCleanMode)
		e.finishAutoClean(e.deps.Now(), res, cleanErr)
		if cleanErr == nil {
			copied := res
			justCleaned = &copied
			if e.cb.OnAutoCleaned != nil {
				e.cb.OnAutoCleaned(res)
			}
			// 等待系统工作集统计收敛后再次评估是否仍需弹窗
			e.deps.PostCleanWait()
			if updated, err := e.deps.ReadMemory(); err == nil {
				stats = updated
				e.mu.Lock()
				e.lastStats = stats
				e.mu.Unlock()
				if e.cb.OnStatsUpdated != nil {
					e.cb.OnStatsUpdated(stats)
				}
			}
		}
	}

	// 检查释放后可用余量是否依然不足
	if stats.FreePercent > float64(cfg.AlertFreeThresholdPercent) {
		return
	}

	// 防打扰闸门判断
	if !e.shouldTriggerAlert(e.deps.Now(), cfg) {
		return
	}

	apps, err := e.deps.ListTopApps(cfg.WhitelistApps, 5)
	if err != nil {
		apps = nil
	}

	if e.cb.OnAlertTriggered != nil {
		e.cb.OnAlertTriggered(AlertPayload{
			Stats:         stats,
			TopApps:       apps,
			LastAutoClean: justCleaned,
			Manual:        false,
		})
	}
}

func (e *Engine) tryBeginAutoClean(now time.Time, cfg config.Config) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cleaning {
		return false
	}
	cooldown := time.Duration(cfg.AutoCleanCooldownSeconds) * time.Second
	if !e.lastAutoCleanAt.IsZero() && now.Sub(e.lastAutoCleanAt) < cooldown {
		return false
	}
	e.cleaning = true
	return true
}

func (e *Engine) finishAutoClean(now time.Time, res sysmem.CleanResult, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cleaning = false
	if err == nil {
		e.lastAutoCleanAt = now
		copied := res
		e.lastAutoCleanRes = &copied
	}
}

func (e *Engine) shouldTriggerAlert(now time.Time, cfg config.Config) bool {
	if e.cb.IsAlertVisible != nil && e.cb.IsAlertVisible() {
		return false
	}
	e.mu.RLock()
	cooldownUntil := e.alertCooldownUntil
	snoozedUntil := e.snoozedUntil
	e.mu.RUnlock()

	if now.Before(cooldownUntil) {
		return false
	}
	if now.Before(snoozedUntil) {
		return false
	}
	if cfg.RespectFullscreen && e.deps.IsFullscreen() {
		return false
	}
	return true
}

// MarkAlertDismissed 在用户关闭警告窗后启动冷却期（默认 10 分钟内不重复弹窗）。
func (e *Engine) MarkAlertDismissed() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.alertCooldownUntil = e.deps.Now().Add(time.Duration(e.cfg.AlertCooldownMinutes) * time.Minute)
}

// Snooze 暂停自动弹窗指定时长。
func (e *Engine) Snooze(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if d <= 0 {
		e.snoozedUntil = time.Time{}
		return
	}
	e.snoozedUntil = e.deps.Now().Add(d)
}

// ResumeAlerts 立即解除手动暂停提醒状态。
func (e *Engine) ResumeAlerts() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.snoozedUntil = time.Time{}
	e.alertCooldownUntil = time.Time{}
}

// IsSnoozed 返回当前是否处于手动暂停提醒期内及恢复时间。
func (e *Engine) IsSnoozed() (bool, time.Time) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.snoozedUntil.IsZero() {
		return false, time.Time{}
	}
	if e.deps.Now().Before(e.snoozedUntil) {
		return true, e.snoozedUntil
	}
	return false, time.Time{}
}

// TriggerManualClean 供托盘菜单或弹窗“一键释放”立即执行无损内存释放。
func (e *Engine) TriggerManualClean() (sysmem.CleanResult, error) {
	e.mu.Lock()
	if e.cleaning {
		e.mu.Unlock()
		return sysmem.CleanResult{}, nil
	}
	e.cleaning = true
	deepClean := e.cfg.DeepCleanMode
	e.mu.Unlock()

	res, err := e.deps.CleanMemory(deepClean)

	e.mu.Lock()
	e.cleaning = false
	if err == nil {
		e.lastStats = res.After
		e.lastAutoCleanAt = e.deps.Now()
		copied := res
		e.lastAutoCleanRes = &copied
	}
	e.mu.Unlock()

	if err == nil && e.cb.OnStatsUpdated != nil {
		e.cb.OnStatsUpdated(res.After)
	}
	return res, err
}

// BuildSnapshot 即时采集内存与 Top 应用列表，用于手动打开弹窗或弹窗周期刷新。
func (e *Engine) BuildSnapshot(limit int, manual bool) AlertPayload {
	e.mu.RLock()
	cfg := e.cfg
	lastClean := e.lastAutoCleanRes
	e.mu.RUnlock()

	stats, err := e.deps.ReadMemory()
	if err != nil {
		e.mu.RLock()
		stats = e.lastStats
		e.mu.RUnlock()
	} else {
		e.mu.Lock()
		e.lastStats = stats
		e.mu.Unlock()
		if e.cb.OnStatsUpdated != nil {
			e.cb.OnStatsUpdated(stats)
		}
	}

	apps, err := e.deps.ListTopApps(cfg.WhitelistApps, limit)
	if err != nil {
		apps = nil
	}

	return AlertPayload{
		Stats:         stats,
		TopApps:       apps,
		LastAutoClean: lastClean,
		Manual:        manual,
	}
}

// Config 返回当前配置副本。
func (e *Engine) Config() config.Config {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := e.cfg
	out.WhitelistApps = append([]string(nil), e.cfg.WhitelistApps...)
	return out
}

// UpdateConfig 热更新运行中配置。
func (e *Engine) UpdateConfig(cfg config.Config) {
	cfg.Normalize()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg = cfg
}

// LastStats 返回最近一次采样的系统内存数据。
func (e *Engine) LastStats() sysmem.MemoryStats {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.lastStats
}
