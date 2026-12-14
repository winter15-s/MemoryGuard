package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"memory-tool/internal/autostart"
	"memory-tool/internal/config"
	"memory-tool/internal/monitor"
	"memory-tool/internal/sysmem"
	"memory-tool/internal/ui/alert"
	"memory-tool/internal/ui/gdiplus"
	"memory-tool/internal/ui/settings"
	"memory-tool/internal/ui/tray"
)

var (
	modUser32                       = syscall.NewLazyDLL("user32.dll")
	modKernel32                     = syscall.NewLazyDLL("kernel32.dll")
	modComctl32                     = syscall.NewLazyDLL("comctl32.dll")
	procRegisterClassExW            = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW             = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow               = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW              = modUser32.NewProc("DefWindowProcW")
	procGetMessageW                 = modUser32.NewProc("GetMessageW")
	procTranslateMessage            = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW            = modUser32.NewProc("DispatchMessageW")
	procPostQuitMessage             = modUser32.NewProc("PostQuitMessage")
	procPostMessageW                = modUser32.NewProc("PostMessageW")
	procFindWindowW                 = modUser32.NewProc("FindWindowW")
	procRegisterWindowMessageW      = modUser32.NewProc("RegisterWindowMessageW")
	procSetProcessDpiAwarenessCtx   = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware          = modUser32.NewProc("SetProcessDPIAware")
	procGetModuleHandleW            = modKernel32.NewProc("GetModuleHandleW")
	procInitCommonControlsEx        = modComctl32.NewProc("InitCommonControlsEx")
)

const (
	hostClassName   = "MemoryGuardHostWnd"
	singleMutexName = `Local\MemoryGuardSingleInstanceMutex`

	wmDestroy    = 0x0002
	wmEndSession = 0x0016

	wmDispatchUI    = 0x8000 + 301
	wmWakeShowAlert = 0x8000 + 302
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	PtX     int32
	PtY     int32
}

type initCommonControlsExStruct struct {
	DwSize uint32
	DwICC  uint32
}

type appState struct {
	hostHwnd          uintptr
	taskbarCreatedMsg uint32

	engine  *monitor.Engine
	trayCtl *tray.Controller
	alertW  *alert.Window
	cancel  context.CancelFunc

	uiMu    sync.Mutex
	uiQueue []func()
}

var globalApp *appState

func main() {
	runtime.LockOSThread()

	showAlertFlag := flag.Bool("show-alert", false, "启动后立即显示实时内存状态弹窗")
	demoAlertFlag := flag.Bool("demo-alert", false, "启动后立即以告警样式展示弹窗（用于预览）")
	enableDeepFlag := flag.Bool("enable-deep-clean", false, "提权重启后自动激活深度清理模式")
	flag.Parse()

	enableHighDPI()
	initCommonControls()

	// 单实例保护：提权切换场景等待旧实例退出，普通重复双击则唤起已有实例弹窗
	mutexHandle, alreadyRunning := acquireSingleInstance(*enableDeepFlag)
	if alreadyRunning {
		wakeExistingInstance()
		return
	}
	if mutexHandle != 0 {
		defer windows.CloseHandle(mutexHandle)
	}

	gpToken, err := gdiplus.Startup()
	if err != nil {
		return
	}
	defer gdiplus.Shutdown(gpToken)

	cfg, err := config.Load()
	if err != nil {
		cfg = config.DefaultConfig()
	}

	deepActivated := false
	if *enableDeepFlag && autostart.IsElevated() {
		cfg.DeepCleanMode = true
		_ = config.Save(cfg)
		if cfg.StartOnBoot {
			_ = autostart.SyncAutostart(true, true)
		}
		deepActivated = true
	}

	app := &appState{}
	globalApp = app

	hostHwnd, err := createHostWindow()
	if err != nil {
		return
	}
	app.hostHwnd = hostHwnd
	tbMsgPtr, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	tbMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbMsgPtr)))
	app.taskbarCreatedMsg = uint32(tbMsg)

	// 初始化监控引擎（所有回调均通过 postUI 回到主 UI 线程）
	app.engine = monitor.NewEngine(cfg, monitor.Deps{}, monitor.Callbacks{
		OnStatsUpdated: func(stats sysmem.MemoryStats) {
			app.postUI(func() {
				if app.trayCtl != nil {
					app.trayCtl.Update(stats)
				}
			})
		},
		OnAutoCleaned: func(res sysmem.CleanResult) {
			// 自动无损释放默认静默进行，不弹出打扰气泡
			_ = res
		},
		OnAlertTriggered: func(payload monitor.AlertPayload) {
			app.postUI(func() {
				if app.alertW != nil {
					app.alertW.Show(payload, app.engine.Config().AlertFreeThresholdPercent)
				}
			})
		},
		IsAlertVisible: func() bool {
			return app.alertW != nil && app.alertW.IsVisible()
		},
	})

	// 初始化高还原毛玻璃警告弹窗
	alertW, err := alert.NewWindow(alert.Callbacks{
		OnDismiss: func(wasAutoAlert bool) {
			if wasAutoAlert {
				app.engine.MarkAlertDismissed()
			}
		},
		OnRequestRefresh: func() monitor.AlertPayload {
			return app.engine.BuildSnapshot(5, true)
		},
		OnManualClean: func() (sysmem.CleanResult, error) {
			return app.engine.TriggerManualClean()
		},
	})
	if err != nil {
		return
	}
	app.alertW = alertW
	defer app.alertW.Destroy()

	// 初始化系统托盘图标
	initStats, _ := sysmem.ReadMemoryStats()
	app.trayCtl = tray.NewController(hostHwnd)
	_ = app.trayCtl.Add(initStats)
	defer app.trayCtl.Remove()

	if deepActivated {
		app.trayCtl.ShowBalloon("MemoryGuard 深度清理模式已启用", "当前以管理员权限运行，支持清理系统备用缓存（Standby List）。")
	}

	// 启动后台周期监控引擎
	ctx, cancel := context.WithCancel(context.Background())
	app.cancel = cancel
	go app.engine.Run(ctx)

	// 支持命令行立即预览弹窗
	if *demoAlertFlag || *showAlertFlag {
		isManual := !*demoAlertFlag
		app.postUI(func() {
			snap := app.engine.BuildSnapshot(5, isManual)
			app.alertW.Show(snap, app.engine.Config().AlertFreeThresholdPercent)
		})
	}

	// 进入 Win32 主消息循环
	var m winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	cancel()
}

func (a *appState) postUI(fn func()) {
	if a == nil || a.hostHwnd == 0 || fn == nil {
		return
	}
	a.uiMu.Lock()
	a.uiQueue = append(a.uiQueue, fn)
	a.uiMu.Unlock()
	_, _, _ = procPostMessageW.Call(a.hostHwnd, wmDispatchUI, 0, 0)
}

func (a *appState) drainUIQueue() {
	for {
		a.uiMu.Lock()
		if len(a.uiQueue) == 0 {
			a.uiMu.Unlock()
			return
		}
		fn := a.uiQueue[0]
		a.uiQueue = a.uiQueue[1:]
		a.uiMu.Unlock()
		fn()
	}
}

func (a *appState) handleTrayCommand(cmd int) {
	switch cmd {
	case tray.CmdCleanNow:
		go func() {
			res, err := a.engine.TriggerManualClean()
			a.postUI(func() {
				if err != nil {
					a.trayCtl.ShowBalloon("释放内存失败", err.Error())
					return
				}
				mode := "标准工作集整理"
				if res.DeepCleanUsed {
					mode = "深度清理（含系统缓存）"
				}
				if res.FreedBytes >= 10<<20 {
					a.trayCtl.ShowBalloon(
						"内存释放完成",
						fmt.Sprintf("%s已释放 %s，当前可用余量 %d%%", mode, sysmem.FormatBytes(res.FreedBytes), res.After.FreePercentInt()),
					)
				} else {
					a.trayCtl.ShowBalloon(
						"内存整理完成",
						fmt.Sprintf("%s已完成，当前可用余量 %d%%", mode, res.After.FreePercentInt()),
					)
				}
			})
		}()

	case tray.CmdOpenAlert:
		go func() {
			snap := a.engine.BuildSnapshot(5, true)
			a.postUI(func() {
				a.alertW.Show(snap, a.engine.Config().AlertFreeThresholdPercent)
			})
		}()

	case tray.CmdSnooze30m:
		a.engine.Snooze(30 * time.Minute)
		a.trayCtl.ShowBalloon("已暂停自动提醒", "30 分钟内不会自动弹出警告窗，后台仍持续监控。")

	case tray.CmdSnooze60m:
		a.engine.Snooze(60 * time.Minute)
		a.trayCtl.ShowBalloon("已暂停自动提醒", "1 小时内不会自动弹出警告窗，后台仍持续监控。")

	case tray.CmdResumeAlert:
		a.engine.ResumeAlerts()
		a.trayCtl.ShowBalloon("已恢复自动提醒", "内存余量不足时将按阈值自动提醒。")

	case tray.CmdToggleBoot:
		cfg := a.engine.Config()
		cfg.StartOnBoot = !cfg.StartOnBoot
		if err := autostart.SyncAutostart(cfg.StartOnBoot, cfg.DeepCleanMode && autostart.IsElevated()); err != nil {
			a.trayCtl.ShowBalloon("开机自启设置失败", err.Error())
			return
		}
		if err := config.Save(cfg); err != nil {
			a.trayCtl.ShowBalloon("保存配置失败", err.Error())
			return
		}
		a.engine.UpdateConfig(cfg)
		if cfg.StartOnBoot {
			a.trayCtl.ShowBalloon("已开启开机自启", "MemoryGuard 将随 Windows 登录自动后台运行。")
		} else {
			a.trayCtl.ShowBalloon("已关闭开机自启", "已移除自启动配置。")
		}

	case tray.CmdSettings:
		a.openSettingsDialog()

	case tray.CmdExit:
		a.shutdown()
	}
}

func (a *appState) openSettingsDialog() {
	cfg := a.engine.Config()
	_ = settings.Open(cfg, settings.Callbacks{
		OnSave: func(newCfg config.Config) error {
			if err := autostart.SyncAutostart(newCfg.StartOnBoot, newCfg.DeepCleanMode && autostart.IsElevated()); err != nil {
				return err
			}
			if err := config.Save(newCfg); err != nil {
				return err
			}
			a.engine.UpdateConfig(newCfg)
			return nil
		},
		OnEnableDeepClean: func() error {
			if autostart.IsElevated() {
				cur := a.engine.Config()
				cur.DeepCleanMode = true
				if cur.StartOnBoot {
					if err := autostart.SyncAutostart(true, true); err != nil {
						return err
					}
				}
				if err := config.Save(cur); err != nil {
					return err
				}
				a.engine.UpdateConfig(cur)
				return nil
			}
			// 通过一次 UAC 提权启动新进程，当前普通权限实例随后退出让位
			if err := autostart.RelaunchElevated("--enable-deep-clean"); err != nil {
				return err
			}
			a.postUI(func() { a.shutdown() })
			return nil
		},
		OnDisableDeepClean: func() error {
			cur := a.engine.Config()
			cur.DeepCleanMode = false
			if err := autostart.SyncAutostart(cur.StartOnBoot, false); err != nil {
				return err
			}
			if err := config.Save(cur); err != nil {
				return err
			}
			a.engine.UpdateConfig(cur)
			return nil
		},
	})
}

func (a *appState) shutdown() {
	if a.cancel != nil {
		a.cancel()
	}
	if a.alertW != nil {
		a.alertW.Hide(false)
	}
	if a.trayCtl != nil {
		a.trayCtl.Remove()
	}
	if a.hostHwnd != 0 {
		_, _, _ = procDestroyWindow.Call(a.hostHwnd)
		a.hostHwnd = 0
	}
	_, _, _ = procPostQuitMessage.Call(0)
}

func createHostWindow() (uintptr, error) {
	clsPtr, _ := syscall.UTF16PtrFromString(hostClassName)
	hInst, _, _ := procGetModuleHandleW.Call(0)

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(hostWndProc),
		HInstance:     hInst,
		LpszClassName: clsPtr,
	}
	atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return 0, fmt.Errorf("注册宿主窗口类失败: %w", err)
	}

	titlePtr, _ := syscall.UTF16PtrFromString("MemoryGuardHost")
	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return 0, fmt.Errorf("创建宿主窗口失败: %w", err)
	}
	return hwnd, nil
}

func hostWndProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	app := globalApp
	if app == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
		return r
	}

	if app.taskbarCreatedMsg != 0 && msg == app.taskbarCreatedMsg {
		if app.trayCtl != nil {
			_ = app.trayCtl.Add(app.engine.LastStats())
		}
		return 0
	}

	switch msg {
	case wmDispatchUI:
		app.drainUIQueue()
		return 0

	case wmWakeShowAlert:
		app.handleTrayCommand(tray.CmdOpenAlert)
		return 0

	case tray.WM_TRAYICON:
		openAlert, showMenu := app.trayCtl.HandleMouseEvent(lparam)
		if openAlert {
			app.handleTrayCommand(tray.CmdOpenAlert)
		} else if showMenu {
			snoozed, _ := app.engine.IsSnoozed()
			cfg := app.engine.Config()
			cmd := app.trayCtl.ShowContextMenu(tray.MenuState{
				Stats:       app.engine.LastStats(),
				Snoozed:     snoozed,
				StartOnBoot: cfg.StartOnBoot,
				DeepClean:   cfg.DeepCleanMode,
				Elevated:    autostart.IsElevated(),
			})
			if cmd != 0 {
				app.handleTrayCommand(cmd)
			}
		}
		return 0

	case wmEndSession:
		if wparam != 0 {
			app.shutdown()
		}
		return 0

	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func enableHighDPI() {
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
		const perMonitorV2 = ^uintptr(3)
		r1, _, _ := procSetProcessDpiAwarenessCtx.Call(perMonitorV2)
		if r1 != 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		_, _, _ = procSetProcessDPIAware.Call()
	}
}

func initCommonControls() {
	if procInitCommonControlsEx.Find() != nil {
		return
	}
	icc := initCommonControlsExStruct{
		DwSize: uint32(unsafe.Sizeof(initCommonControlsExStruct{})),
		DwICC:  0x00004000, // ICC_STANDARD_CLASSES
	}
	_, _, _ = procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))
}

func acquireSingleInstance(waitForOld bool) (windows.Handle, bool) {
	namePtr, err := windows.UTF16PtrFromString(singleMutexName)
	if err != nil {
		return 0, false
	}

	attempts := 1
	if waitForOld {
		attempts = 20 // 最多等待 4 秒让旧普通权限进程退出
	}
	for i := 0; i < attempts; i++ {
		h, err := windows.CreateMutex(nil, false, namePtr)
		if h != 0 && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return h, false
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		if !waitForOld {
			return 0, true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return 0, true
}

func wakeExistingInstance() {
	clsPtr, _ := syscall.UTF16PtrFromString(hostClassName)
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(clsPtr)), 0)
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmWakeShowAlert, 0, 0)
	}
}
