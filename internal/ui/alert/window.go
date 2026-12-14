package alert

import (
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"memory-tool/internal/monitor"
	"memory-tool/internal/sysmem"
	"memory-tool/internal/ui/gdiplus"
)

var (
	modUser32               = syscall.NewLazyDLL("user32.dll")
	modKernel32             = syscall.NewLazyDLL("kernel32.dll")
	procRegisterClassExW    = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW     = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow       = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW      = modUser32.NewProc("DefWindowProcW")
	procShowWindow          = modUser32.NewProc("ShowWindow")
	procSetWindowPos        = modUser32.NewProc("SetWindowPos")
	procSetForegroundWindow = modUser32.NewProc("SetForegroundWindow")
	procGetSystemMetrics    = modUser32.NewProc("GetSystemMetrics")
	procLoadCursorW         = modUser32.NewProc("LoadCursorW")
	procSetCursor           = modUser32.NewProc("SetCursor")
	procTrackMouseEvent     = modUser32.NewProc("TrackMouseEvent")
	procSetCapture          = modUser32.NewProc("SetCapture")
	procReleaseCapture      = modUser32.NewProc("ReleaseCapture")
	procGetCursorPos        = modUser32.NewProc("GetCursorPos")
	procSetTimer            = modUser32.NewProc("SetTimer")
	procKillTimer           = modUser32.NewProc("KillTimer")
	procPostMessageW        = modUser32.NewProc("PostMessageW")
	procGetDpiForWindow     = modUser32.NewProc("GetDpiForWindow")
	procGetModuleHandleW    = modKernel32.NewProc("GetModuleHandleW")
)

const (
	wsPopup          = 0x80000000
	wsExTopmost      = 0x00000008
	wsExToolWindow   = 0x00000080
	wsExLayered      = 0x00080000

	swShow = 5
	swHide = 0

	hwndTopmost = ^uintptr(0) // -1
	swpNoSize   = 0x0001
	swpNoMove   = 0x0002
	swpShowWin  = 0x0040

	smCxScreen = 0
	smCyScreen = 1

	idcArrow = 32512
	idcHand  = 32649

	tmeLeave = 0x00000002

	wmDestroy     = 0x0002
	wmKeyDown     = 0x0100
	wmTimer       = 0x0113
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmMouseLeave  = 0x02A3
	wmSetCursor   = 0x0020
	wmCaptureChg  = 0x0215

	vkEscape = 0x1B

	wmAsyncRedraw = 0x8000 + 210

	timerRefreshID = 1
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

type trackMouseEventStruct struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

type pt32 struct {
	X, Y int32
}

type rowExitState int

const (
	rowStateNormal rowExitState = iota
	rowStateClosing
	rowStateConfirmForce
)

type hitRegion struct {
	ID   string
	Rect gdiplus.RectF
}

// Callbacks 定义弹窗与主程序引擎之间的回调桥接。
type Callbacks struct {
	OnDismiss        func(wasAutoAlert bool)
	OnRequestRefresh func() monitor.AlertPayload
	OnManualClean    func() (sysmem.CleanResult, error)
}

// Window 实现高度还原参考图的圆角毛玻璃置顶警告窗。
type Window struct {
	mu           sync.Mutex
	hwnd         uintptr
	visible      bool
	expanded     bool
	dpi          float32
	winX, winY   int32
	winW, winH   int
	cardW, cardH int
	shadowPad    int

	payload          monitor.AlertPayload
	alertFreeLimit   int
	cleaning         bool
	rowStates        map[string]rowExitState
	statusText       string
	statusTone       int // 0=normal, 1=success, 2=warning
	statusExpiresAt  time.Time
	backdropPixels   []byte
	backdropW        int
	backdropH        int

	hitRegions   []hitRegion
	hoverID      string
	pressedID    string
	tracking     bool
	dragging     bool
	dragStartCur pt32
	dragStartWin pt32

	cb          Callbacks
	cursorArrow uintptr
	cursorHand  uintptr
	refreshing  bool
}

var (
	windowClassOnce sync.Once
	windowClassErr  error
	windowClassName = "MemoryGuardAlertCardWnd"
	activeWindowMu  sync.RWMutex
	activeWindow    *Window
)

// NewWindow 创建并预注册警告窗体（初始为隐藏状态，须在主 UI 线程调用）。
func NewWindow(cb Callbacks) (*Window, error) {
	w := &Window{
		dpi:            96,
		alertFreeLimit: 15,
		rowStates:      make(map[string]rowExitState),
		cb:             cb,
	}
	w.cursorArrow, _, _ = procLoadCursorW.Call(0, idcArrow)
	w.cursorHand, _, _ = procLoadCursorW.Call(0, idcHand)

	if err := ensureAlertClassRegistered(); err != nil {
		return nil, err
	}

	activeWindowMu.Lock()
	activeWindow = w
	activeWindowMu.Unlock()

	clsPtr, _ := syscall.UTF16PtrFromString(windowClassName)
	titlePtr, _ := syscall.UTF16PtrFromString("内存提醒")
	hInst, _, _ := procGetModuleHandleW.Call(0)

	hwnd, _, err := procCreateWindowExW.Call(
		wsExLayered|wsExTopmost|wsExToolWindow,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsPopup,
		0, 0, 100, 100,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return nil, fmt.Errorf("创建警告弹窗失败: %w", err)
	}
	w.hwnd = hwnd
	return w, nil
}

func ensureAlertClassRegistered() error {
	windowClassOnce.Do(func() {
		clsPtr, _ := syscall.UTF16PtrFromString(windowClassName)
		hInst, _, _ := procGetModuleHandleW.Call(0)
		cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(alertWndProc),
			HInstance:     hInst,
			HCursor:       cursor,
			LpszClassName: clsPtr,
		}
		atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 {
			windowClassErr = fmt.Errorf("RegisterClassExW 失败: %w", err)
		}
	})
	return windowClassErr
}

// IsVisible 返回弹窗当前是否处于可见状态。
func (w *Window) IsVisible() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.visible
}

// Show 使用最新快照居中显示弹窗（必须在主 UI 线程调用）。
func (w *Window) Show(payload monitor.AlertPayload, alertFreeLimit int) {
	w.mu.Lock()
	w.payload = payload
	if alertFreeLimit > 0 {
		w.alertFreeLimit = alertFreeLimit
	}
	w.expanded = false
	w.hoverID = ""
	w.pressedID = ""
	w.rowStates = make(map[string]rowExitState)
	if payload.LastAutoClean != nil && !payload.Manual && payload.LastAutoClean.FreedBytes >= 10<<20 {
		w.statusText = fmt.Sprintf("已先自动释放 %s，余量仍不足", sysmem.FormatBytes(payload.LastAutoClean.FreedBytes))
		w.statusTone = 0
		w.statusExpiresAt = time.Now().Add(10 * time.Second)
	} else {
		w.statusText = ""
		w.statusTone = 0
		w.statusExpiresAt = time.Time{}
	}
	wasVisible := w.visible
	w.mu.Unlock()

	w.updateMetricsAndCenter(!wasVisible)
	if !wasVisible {
		// 先截取屏幕目标区域合成真实毛玻璃底图，再展示弹窗
		w.captureBackdrop()
	}

	w.mu.Lock()
	w.visible = true
	w.mu.Unlock()

	w.render()
	_, _, _ = procShowWindow.Call(w.hwnd, swShow)
	_, _, _ = procSetWindowPos.Call(w.hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWin)
	_, _, _ = procSetForegroundWindow.Call(w.hwnd)
	_, _, _ = procSetTimer.Call(w.hwnd, timerRefreshID, 2000, 0)
}

// Hide 隐藏弹窗并停止刷新计时器（必须在主 UI 线程调用）。
func (w *Window) Hide(notifyDismiss bool) {
	w.mu.Lock()
	wasVisible := w.visible
	wasAuto := !w.payload.Manual
	w.visible = false
	w.dragging = false
	w.hoverID = ""
	w.pressedID = ""
	w.mu.Unlock()

	_, _, _ = procKillTimer.Call(w.hwnd, timerRefreshID)
	_, _, _ = procShowWindow.Call(w.hwnd, swHide)

	if notifyDismiss && wasVisible && w.cb.OnDismiss != nil {
		w.cb.OnDismiss(wasAuto)
	}
}

// Destroy 销毁窗口资源。
func (w *Window) Destroy() {
	if w.hwnd != 0 {
		_, _, _ = procKillTimer.Call(w.hwnd, timerRefreshID)
		_, _, _ = procDestroyWindow.Call(w.hwnd)
		w.hwnd = 0
	}
}

func (w *Window) queryDPI() float32 {
	if procGetDpiForWindow.Find() == nil && w.hwnd != 0 {
		d, _, _ := procGetDpiForWindow.Call(w.hwnd)
		if d >= 96 && d <= 480 {
			return float32(d)
		}
	}
	return 96
}

func (w *Window) updateMetricsAndCenter(recenter bool) {
	dpi := w.queryDPI()
	scale := dpi / 96.0

	w.mu.Lock()
	expanded := w.expanded
	w.dpi = dpi
	w.shadowPad = int(20 * scale)
	w.cardW = int(468 * scale)
	if expanded {
		w.cardH = int(350 * scale)
	} else {
		w.cardH = int(274 * scale)
	}
	w.winW = w.cardW + w.shadowPad*2
	w.winH = w.cardH + w.shadowPad*2

	if recenter {
		sw, _, _ := procGetSystemMetrics.Call(smCxScreen)
		sh, _, _ := procGetSystemMetrics.Call(smCyScreen)
		w.winX = (int32(sw) - int32(w.winW)) / 2
		w.winY = (int32(sh)-int32(w.winH))/2 - int32(28*scale)
		if w.winY < 12 {
			w.winY = 12
		}
	}
	w.mu.Unlock()
}

func (w *Window) captureBackdrop() {
	w.mu.Lock()
	x := int(w.winX) + w.shadowPad
	y := int(w.winY) + w.shadowPad
	cw, ch := w.cardW, w.cardH
	radius := int(16 * (w.dpi / 96.0))
	w.mu.Unlock()

	pixels := gdiplus.CaptureBlurredBackdrop(x, y, cw, ch, radius)
	w.mu.Lock()
	w.backdropPixels = pixels
	w.backdropW = cw
	w.backdropH = ch
	w.mu.Unlock()
}

func (w *Window) render() {
	w.mu.Lock()
	winW, winH := w.winW, w.winH
	winX, winY := w.winX, w.winY
	cardW, cardH := w.cardW, w.cardH
	pad := w.shadowPad
	scale := w.dpi / 96.0
	payload := w.payload
	expanded := w.expanded
	cleaning := w.cleaning
	hoverID := w.hoverID
	pressedID := w.pressedID
	alertFreeLimit := w.alertFreeLimit
	bgPixels := w.backdropPixels
	bgW, bgH := w.backdropW, w.backdropH
	rowStates := make(map[string]rowExitState, len(w.rowStates))
	for k, v := range w.rowStates {
		rowStates[k] = v
	}
	statusText := w.statusText
	statusTone := w.statusTone
	if statusText != "" && !w.statusExpiresAt.IsZero() && time.Now().After(w.statusExpiresAt) {
		statusText = ""
		statusTone = 0
		w.statusText = ""
	}
	w.mu.Unlock()

	if winW <= 0 || winH <= 0 {
		return
	}

	surf, err := gdiplus.NewSurface(winW, winH)
	if err != nil {
		return
	}
	defer surf.Close()

	regions := w.drawCard(surf, cardW, cardH, pad, scale, payload, expanded, cleaning, hoverID, pressedID, alertFreeLimit, bgPixels, bgW, bgH, rowStates, statusText, statusTone)

	w.mu.Lock()
	w.hitRegions = regions
	w.mu.Unlock()

	_ = surf.CommitToLayeredWindow(w.hwnd, winX, winY)
}

func (w *Window) drawCard(
	surf *gdiplus.Surface,
	cardW, cardH, pad int,
	scale float32,
	payload monitor.AlertPayload,
	expanded bool,
	cleaning bool,
	hoverID, pressedID string,
	alertFreeLimit int,
	bgPixels []byte,
	bgW, bgH int,
	rowStates map[string]rowExitState,
	statusText string,
	statusTone int,
) []hitRegion {
	surf.Clear(0x00000000)

	dp := func(v float32) float32 { return v * scale }
	cx := float32(pad)
	cy := float32(pad)
	cw := float32(cardW)
	ch := float32(cardH)
	cardRadius := dp(15)

	// 1. 多层柔和阴影（模拟 macOS 浮层深度）
	shadowLayers := []struct {
		dy    float32
		grow  float32
		alpha uint8
	}{
		{dp(9), dp(7), 16},
		{dp(6), dp(4), 22},
		{dp(3), dp(2), 26},
		{dp(1), dp(0.5), 20},
	}
	for _, sl := range shadowLayers {
		surf.FillRoundRect(
			cx-sl.grow,
			cy-sl.grow+sl.dy,
			cw+sl.grow*2,
			ch+sl.grow*2,
			cardRadius+sl.grow*0.6,
			gdiplus.ARGB(sl.alpha, 15, 20, 30),
		)
	}

	// 2. 卡片毛玻璃主体
	if len(bgPixels) > 0 && bgW == cardW && bgH == cardH {
		surf.DrawClippedFrostedBackdrop(cx, cy, cw, ch, cardRadius, bgPixels, bgW, bgH)
	} else {
		surf.FillRoundRect(cx, cy, cw, ch, cardRadius, gdiplus.ARGB(244, 245, 245, 248))
	}

	// 细腻内亮边 + 外边框
	surf.DrawRoundRect(cx+dp(0.5), cy+dp(0.5), cw-dp(1), ch-dp(1), cardRadius, dp(1.2), gdiplus.ARGB(195, 255, 255, 255))
	surf.DrawRoundRect(cx, cy, cw, ch, cardRadius, dp(1), gdiplus.ARGB(55, 60, 65, 78))

	// 3. 头部状态图标 + 主副标题（无多余装饰圆点，整块顶部支持拖拽移动）
	isCritical := !payload.Manual || payload.Stats.FreePercent <= float64(alertFreeLimit)
	iconColor := gdiplus.ARGB(255, 214, 47, 55) // 经典警示红
	titleText := "内存快用完了，电脑可能马上卡死"
	subText := fmt.Sprintf("系统可用余量只剩 %d%%", payload.Stats.FreePercentInt())
	useCheckIcon := false

	if !isCritical {
		if payload.Stats.UsedPercent >= 75 {
			iconColor = gdiplus.ARGB(255, 230, 126, 34)
			titleText = "内存占用偏高，可按需整理或关闭应用"
		} else {
			iconColor = gdiplus.ARGB(255, 38, 132, 108)
			titleText = "当前系统内存充足"
			useCheckIcon = true
		}
		subText = fmt.Sprintf("系统可用余量 %d%%（已用 %s / %s）",
			payload.Stats.FreePercentInt(),
			sysmem.FormatBytes(payload.Stats.UsedBytes),
			sysmem.FormatBytes(payload.Stats.TotalBytes),
		)
	}

	if useCheckIcon {
		surf.DrawCheckCircle(cx+dp(26), cy+dp(26), dp(34), iconColor, gdiplus.ARGB(255, 255, 255, 255))
	} else {
		surf.DrawWarningTriangle(cx+dp(26), cy+dp(25), dp(35), iconColor, gdiplus.ARGB(255, 255, 255, 255))
	}

	const fontFamily = "Microsoft YaHei UI"
	surf.DrawText(
		titleText,
		fontFamily,
		dp(18.5),
		true,
		gdiplus.ARGB(255, 24, 24, 28),
		gdiplus.RectF{X: cx + dp(72), Y: cy + dp(22), W: cw - dp(96), H: dp(28)},
		gdiplus.StringAlignmentNear,
		gdiplus.StringAlignmentCenter,
		true,
	)
	surf.DrawText(
		subText,
		fontFamily,
		dp(13),
		false,
		gdiplus.ARGB(255, 98, 98, 106),
		gdiplus.RectF{X: cx + dp(72), Y: cy + dp(50), W: cw - dp(96), H: dp(22)},
		gdiplus.StringAlignmentNear,
		gdiplus.StringAlignmentCenter,
		true,
	)

	// 4. 列表分区标题 + 展开/收起切换
	regions := make([]hitRegion, 0, 10)
	maxRows := 3
	if expanded {
		maxRows = 5
	}
	visibleApps := payload.TopApps
	if len(visibleApps) > maxRows {
		visibleApps = visibleApps[:maxRows]
	}

	sectionLabel := fmt.Sprintf("占内存最多的 %d 个", maxRows)
	surf.DrawText(
		sectionLabel,
		fontFamily,
		dp(13),
		false,
		gdiplus.ARGB(255, 86, 86, 94),
		gdiplus.RectF{X: cx + dp(26), Y: cy + dp(84), W: dp(200), H: dp(22)},
		gdiplus.StringAlignmentNear,
		gdiplus.StringAlignmentCenter,
		false,
	)

	if len(payload.TopApps) > 3 {
		toggleText := "展开前 5 项"
		if expanded {
			toggleText = "收起至 3 项"
		}
		toggleRect := gdiplus.RectF{X: cx + cw - dp(126), Y: cy + dp(83), W: dp(100), H: dp(24)}
		toggleColor := gdiplus.ARGB(255, 106, 106, 116)
		if hoverID == "toggle_expand" {
			toggleColor = gdiplus.ARGB(255, 28, 28, 32)
		}
		surf.DrawText(
			toggleText,
			fontFamily,
			dp(12),
			false,
			toggleColor,
			toggleRect,
			gdiplus.StringAlignmentFar,
			gdiplus.StringAlignmentCenter,
			false,
		)
		regions = append(regions, hitRegion{ID: "toggle_expand", Rect: toggleRect})
	}

	// 5. 应用内存列表行
	rowStartY := cy + dp(112)
	rowHeight := dp(37)
	if len(visibleApps) == 0 {
		surf.DrawText(
			"暂无可展示的高内存用户应用",
			fontFamily,
			dp(13.5),
			false,
			gdiplus.ARGB(255, 118, 118, 126),
			gdiplus.RectF{X: cx + dp(26), Y: rowStartY + dp(16), W: cw - dp(52), H: dp(28)},
			gdiplus.StringAlignmentCenter,
			gdiplus.StringAlignmentCenter,
			false,
		)
	}

	for i, app := range visibleApps {
		ry := rowStartY + float32(i)*rowHeight
		st := rowStates[app.Key]

		btnW := dp(62)
		btnText := "退出"
		if st == rowStateClosing {
			btnW = dp(72)
			btnText = "关闭中…"
		} else if st == rowStateConfirmForce {
			btnW = dp(78)
			btnText = "强制结束"
		}
		btnH := dp(27)
		btnX := cx + cw - dp(24) - btnW
		btnY := ry + (rowHeight-btnH)/2
		btnRect := gdiplus.RectF{X: btnX, Y: btnY, W: btnW, H: btnH}

		memW := dp(94)
		memX := btnX - dp(14) - memW
		nameX := cx + dp(26)
		nameW := memX - dp(10) - nameX

		surf.DrawText(
			app.Name,
			fontFamily,
			dp(14.5),
			false,
			gdiplus.ARGB(255, 24, 24, 28),
			gdiplus.RectF{X: nameX, Y: ry, W: nameW, H: rowHeight},
			gdiplus.StringAlignmentNear,
			gdiplus.StringAlignmentCenter,
			true,
		)
		surf.DrawText(
			sysmem.FormatBytes(app.MemoryBytes),
			fontFamily,
			dp(14),
			true,
			gdiplus.ARGB(255, 28, 28, 32),
			gdiplus.RectF{X: memX, Y: ry, W: memW, H: rowHeight},
			gdiplus.StringAlignmentFar,
			gdiplus.StringAlignmentCenter,
			false,
		)

		btnID := fmt.Sprintf("exit:%d", i)
		drawCardButton(surf, btnRect, dp(7), btnText, fontFamily, dp(12.5), st, hoverID == btnID, pressedID == btnID, false)
		if st != rowStateClosing {
			regions = append(regions, hitRegion{ID: btnID, Rect: btnRect})
		}
	}

	// 7. 底部操作栏（左侧提示 + 右侧“一键释放”和“关闭”）
	footerY := cy + ch - dp(46)
	closeBtnW := dp(62)
	cleanBtnW := dp(78)
	btnH := dp(29)
	closeRect := gdiplus.RectF{X: cx + cw - dp(24) - closeBtnW, Y: footerY, W: closeBtnW, H: btnH}
	cleanRect := gdiplus.RectF{X: closeRect.X - dp(8) - cleanBtnW, Y: footerY, W: cleanBtnW, H: btnH}

	tipText := "先保存工作，再退出最大的应用。"
	tipColor := gdiplus.ARGB(255, 102, 102, 110)
	if statusText != "" {
		tipText = statusText
		switch statusTone {
		case 1:
			tipColor = gdiplus.ARGB(255, 26, 126, 78)
		case 2:
			tipColor = gdiplus.ARGB(255, 186, 42, 42)
		}
	}

	surf.DrawText(
		tipText,
		fontFamily,
		dp(12),
		false,
		tipColor,
		gdiplus.RectF{X: cx + dp(26), Y: footerY, W: cleanRect.X - cx - dp(34), H: btnH},
		gdiplus.StringAlignmentNear,
		gdiplus.StringAlignmentCenter,
		true,
	)

	cleanLabel := "一键释放"
	if cleaning {
		cleanLabel = "释放中…"
	}
	drawCardButton(surf, cleanRect, dp(7), cleanLabel, fontFamily, dp(12.5), rowStateNormal, hoverID == "clean_now", pressedID == "clean_now", cleaning)
	if !cleaning {
		regions = append(regions, hitRegion{ID: "clean_now", Rect: cleanRect})
	}

	drawCardButton(surf, closeRect, dp(7), "关闭", fontFamily, dp(12.5), rowStateNormal, hoverID == "close", pressedID == "close", false)
	regions = append(regions, hitRegion{ID: "close", Rect: closeRect})

	return regions
}

func drawCardButton(
	surf *gdiplus.Surface,
	r gdiplus.RectF,
	radius float32,
	label string,
	fontFamily string,
	fontSize float32,
	state rowExitState,
	hover bool,
	pressed bool,
	disabled bool,
) {
	var bg, border, fg uint32
	bold := false

	switch {
	case state == rowStateConfirmForce:
		bold = true
		fg = gdiplus.ARGB(255, 194, 34, 42)
		border = gdiplus.ARGB(170, 214, 47, 55)
		if pressed {
			bg = gdiplus.ARGB(245, 240, 185, 190)
		} else if hover {
			bg = gdiplus.ARGB(242, 248, 206, 210)
		} else {
			bg = gdiplus.ARGB(225, 252, 224, 226)
		}
	case state == rowStateClosing || disabled:
		fg = gdiplus.ARGB(255, 130, 130, 138)
		border = gdiplus.ARGB(40, 90, 90, 100)
		bg = gdiplus.ARGB(165, 224, 224, 230)
	default:
		fg = gdiplus.ARGB(255, 30, 30, 34)
		border = gdiplus.ARGB(55, 100, 100, 112)
		if pressed {
			bg = gdiplus.ARGB(245, 198, 198, 206)
		} else if hover {
			bg = gdiplus.ARGB(240, 212, 212, 220)
		} else {
			bg = gdiplus.ARGB(215, 225, 225, 231)
		}
	}

	surf.FillRoundRect(r.X, r.Y, r.W, r.H, radius, bg)
	surf.DrawRoundRect(r.X, r.Y, r.W, r.H, radius, 1, border)
	surf.DrawText(label, fontFamily, fontSize, bold, fg, r, gdiplus.StringAlignmentCenter, gdiplus.StringAlignmentCenter, false)
}

func (w *Window) hitTest(x, y float32) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range w.hitRegions {
		if x >= r.Rect.X && x <= r.Rect.X+r.Rect.W && y >= r.Rect.Y && y <= r.Rect.Y+r.Rect.H {
			return r.ID
		}
	}
	return ""
}

func (w *Window) handleButtonClick(id string) {
	switch {
	case id == "close":
		w.Hide(true)
	case id == "toggle_expand":
		w.mu.Lock()
		w.expanded = !w.expanded
		w.mu.Unlock()
		w.updateMetricsAndCenter(false)
		w.captureBackdrop()
		w.render()
	case id == "clean_now":
		w.startManualClean()
	case len(id) > 5 && id[:5] == "exit:":
		idx := int(id[5] - '0')
		w.handleExitApp(idx)
	}
}

func (w *Window) startManualClean() {
	if w.cb.OnManualClean == nil {
		return
	}
	w.mu.Lock()
	if w.cleaning {
		w.mu.Unlock()
		return
	}
	w.cleaning = true
	w.mu.Unlock()
	w.render()

	go func() {
		res, err := w.cb.OnManualClean()
		var fresh monitor.AlertPayload
		if w.cb.OnRequestRefresh != nil {
			fresh = w.cb.OnRequestRefresh()
		}

		w.mu.Lock()
		w.cleaning = false
		if fresh.Stats.TotalBytes > 0 {
			manual := w.payload.Manual
			w.payload = fresh
			w.payload.Manual = manual
		}
		if err != nil {
			w.statusText = "释放失败：" + err.Error()
			w.statusTone = 2
		} else if res.FreedBytes >= 10<<20 {
			w.statusText = fmt.Sprintf("已释放 %s · 当前可用余量 %d%%",
				sysmem.FormatBytes(res.FreedBytes),
				res.After.FreePercentInt(),
			)
			w.statusTone = 1
		} else {
			w.statusText = fmt.Sprintf("已完成整理 · 当前可用余量 %d%%", res.After.FreePercentInt())
			w.statusTone = 1
		}
		w.statusExpiresAt = time.Now().Add(8 * time.Second)
		hwnd := w.hwnd
		w.mu.Unlock()

		if hwnd != 0 {
			_, _, _ = procPostMessageW.Call(hwnd, wmAsyncRedraw, 0, 0)
		}
	}()
}

func (w *Window) handleExitApp(idx int) {
	w.mu.Lock()
	if idx < 0 || idx >= len(w.payload.TopApps) {
		w.mu.Unlock()
		return
	}
	app := w.payload.TopApps[idx]
	pids := append([]uint32(nil), app.PIDs...)
	curState := w.rowStates[app.Key]

	if curState == rowStateConfirmForce {
		// 第二阶段：用户已确认强制结束
		w.rowStates[app.Key] = rowStateClosing
		w.statusText = fmt.Sprintf("正在强制结束 %s…", app.Name)
		w.statusTone = 0
		w.statusExpiresAt = time.Now().Add(6 * time.Second)
		w.mu.Unlock()
		w.render()

		go func() {
			_, err := sysmem.ForceTerminate(pids)
			time.Sleep(350 * time.Millisecond)
			var fresh monitor.AlertPayload
			if w.cb.OnRequestRefresh != nil {
				fresh = w.cb.OnRequestRefresh()
			}
			w.mu.Lock()
			delete(w.rowStates, app.Key)
			if fresh.Stats.TotalBytes > 0 {
				manual := w.payload.Manual
				w.payload = fresh
				w.payload.Manual = manual
			}
			if err != nil {
				w.statusText = fmt.Sprintf("部分进程权限不足，未能完全结束 %s", app.Name)
				w.statusTone = 2
			} else {
				w.statusText = fmt.Sprintf("已结束 %s", app.Name)
				w.statusTone = 1
			}
			w.statusExpiresAt = time.Now().Add(6 * time.Second)
			hwnd := w.hwnd
			w.mu.Unlock()
			if hwnd != 0 {
				_, _, _ = procPostMessageW.Call(hwnd, wmAsyncRedraw, 0, 0)
			}
		}()
		return
	}

	// 第一阶段：温和关闭（WM_CLOSE）
	w.rowStates[app.Key] = rowStateClosing
	w.statusText = fmt.Sprintf("已向 %s 发送关闭请求，等待安全退出…", app.Name)
	w.statusTone = 0
	w.statusExpiresAt = time.Now().Add(7 * time.Second)
	w.mu.Unlock()
	w.render()

	go func() {
		sent := sysmem.RequestGracefulClose(pids)
		if sent == 0 {
			// 无可见窗口（如后台 Python/Node CLI），直接提示二次确认强杀
			w.mu.Lock()
			w.rowStates[app.Key] = rowStateConfirmForce
			w.statusText = fmt.Sprintf("%s 无可见窗口，确认安全后点「强制结束」", app.Name)
			w.statusTone = 2
			w.statusExpiresAt = time.Now().Add(15 * time.Second)
			hwnd := w.hwnd
			w.mu.Unlock()
			if hwnd != 0 {
				_, _, _ = procPostMessageW.Call(hwnd, wmAsyncRedraw, 0, 0)
			}
			return
		}

		// 等待最多 5 秒观察进程是否温和退出
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			time.Sleep(400 * time.Millisecond)
			if len(sysmem.AlivePIDs(pids)) == 0 {
				var fresh monitor.AlertPayload
				if w.cb.OnRequestRefresh != nil {
					fresh = w.cb.OnRequestRefresh()
				}
				w.mu.Lock()
				delete(w.rowStates, app.Key)
				if fresh.Stats.TotalBytes > 0 {
					manual := w.payload.Manual
					w.payload = fresh
					w.payload.Manual = manual
				}
				w.statusText = fmt.Sprintf("已安全退出 %s", app.Name)
				w.statusTone = 1
				w.statusExpiresAt = time.Now().Add(6 * time.Second)
				hwnd := w.hwnd
				w.mu.Unlock()
				if hwnd != 0 {
					_, _, _ = procPostMessageW.Call(hwnd, wmAsyncRedraw, 0, 0)
				}
				return
			}
		}

		// 5 秒后仍在运行（可能在弹保存对话框或卡死），切换为二次确认强杀态
		w.mu.Lock()
		w.rowStates[app.Key] = rowStateConfirmForce
		w.statusText = fmt.Sprintf("%s 未自动退出，请确认保存后点「强制结束」", app.Name)
		w.statusTone = 2
		w.statusExpiresAt = time.Now().Add(20 * time.Second)
		hwnd := w.hwnd
		w.mu.Unlock()
		if hwnd != 0 {
			_, _, _ = procPostMessageW.Call(hwnd, wmAsyncRedraw, 0, 0)
		}
	}()
}

func (w *Window) triggerBackgroundRefresh() {
	if w.cb.OnRequestRefresh == nil {
		return
	}
	w.mu.Lock()
	if !w.visible || w.refreshing {
		w.mu.Unlock()
		return
	}
	w.refreshing = true
	w.mu.Unlock()

	go func() {
		fresh := w.cb.OnRequestRefresh()
		w.mu.Lock()
		w.refreshing = false
		if w.visible && fresh.Stats.TotalBytes > 0 {
			manual := w.payload.Manual
			w.payload = fresh
			w.payload.Manual = manual
		}
		hwnd := w.hwnd
		visible := w.visible
		w.mu.Unlock()

		if visible && hwnd != 0 {
			_, _, _ = procPostMessageW.Call(hwnd, wmAsyncRedraw, 0, 0)
		}
	}()
}

func alertWndProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	activeWindowMu.RLock()
	w := activeWindow
	activeWindowMu.RUnlock()
	if w == nil || (w.hwnd != 0 && w.hwnd != hwnd) {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
		return r
	}

	switch msg {
	case wmTimer:
		if wparam == timerRefreshID {
			w.triggerBackgroundRefresh()
		}
		return 0

	case wmAsyncRedraw:
		if w.IsVisible() {
			w.render()
		}
		return 0

	case wmKeyDown:
		if wparam == vkEscape {
			w.Hide(true)
			return 0
		}

	case wmSetCursor:
		w.mu.Lock()
		hasHover := w.hoverID != ""
		w.mu.Unlock()
		if hasHover {
			_, _, _ = procSetCursor.Call(w.cursorHand)
		} else {
			_, _, _ = procSetCursor.Call(w.cursorArrow)
		}
		return 1

	case wmMouseMove:
		x := float32(int16(lparam & 0xFFFF))
		y := float32(int16((lparam >> 16) & 0xFFFF))

		w.mu.Lock()
		dragging := w.dragging
		startCur := w.dragStartCur
		startWin := w.dragStartWin
		tracking := w.tracking
		w.mu.Unlock()

		if dragging {
			var cur pt32
			_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
			nx := startWin.X + (cur.X - startCur.X)
			ny := startWin.Y + (cur.Y - startCur.Y)
			w.mu.Lock()
			w.winX = nx
			w.winY = ny
			w.mu.Unlock()
			w.render()
			return 0
		}

		if !tracking {
			tme := trackMouseEventStruct{
				CbSize:    uint32(unsafe.Sizeof(trackMouseEventStruct{})),
				DwFlags:   tmeLeave,
				HwndTrack: hwnd,
			}
			_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			w.mu.Lock()
			w.tracking = true
			w.mu.Unlock()
		}

		hit := w.hitTest(x, y)
		w.mu.Lock()
		changed := hit != w.hoverID
		w.hoverID = hit
		w.mu.Unlock()
		if changed {
			w.render()
		}
		return 0

	case wmMouseLeave:
		w.mu.Lock()
		w.tracking = false
		changed := w.hoverID != "" || w.pressedID != ""
		w.hoverID = ""
		w.pressedID = ""
		w.mu.Unlock()
		if changed {
			w.render()
		}
		return 0

	case wmLButtonDown:
		x := float32(int16(lparam & 0xFFFF))
		y := float32(int16((lparam >> 16) & 0xFFFF))
		hit := w.hitTest(x, y)
		if hit != "" {
			w.mu.Lock()
			w.pressedID = hit
			w.mu.Unlock()
			_, _, _ = procSetCapture.Call(hwnd)
			w.render()
			return 0
		}

		// 在卡片非按钮区域按住可拖动窗口
		var cur pt32
		_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
		w.mu.Lock()
		w.dragging = true
		w.dragStartCur = cur
		w.dragStartWin = pt32{X: w.winX, Y: w.winY}
		w.mu.Unlock()
		_, _, _ = procSetCapture.Call(hwnd)
		return 0

	case wmLButtonUp:
		x := float32(int16(lparam & 0xFFFF))
		y := float32(int16((lparam >> 16) & 0xFFFF))

		// 必须先取出并重置状态，再调用 ReleaseCapture（ReleaseCapture 会同步触发 WM_CAPTURECHANGED）
		w.mu.Lock()
		wasDragging := w.dragging
		pressed := w.pressedID
		w.dragging = false
		w.pressedID = ""
		w.mu.Unlock()

		_, _, _ = procReleaseCapture.Call()

		if wasDragging {
			return 0
		}
		if pressed != "" {
			hit := w.hitTest(x, y)
			w.render()
			if hit == pressed {
				w.handleButtonClick(pressed)
			}
		}
		return 0

	case wmCaptureChg:
		w.mu.Lock()
		w.dragging = false
		w.pressedID = ""
		w.mu.Unlock()
		return 0

	case wmDestroy:
		_, _, _ = procKillTimer.Call(hwnd, timerRefreshID)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}
