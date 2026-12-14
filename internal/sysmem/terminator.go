package sysmem

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modUser32                    = syscall.NewLazyDLL("user32.dll")
	procEnumWindows              = modUser32.NewProc("EnumWindows")
	procGetWindowThreadProcessId = modUser32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible          = modUser32.NewProc("IsWindowVisible")
	procPostMessageW             = modUser32.NewProc("PostMessageW")
)

const wmClose = 0x0010

// RequestGracefulClose 向属于目标 PIDs 的所有顶层可见窗口发送 WM_CLOSE，让应用有机会提示保存工作。
// 返回收到 WM_CLOSE 的窗口数量；若为 0 说明目标为无窗口后台进程。
func RequestGracefulClose(pids []uint32) int {
	selfPID := uint32(os.Getpid())
	target := make(map[uint32]struct{}, len(pids))
	for _, pid := range pids {
		if pid > 4 && pid != selfPID {
			target[pid] = struct{}{}
		}
	}
	if len(target) == 0 {
		return 0
	}

	sent := 0
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		var winPID uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&winPID)))
		if _, match := target[winPID]; !match {
			return 1
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		r1, _, _ := procPostMessageW.Call(hwnd, wmClose, 0, 0)
		if r1 != 0 {
			sent++
		}
		return 1
	})

	_, _, _ = procEnumWindows.Call(cb, 0)
	return sent
}

// AlivePIDs 返回给定 PID 列表中当前依然存活的进程 ID。
func AlivePIDs(pids []uint32) []uint32 {
	alive := make([]uint32, 0, len(pids))
	for _, pid := range pids {
		if pid <= 4 {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			continue
		}
		var code uint32
		err = windows.GetExitCodeProcess(h, &code)
		_ = windows.CloseHandle(h)
		if err == nil && code == 259 { // STILL_ACTIVE = 259
			alive = append(alive, pid)
		}
	}
	return alive
}

// ForceTerminate 在用户明确二次确认后，强制终止仍存活的目标进程。
func ForceTerminate(pids []uint32) (terminated int, firstErr error) {
	selfPID := uint32(os.Getpid())
	for _, pid := range pids {
		if pid <= 4 || pid == selfPID {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("无法打开进程 %d: %w", pid, err)
			}
			continue
		}
		err = windows.TerminateProcess(h, 1)
		_ = windows.CloseHandle(h)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("终止进程 %d 失败: %w", pid, err)
			}
			continue
		}
		terminated++
	}
	return terminated, firstErr
}
