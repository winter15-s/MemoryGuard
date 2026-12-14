package tray

import (
	"fmt"
	"syscall"
	"unsafe"

	"memory-tool/internal/sysmem"
)

var (
	modShell32             = syscall.NewLazyDLL("shell32.dll")
	modUser32              = syscall.NewLazyDLL("user32.dll")
	modGdi32               = syscall.NewLazyDLL("gdi32.dll")
	procShellNotifyIconW   = modShell32.NewProc("Shell_NotifyIconW")
	procCreatePopupMenu    = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW        = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenu     = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu        = modUser32.NewProc("DestroyMenu")
	procGetCursorPos       = modUser32.NewProc("GetCursorPos")
	procSetForegroundWin   = modUser32.NewProc("SetForegroundWindow")
	procPostMessageW       = modUser32.NewProc("PostMessageW")
	procCreateIconIndirect = modUser32.NewProc("CreateIconIndirect")
	procDestroyIcon        = modUser32.NewProc("DestroyIcon")
	procCreateDIBSection   = modGdi32.NewProc("CreateDIBSection")
	procCreateBitmap       = modGdi32.NewProc("CreateBitmap")
	procDeleteObject       = modGdi32.NewProc("DeleteObject")
	procGetDC              = modUser32.NewProc("GetDC")
	procReleaseDC          = modUser32.NewProc("ReleaseDC")
)

const (
	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo = 0x00000001

	WM_TRAYICON  = 0x8000 + 101 // WM_APP + 101
	wmLButtonDbl = 0x0203
	wmRButtonUp  = 0x0205
	wmNull       = 0x0000

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100
	tpmNonotify    = 0x0080
)

// 菜单命令 ID
const (
	CmdCleanNow    = 1001
	CmdOpenAlert   = 1002
	CmdSnooze30m   = 1003
	CmdSnooze60m   = 1004
	CmdResumeAlert = 1005
	CmdToggleBoot  = 1006
	CmdSettings    = 1007
	CmdExit        = 1008
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type notifyIconData struct {
	CbSize           uint32
	Hwnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         guid
	HBalloonIcon     uintptr
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

type point struct {
	X, Y int32
}

// MenuState 描述右键弹出菜单所需的实时状态。
type MenuState struct {
	Stats       sysmem.MemoryStats
	Snoozed     bool
	StartOnBoot bool
	DeepClean   bool
	Elevated    bool
}

// Controller 管理系统托盘图标、动态数字渲染与右键菜单交互。
type Controller struct {
	hwnd        uintptr
	iconID      uint32
	added       bool
	currentIcon uintptr
	lastPct     int
}

// NewController 创建托盘控制器并注册初始图标。
func NewController(hwnd uintptr) *Controller {
	return &Controller{
		hwnd:    hwnd,
		iconID:  1,
		lastPct: -1,
	}
}

// Add 将托盘图标添加到 Windows 通知区域。
func (c *Controller) Add(stats sysmem.MemoryStats) error {
	pct := stats.UsedPercentInt()
	icon := renderPercentIcon(pct)
	if icon == 0 {
		return fmt.Errorf("创建托盘数字图标失败")
	}

	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = c.hwnd
	nid.UID = c.iconID
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = WM_TRAYICON
	nid.HIcon = icon
	copyUTF16(nid.SzTip[:], formatTooltip(stats))

	r1, _, err := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if r1 == 0 {
		_, _, _ = procDestroyIcon.Call(icon)
		return fmt.Errorf("Shell_NotifyIconW(NIM_ADD) 失败: %w", err)
	}

	if c.currentIcon != 0 {
		_, _, _ = procDestroyIcon.Call(c.currentIcon)
	}
	c.currentIcon = icon
	c.lastPct = pct
	c.added = true
	return nil
}

// Update 根据最新内存状态刷新托盘数字徽章与悬停提示。
func (c *Controller) Update(stats sysmem.MemoryStats) {
	if !c.added {
		_ = c.Add(stats)
		return
	}

	pct := stats.UsedPercentInt()
	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = c.hwnd
	nid.UID = c.iconID
	nid.UFlags = nifTip
	copyUTF16(nid.SzTip[:], formatTooltip(stats))

	var newIcon uintptr
	if pct != c.lastPct {
		newIcon = renderPercentIcon(pct)
		if newIcon != 0 {
			nid.UFlags |= nifIcon
			nid.HIcon = newIcon
		}
	}

	r1, _, _ := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	if r1 != 0 && newIcon != 0 {
		if c.currentIcon != 0 {
			_, _, _ = procDestroyIcon.Call(c.currentIcon)
		}
		c.currentIcon = newIcon
		c.lastPct = pct
	} else if newIcon != 0 {
		_, _, _ = procDestroyIcon.Call(newIcon)
	}
}

// ShowBalloon 弹出系统托盘轻量通知气泡。
func (c *Controller) ShowBalloon(title, message string) {
	if !c.added {
		return
	}
	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = c.hwnd
	nid.UID = c.iconID
	nid.UFlags = nifInfo
	nid.DwInfoFlags = niifInfo
	copyUTF16(nid.SzInfoTitle[:], title)
	copyUTF16(nid.SzInfo[:], message)
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

// Remove 从通知区域卸载托盘图标并销毁图标句柄。
func (c *Controller) Remove() {
	if c.added {
		var nid notifyIconData
		nid.CbSize = uint32(unsafe.Sizeof(nid))
		nid.Hwnd = c.hwnd
		nid.UID = c.iconID
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		c.added = false
	}
	if c.currentIcon != 0 {
		_, _, _ = procDestroyIcon.Call(c.currentIcon)
		c.currentIcon = 0
	}
}

// HandleMouseEvent 解析托盘鼠标回调；返回是否需要打开弹窗或右键菜单。
func (c *Controller) HandleMouseEvent(lparam uintptr) (openAlert bool, showMenu bool) {
	switch uint32(lparam & 0xFFFF) {
	case wmLButtonDbl:
		return true, false
	case wmRButtonUp:
		return false, true
	default:
		return false, false
	}
}

// ShowContextMenu 在当前鼠标位置弹出右键菜单并返回用户选择的命令 ID（0 表示取消）。
func (c *Controller) ShowContextMenu(state MenuState) int {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return 0
	}
	defer procDestroyMenu.Call(hMenu)

	modeTag := ""
	if state.DeepClean && state.Elevated {
		modeTag = " · 深度模式"
	}
	header := fmt.Sprintf("内存占用 %d%% · 可用 %s%s",
		state.Stats.UsedPercentInt(),
		sysmem.FormatBytes(state.Stats.AvailableBytes),
		modeTag,
	)
	appendMenuItem(hMenu, mfString|mfGrayed, 0, header)
	appendMenuItem(hMenu, mfSeparator, 0, "")

	appendMenuItem(hMenu, mfString, CmdCleanNow, "立即释放内存")
	appendMenuItem(hMenu, mfString, CmdOpenAlert, "打开内存提醒弹窗")
	appendMenuItem(hMenu, mfSeparator, 0, "")

	if state.Snoozed {
		appendMenuItem(hMenu, mfString, CmdResumeAlert, "恢复自动提醒")
	} else {
		appendMenuItem(hMenu, mfString, CmdSnooze30m, "暂停提醒 30 分钟")
		appendMenuItem(hMenu, mfString, CmdSnooze60m, "暂停提醒 1 小时")
	}

	bootFlags := uintptr(mfString)
	if state.StartOnBoot {
		bootFlags |= mfChecked
	}
	appendMenuItem(hMenu, bootFlags, CmdToggleBoot, "开机自动启动")
	appendMenuItem(hMenu, mfString, CmdSettings, "偏好设置…")
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, CmdExit, "退出 MemoryGuard")

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWin.Call(c.hwnd)

	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmRightButton|tpmReturnCmd|tpmNonotify,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		c.hwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(c.hwnd, wmNull, 0, 0)
	return int(cmd)
}

func appendMenuItem(hMenu, flags, id uintptr, text string) {
	if flags&mfSeparator != 0 {
		_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
		return
	}
	ptr, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _, _ = procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(ptr)))
}

func formatTooltip(stats sysmem.MemoryStats) string {
	if stats.TotalBytes == 0 {
		return "MemoryGuard 正在监控内存"
	}
	return fmt.Sprintf("MemoryGuard · 已用 %d%% (%s / %s) · 余量 %d%%",
		stats.UsedPercentInt(),
		sysmem.FormatBytes(stats.UsedBytes),
		sysmem.FormatBytes(stats.TotalBytes),
		stats.FreePercentInt(),
	)
}

func copyUTF16(dst []uint16, s string) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	n := len(u16)
	if n > len(dst) {
		n = len(dst) - 1
	}
	copy(dst[:n], u16[:n])
	if len(dst) > 0 {
		dst[len(dst)-1] = 0
	}
}

// 5x7 清晰粗体点阵数字，专用于 32x32 托盘小图标（16x16 显示缩放下依然锐利易读）。
var digitFont5x7 = [10][7]uint8{
	{0b01110, 0b10001, 0b10011, 0b10101, 0b11001, 0b10001, 0b01110}, // 0
	{0b00100, 0b01100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110}, // 1
	{0b01110, 0b10001, 0b00001, 0b00110, 0b01000, 0b10000, 0b11111}, // 2
	{0b01110, 0b10001, 0b00001, 0b00110, 0b00001, 0b10001, 0b01110}, // 3
	{0b00010, 0b00110, 0b01010, 0b10010, 0b11111, 0b00010, 0b00010}, // 4
	{0b11111, 0b10000, 0b11110, 0b00001, 0b00001, 0b10001, 0b01110}, // 5
	{0b00110, 0b01000, 0b10000, 0b11110, 0b10001, 0b10001, 0b01110}, // 6
	{0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b01000, 0b01000}, // 7
	{0b01110, 0b10001, 0b10001, 0b01110, 0b10001, 0b10001, 0b01110}, // 8
	{0b01110, 0b10001, 0b10001, 0b01111, 0b00001, 0b00010, 0b01100}, // 9
}

// renderPercentIcon 动态绘制 32x32 圆角数字徽章图标（随占用率绿/橙/红变色）。
func renderPercentIcon(pct int) uintptr {
	if pct < 0 {
		pct = 0
	}
	if pct > 99 {
		pct = 99
	}

	const size = 32
	screenDC, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screenDC)

	var bi bitmapInfo
	bi.Header.Size = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.Width = size
	bi.Header.Height = -size // top-down
	bi.Header.Planes = 1
	bi.Header.BitCount = 32

	var bitsPtr unsafe.Pointer
	hColor, _, _ := procCreateDIBSection.Call(
		screenDC,
		uintptr(unsafe.Pointer(&bi)),
		0,
		uintptr(unsafe.Pointer(&bitsPtr)),
		0,
		0,
	)
	if hColor == 0 || bitsPtr == nil {
		return 0
	}
	defer procDeleteObject.Call(hColor)

	pixels := unsafe.Slice((*byte)(bitsPtr), size*size*4)

	// 根据内存压力选择背景色：正常翠绿蓝 / 偏高琥珀橙 / 危急警示红
	var bgR, bgG, bgB byte
	switch {
	case pct >= 85:
		bgR, bgG, bgB = 217, 48, 37 // #D93025
	case pct >= 70:
		bgR, bgG, bgB = 230, 126, 34 // #E67E22
	default:
		bgR, bgG, bgB = 38, 132, 108 // #26846C
	}

	// 绘制 32x32 圆角徽章背景（半径 6px，带轻微边缘抗锯齿）
	const (
		margin = 1.0
		radius = 6.5
	)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			a := roundedRectAlpha(float64(x)+0.5, float64(y)+0.5, margin, margin, size-margin*2, size-margin*2, radius)
			if a <= 0 {
				continue
			}
			idx := (y*size + x) * 4
			alpha := byte(a * 255)
			pixels[idx] = bgB
			pixels[idx+1] = bgG
			pixels[idx+2] = bgR
			pixels[idx+3] = alpha
		}
	}

	// 居中绘制两位（或一位）清晰白色数字，每像素放大为 2x3 块
	digits := make([]int, 0, 2)
	if pct >= 10 {
		digits = append(digits, pct/10, pct%10)
	} else {
		digits = append(digits, pct)
	}

	const (
		scaleX = 2
		scaleY = 3
		glyphW = 5 * scaleX // 10
		glyphH = 7 * scaleY // 21
		gap    = 2
	)
	totalW := len(digits)*glyphW + (len(digits)-1)*gap
	startX := (size - totalW) / 2
	startY := (size - glyphH) / 2

	for di, d := range digits {
		ox := startX + di*(glyphW+gap)
		bitmap := digitFont5x7[d]
		for row := 0; row < 7; row++ {
			for col := 0; col < 5; col++ {
				if (bitmap[row]>>(4-col))&1 == 0 {
					continue
				}
				for sy := 0; sy < scaleY; sy++ {
					for sx := 0; sx < scaleX; sx++ {
						px := ox + col*scaleX + sx
						py := startY + row*scaleY + sy
						if px >= 0 && px < size && py >= 0 && py < size {
							idx := (py*size + px) * 4
							pixels[idx] = 255
							pixels[idx+1] = 255
							pixels[idx+2] = 255
							pixels[idx+3] = 255
						}
					}
				}
			}
		}
	}

	// 创建空白单色掩码位图（32x32 全 0，Alpha 由 32-bit color bitmap 控制）
	maskBytes := make([]byte, size*size/8)
	hMask, _, _ := procCreateBitmap.Call(size, size, 1, 1, uintptr(unsafe.Pointer(&maskBytes[0])))
	if hMask == 0 {
		return 0
	}
	defer procDeleteObject.Call(hMask)

	ii := iconInfo{
		FIcon:    1,
		HbmMask:  hMask,
		HbmColor: hColor,
	}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return hIcon
}

func roundedRectAlpha(px, py, rx, ry, rw, rh, rad float64) float64 {
	// 计算点到圆角矩形的有符号距离（负值为内部）
	cx := rx + rw/2
	cy := ry + rh/2
	dx := abs(px-cx) - (rw/2 - rad)
	dy := abs(py-cy) - (rh/2 - rad)

	var dist float64
	if dx > 0 && dy > 0 {
		dist = sqrt(dx*dx+dy*dy) - rad
	} else {
		m := dx
		if dy > m {
			m = dy
		}
		dist = m - rad
	}
	// 1px 平滑过渡抗锯齿
	if dist <= -0.5 {
		return 1
	}
	if dist >= 0.5 {
		return 0
	}
	return 0.5 - dist
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func sqrt(v float64) float64 {
	// 牛顿迭代足够精确且不引入多余依赖
	if v <= 0 {
		return 0
	}
	z := v
	for i := 0; i < 8; i++ {
		z = 0.5 * (z + v/z)
	}
	return z
}
