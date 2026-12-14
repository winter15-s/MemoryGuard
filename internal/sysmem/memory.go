package sysmem

import (
	"fmt"
	"math"
	"syscall"
	"unsafe"
)

var (
	modKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procGlobalMemoryStatusEx     = modKernel32.NewProc("GlobalMemoryStatusEx")
	modShell32                   = syscall.NewLazyDLL("shell32.dll")
	procSHQueryUserNotifState    = modShell32.NewProc("SHQueryUserNotificationState")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

// MemoryStats 描述某一时刻的全局物理内存状态。
type MemoryStats struct {
	TotalBytes     uint64
	AvailableBytes uint64
	UsedBytes      uint64
	UsedPercent    float64
	FreePercent    float64
	MemoryLoad     uint32
}

// FreePercentInt 返回四舍五入后的可用余量整数百分比（例如 15）。
func (m MemoryStats) FreePercentInt() int {
	v := int(math.Round(m.FreePercent))
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// UsedPercentInt 返回四舍五入后的已用内存整数百分比（例如 85）。
func (m MemoryStats) UsedPercentInt() int {
	v := int(math.Round(m.UsedPercent))
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// ReadMemoryStats 调用 GlobalMemoryStatusEx 读取当前系统物理内存统计。
func ReadMemoryStats() (MemoryStats, error) {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r1, _, err := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 {
		return MemoryStats{}, fmt.Errorf("GlobalMemoryStatusEx 失败: %w", err)
	}

	used := uint64(0)
	if ms.TotalPhys > ms.AvailPhys {
		used = ms.TotalPhys - ms.AvailPhys
	}

	var usedPct, freePct float64
	if ms.TotalPhys > 0 {
		freePct = (float64(ms.AvailPhys) / float64(ms.TotalPhys)) * 100.0
		usedPct = 100.0 - freePct
	}

	return MemoryStats{
		TotalBytes:     ms.TotalPhys,
		AvailableBytes: ms.AvailPhys,
		UsedBytes:      used,
		UsedPercent:    usedPct,
		FreePercent:    freePct,
		MemoryLoad:     ms.MemoryLoad,
	}, nil
}

// FormatBytes 将字节数格式化为易读字符串（与参考图一致：>= 1GB 保留两位小数 GB，否则 MB）。
func FormatBytes(b uint64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.0f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.0f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// IsFullscreenAppActive 检测当前是否处于全屏独占（如全屏游戏、PPT 演示）状态。
func IsFullscreenAppActive() bool {
	const (
		qunsRunningD3DFullScreen = 3
		qunsPresentationMode     = 4
	)
	var state uint32
	r1, _, _ := procSHQueryUserNotifState.Call(uintptr(unsafe.Pointer(&state)))
	if r1 != 0 {
		return false
	}
	return state == qunsRunningD3DFullScreen || state == qunsPresentationMode
}
