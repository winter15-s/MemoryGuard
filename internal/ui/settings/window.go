package settings

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"memory-tool/internal/autostart"
	"memory-tool/internal/config"
)

var (
	modUser32               = syscall.NewLazyDLL("user32.dll")
	modGdi32                = syscall.NewLazyDLL("gdi32.dll")
	modKernel32             = syscall.NewLazyDLL("kernel32.dll")
	procRegisterClassExW    = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW     = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow       = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW      = modUser32.NewProc("DefWindowProcW")
	procShowWindow          = modUser32.NewProc("ShowWindow")
	procSetForegroundWindow = modUser32.NewProc("SetForegroundWindow")
	procSendMessageW        = modUser32.NewProc("SendMessageW")
	procGetWindowTextLength = modUser32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW      = modUser32.NewProc("GetWindowTextW")
	procSetWindowTextW      = modUser32.NewProc("SetWindowTextW")
	procGetSystemMetrics    = modUser32.NewProc("GetSystemMetrics")
	procLoadCursorW         = modUser32.NewProc("LoadCursorW")
	procMessageBoxW          = modUser32.NewProc("MessageBoxW")
	procGetDpiForWindow      = modUser32.NewProc("GetDpiForWindow")
	procAdjustWindowRectEx   = modUser32.NewProc("AdjustWindowRectEx")
	procSetWindowPos         = modUser32.NewProc("SetWindowPos")
	procCreateFontW          = modGdi32.NewProc("CreateFontW")
	procDeleteObject        = modGdi32.NewProc("DeleteObject")
	procCreateSolidBrush    = modGdi32.NewProc("CreateSolidBrush")
	procSetBkMode           = modGdi32.NewProc("SetBkMode")
	procSetTextColor        = modGdi32.NewProc("SetTextColor")
	procGetModuleHandleW    = modKernel32.NewProc("GetModuleHandleW")
)

const (
	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsChild        = 0x40000000
	wsVisible      = 0x10000000
	wsTabStop      = 0x00010000
	wsVScroll      = 0x00200000
	wsBorder       = 0x00800000
	wsExClientEdge = 0x00000200

	bsPushButton    = 0x00000000
	bsDefPushButton = 0x00000001
	bsAutoCheckBox  = 0x00000003
	bsGroupBox      = 0x00000007

	esNumber      = 0x2000
	esAutoHScroll = 0x0080

	lbsNotify = 0x0001

	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmSetFont        = 0x0030
	wmCommand        = 0x0111
	wmCtlColorStatic = 0x0138
	wmCtlColorBtn    = 0x0135

	bmGetCheck  = 0x00F0
	bmSetCheck  = 0x00F1
	bstChecked  = 1
	bstUnchecked = 0

	lbAddString    = 0x0180
	lbDeleteString = 0x0182
	lbResetContent = 0x0184
	lbGetCount     = 0x018B
	lbGetCurSel    = 0x0188
	lbGetTextLen   = 0x018A
	lbGetText      = 0x0189

	swShow     = 5
	smCxScreen = 0
	smCyScreen = 1
	idcArrow   = 32512

	mbOK              = 0x00000000
	mbIconInformation = 0x00000040
	mbIconWarning     = 0x00000030
)

// 控件 ID
const (
	idEditAutoClean   = 2001
	idEditAlertFree   = 2002
	idEditCooldownMin = 2003
	idChkFullscreen   = 2004
	idChkAutostart    = 2005
	idBtnToggleDeep   = 2006
	idListWhitelist   = 2007
	idEditWhitelist   = 2008
	idBtnAddWL        = 2009
	idBtnDelWL        = 2010
	idBtnReset        = 2011
	idBtnSave         = 2012
	idBtnCancel       = 2013
)

type rect32 struct {
	Left, Top, Right, Bottom int32
}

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

// Callbacks 定义偏好设置窗口向主程序回传操作的钩子。
type Callbacks struct {
	OnSave             func(cfg config.Config) error
	OnEnableDeepClean  func() error
	OnDisableDeepClean func() error
}

// Dialog 管理原生高 DPI 偏好设置窗口。
type Dialog struct {
	hwnd             uintptr
	fontRegular      uintptr
	fontBold         uintptr
	bgBrush          uintptr
	cb               Callbacks
	currentCfg       config.Config
	ctlAutoClean     uintptr
	ctlAlertFree     uintptr
	ctlCooldownMin   uintptr
	ctlFullscreen    uintptr
	ctlAutostart     uintptr
	ctlDeepStatus    uintptr
	ctlBtnToggleDeep uintptr
	ctlListWL        uintptr
	ctlEditWL        uintptr
}

var (
	settingsClassOnce sync.Once
	settingsClassErr  error
	settingsClassName = "MemoryGuardSettingsWnd"
	activeDlgMu       sync.RWMutex
	activeDlg         *Dialog
)

// Open 打开或激活偏好设置窗口（须在主 UI 线程调用）。
func Open(cfg config.Config, cb Callbacks) error {
	activeDlgMu.RLock()
	existing := activeDlg
	activeDlgMu.RUnlock()
	if existing != nil && existing.hwnd != 0 {
		existing.populate(cfg)
		_, _, _ = procShowWindow.Call(existing.hwnd, swShow)
		_, _, _ = procSetForegroundWindow.Call(existing.hwnd)
		return nil
	}

	if err := ensureSettingsClassRegistered(); err != nil {
		return err
	}

	d := &Dialog{
		cb:         cb,
		currentCfg: cfg,
	}
	d.bgBrush, _, _ = procCreateSolidBrush.Call(0x00F9F8F7) // #F7F8F9 浅灰白底

	activeDlgMu.Lock()
	activeDlg = d
	activeDlgMu.Unlock()

	clsPtr, _ := syscall.UTF16PtrFromString(settingsClassName)
	titlePtr, _ := syscall.UTF16PtrFromString("MemoryGuard 偏好设置")
	hInst, _, _ := procGetModuleHandleW.Call(0)

	// 先按默认尺寸创建，拿到真实窗口 DPI 后再用 AdjustWindowRectEx 精确适配客户区并居中
	const style = wsOverlapped | wsCaption | wsSysMenu
	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		style,
		0, 0, 600, 600,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		d.cleanupResources()
		activeDlgMu.Lock()
		activeDlg = nil
		activeDlgMu.Unlock()
		return fmt.Errorf("创建设置窗口失败: %w", err)
	}
	d.hwnd = hwnd

	// 根据实际窗口 DPI 精确计算客户区 564x544 dp 对应的外框尺寸并居中
	dpi := float32(96)
	if procGetDpiForWindow.Find() == nil {
		if v, _, _ := procGetDpiForWindow.Call(hwnd); v >= 96 && v <= 480 {
			dpi = float32(v)
		}
	}
	scale := dpi / 96.0
	clientW := int32(564 * scale)
	clientH := int32(546 * scale)
	rc := rect32{Left: 0, Top: 0, Right: clientW, Bottom: clientH}
	_, _, _ = procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), style, 0, 0)
	winW := rc.Right - rc.Left
	winH := rc.Bottom - rc.Top

	sw, _, _ := procGetSystemMetrics.Call(smCxScreen)
	sh, _, _ := procGetSystemMetrics.Call(smCyScreen)
	x := (int32(sw) - winW) / 2
	y := (int32(sh) - winH) / 2
	_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(winW), uintptr(winH), 0x0004) // SWP_NOZORDER

	d.buildControls(hInst, scale)
	d.populate(cfg)

	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	return nil
}

func ensureSettingsClassRegistered() error {
	settingsClassOnce.Do(func() {
		clsPtr, _ := syscall.UTF16PtrFromString(settingsClassName)
		hInst, _, _ := procGetModuleHandleW.Call(0)
		cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
		bgBrush, _, _ := procCreateSolidBrush.Call(0x00F9F8F7)
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(settingsWndProc),
			HInstance:     hInst,
			HCursor:       cursor,
			HbrBackground: bgBrush,
			LpszClassName: clsPtr,
		}
		atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 {
			settingsClassErr = fmt.Errorf("RegisterClassExW(settings) 失败: %w", err)
		}
	})
	return settingsClassErr
}

func (d *Dialog) buildControls(hInst uintptr, scale float32) {
	dp := func(v int) int { return int(float32(v) * scale) }

	fontFace, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	d.fontRegular, _, _ = procCreateFontW.Call(
		uintptr(int32(-dp(14))), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(fontFace)),
	)
	d.fontBold, _, _ = procCreateFontW.Call(
		uintptr(int32(-dp(14))), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(fontFace)),
	)

	addCtrl := func(exStyle uint32, cls, text string, style uint32, x, y, w, h int, id uintptr, bold bool) uintptr {
		cPtr, _ := syscall.UTF16PtrFromString(cls)
		tPtr, _ := syscall.UTF16PtrFromString(text)
		ch, _, _ := procCreateWindowExW.Call(
			uintptr(exStyle),
			uintptr(unsafe.Pointer(cPtr)),
			uintptr(unsafe.Pointer(tPtr)),
			uintptr(wsChild|wsVisible|style),
			uintptr(dp(x)), uintptr(dp(y)), uintptr(dp(w)), uintptr(dp(h)),
			d.hwnd, id, hInst, 0,
		)
		font := d.fontRegular
		if bold {
			font = d.fontBold
		}
		if ch != 0 && font != 0 {
			_, _, _ = procSendMessageW.Call(ch, wmSetFont, font, 1)
		}
		return ch
	}

	// 区块一：阶梯阈值与防打扰（宽 532 dp，左 16 dp，右留 16 dp）
	addCtrl(0, "BUTTON", " 阶梯释放与弹窗阈值 ", bsGroupBox, 16, 12, 532, 170, 0, true)

	addCtrl(0, "STATIC", "静默自动释放阈值（已用 %）：", 0, 30, 42, 214, 22, 0, false)
	d.ctlAutoClean = addCtrl(wsExClientEdge, "EDIT", "", esNumber|wsTabStop, 248, 39, 58, 24, idEditAutoClean, false)
	addCtrl(0, "STATIC", "%（推荐 80%，仅无损释放）", 0, 314, 42, 222, 22, 0, false)

	addCtrl(0, "STATIC", "触发弹窗的可用余量下限（%）：", 0, 30, 74, 214, 22, 0, false)
	d.ctlAlertFree = addCtrl(wsExClientEdge, "EDIT", "", esNumber|wsTabStop, 248, 71, 58, 24, idEditAlertFree, false)
	addCtrl(0, "STATIC", "%（推荐 15%，即占用 ≥ 85%）", 0, 314, 74, 222, 22, 0, false)

	addCtrl(0, "STATIC", "关闭弹窗后的冷却时间（分钟）：", 0, 30, 106, 214, 22, 0, false)
	d.ctlCooldownMin = addCtrl(wsExClientEdge, "EDIT", "", esNumber|wsTabStop, 248, 103, 58, 24, idEditCooldownMin, false)
	addCtrl(0, "STATIC", "分钟内不重复打扰", 0, 314, 106, 200, 22, 0, false)

	d.ctlFullscreen = addCtrl(0, "BUTTON", "全屏游戏或演示模式时暂缓弹出警告窗", bsAutoCheckBox|wsTabStop, 30, 138, 276, 24, idChkFullscreen, false)
	d.ctlAutostart = addCtrl(0, "BUTTON", "开机自动启动", bsAutoCheckBox|wsTabStop, 326, 138, 180, 24, idChkAutostart, false)

	// 区块二：深度清理模式（管理员权限）
	addCtrl(0, "BUTTON", " 深度清理模式（系统备用缓存） ", bsGroupBox, 16, 192, 532, 96, 0, true)
	d.ctlDeepStatus = addCtrl(0, "STATIC", "", 0, 30, 218, 504, 22, 0, false)
	d.ctlBtnToggleDeep = addCtrl(0, "BUTTON", "", bsPushButton|wsTabStop, 30, 246, 330, 30, idBtnToggleDeep, false)

	// 区块三：进程白名单
	addCtrl(0, "BUTTON", " 忽略白名单（不出现在提醒列表中） ", bsGroupBox, 16, 298, 532, 188, 0, true)
	d.ctlListWL = addCtrl(wsExClientEdge, "LISTBOX", "", lbsNotify|wsVScroll|wsTabStop, 30, 324, 504, 108, idListWhitelist, false)
	d.ctlEditWL = addCtrl(wsExClientEdge, "EDIT", "", esAutoHScroll|wsTabStop, 30, 442, 324, 26, idEditWhitelist, false)
	addCtrl(0, "BUTTON", "添加", bsPushButton|wsTabStop, 364, 442, 76, 26, idBtnAddWL, false)
	addCtrl(0, "BUTTON", "移除选中", bsPushButton|wsTabStop, 448, 442, 86, 26, idBtnDelWL, false)

	// 底部按钮栏（右边缘与 16+532=548 对齐）
	addCtrl(0, "BUTTON", "恢复默认", bsPushButton|wsTabStop, 16, 500, 96, 32, idBtnReset, false)
	addCtrl(0, "BUTTON", "保存", bsDefPushButton|wsTabStop, 362, 500, 88, 32, idBtnSave, true)
	addCtrl(0, "BUTTON", "取消", bsPushButton|wsTabStop, 460, 500, 88, 32, idBtnCancel, false)
}

func (d *Dialog) populate(cfg config.Config) {
	d.currentCfg = cfg
	setText(d.ctlAutoClean, strconv.Itoa(cfg.AutoCleanThresholdPercent))
	setText(d.ctlAlertFree, strconv.Itoa(cfg.AlertFreeThresholdPercent))
	setText(d.ctlCooldownMin, strconv.Itoa(cfg.AlertCooldownMinutes))
	setCheck(d.ctlFullscreen, cfg.RespectFullscreen)
	setCheck(d.ctlAutostart, cfg.StartOnBoot)

	elevated := autostart.IsElevated()
	if cfg.DeepCleanMode && elevated {
		setText(d.ctlDeepStatus, "当前状态：已启用深度清理模式（管理员权限，支持清理 Standby List）")
		setText(d.ctlBtnToggleDeep, "切换回普通权限模式")
	} else if cfg.DeepCleanMode && !elevated {
		setText(d.ctlDeepStatus, "当前状态：已勾选深度清理，但当前为普通权限运行（需提权生效）")
		setText(d.ctlBtnToggleDeep, "立即提权并启用深度清理")
	} else {
		setText(d.ctlDeepStatus, "当前状态：普通权限运行（零 UAC 打扰，修剪所有用户进程工作集）")
		setText(d.ctlBtnToggleDeep, "启用深度清理模式（触发一次 UAC 提权）")
	}

	_, _, _ = procSendMessageW.Call(d.ctlListWL, lbResetContent, 0, 0)
	for _, item := range cfg.WhitelistApps {
		ptr, _ := syscall.UTF16PtrFromString(item)
		_, _, _ = procSendMessageW.Call(d.ctlListWL, lbAddString, 0, uintptr(unsafe.Pointer(ptr)))
	}
}

func (d *Dialog) readForm() config.Config {
	cfg := d.currentCfg
	if v, err := strconv.Atoi(strings.TrimSpace(getText(d.ctlAutoClean))); err == nil {
		cfg.AutoCleanThresholdPercent = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(getText(d.ctlAlertFree))); err == nil {
		cfg.AlertFreeThresholdPercent = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(getText(d.ctlCooldownMin))); err == nil {
		cfg.AlertCooldownMinutes = v
	}
	cfg.RespectFullscreen = getCheck(d.ctlFullscreen)
	cfg.StartOnBoot = getCheck(d.ctlAutostart)

	count, _, _ := procSendMessageW.Call(d.ctlListWL, lbGetCount, 0, 0)
	wl := make([]string, 0, count)
	for i := uintptr(0); i < count; i++ {
		n, _, _ := procSendMessageW.Call(d.ctlListWL, lbGetTextLen, i, 0)
		if n == 0 || n > 512 {
			continue
		}
		buf := make([]uint16, n+1)
		_, _, _ = procSendMessageW.Call(d.ctlListWL, lbGetText, i, uintptr(unsafe.Pointer(&buf[0])))
		s := strings.TrimSpace(syscall.UTF16ToString(buf))
		if s != "" {
			wl = append(wl, s)
		}
	}
	cfg.WhitelistApps = wl
	cfg.Normalize()
	return cfg
}

func (d *Dialog) handleCommand(id int) {
	switch id {
	case idBtnAddWL:
		name := strings.TrimSpace(getText(d.ctlEditWL))
		if name == "" {
			return
		}
		ptr, _ := syscall.UTF16PtrFromString(name)
		_, _, _ = procSendMessageW.Call(d.ctlListWL, lbAddString, 0, uintptr(unsafe.Pointer(ptr)))
		setText(d.ctlEditWL, "")

	case idBtnDelWL:
		sel, _, _ := procSendMessageW.Call(d.ctlListWL, lbGetCurSel, 0, 0)
		if int32(sel) >= 0 {
			_, _, _ = procSendMessageW.Call(d.ctlListWL, lbDeleteString, sel, 0)
		}

	case idBtnReset:
		def := config.DefaultConfig()
		def.DeepCleanMode = d.currentCfg.DeepCleanMode
		d.populate(def)

	case idBtnToggleDeep:
		if d.currentCfg.DeepCleanMode && autostart.IsElevated() {
			if d.cb.OnDisableDeepClean != nil {
				if err := d.cb.OnDisableDeepClean(); err != nil {
					showMsgBox(d.hwnd, "切换失败", err.Error(), mbIconWarning)
					return
				}
			}
			d.currentCfg.DeepCleanMode = false
			d.populate(d.currentCfg)
			showMsgBox(d.hwnd, "已切换", "已关闭深度清理模式，并已清理管理员计划任务。", mbIconInformation)
		} else {
			if d.cb.OnEnableDeepClean != nil {
				if err := d.cb.OnEnableDeepClean(); err != nil {
					showMsgBox(d.hwnd, "提权失败", err.Error(), mbIconWarning)
					return
				}
			}
		}

	case idBtnSave:
		cfg := d.readForm()
		if d.cb.OnSave != nil {
			if err := d.cb.OnSave(cfg); err != nil {
				showMsgBox(d.hwnd, "保存失败", err.Error(), mbIconWarning)
				return
			}
		}
		_, _, _ = procDestroyWindow.Call(d.hwnd)

	case idBtnCancel:
		_, _, _ = procDestroyWindow.Call(d.hwnd)
	}
}

func (d *Dialog) cleanupResources() {
	if d.fontRegular != 0 {
		_, _, _ = procDeleteObject.Call(d.fontRegular)
		d.fontRegular = 0
	}
	if d.fontBold != 0 {
		_, _, _ = procDeleteObject.Call(d.fontBold)
		d.fontBold = 0
	}
	if d.bgBrush != 0 {
		_, _, _ = procDeleteObject.Call(d.bgBrush)
		d.bgBrush = 0
	}
}

func settingsWndProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	activeDlgMu.RLock()
	d := activeDlg
	activeDlgMu.RUnlock()

	if d == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
		return r
	}

	switch msg {
	case wmCtlColorStatic, wmCtlColorBtn:
		_, _, _ = procSetBkMode.Call(wparam, 1) // TRANSPARENT
		_, _, _ = procSetTextColor.Call(wparam, 0x00201E1D)
		return d.bgBrush

	case wmCommand:
		cmdID := int(wparam & 0xFFFF)
		d.handleCommand(cmdID)
		return 0

	case wmClose:
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		d.cleanupResources()
		activeDlgMu.Lock()
		if activeDlg == d {
			activeDlg = nil
		}
		activeDlgMu.Unlock()
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func setText(hwnd uintptr, text string) {
	ptr, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(ptr)))
}

func getText(hwnd uintptr) string {
	n, _, _ := procGetWindowTextLength.Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	_, _, _ = procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func setCheck(hwnd uintptr, checked bool) {
	v := uintptr(bstUnchecked)
	if checked {
		v = bstChecked
	}
	_, _, _ = procSendMessageW.Call(hwnd, bmSetCheck, v, 0)
}

func getCheck(hwnd uintptr) bool {
	v, _, _ := procSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
	return v == bstChecked
}

func showMsgBox(hwnd uintptr, title, text string, icon uint32) {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	mPtr, _ := syscall.UTF16PtrFromString(text)
	_, _, _ = procMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), uintptr(mbOK|icon))
}
