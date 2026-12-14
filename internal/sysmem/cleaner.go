package sysmem

import (
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procEmptyWorkingSet      = modPsapi.NewProc("EmptyWorkingSet")
	modNtdll                 = syscall.NewLazyDLL("ntdll.dll")
	procNtSetSystemInfo      = modNtdll.NewProc("NtSetSystemInformation")
)

const (
	systemMemoryListInformation = 80
	memoryEmptyWorkingSets      = int32(2)
	memoryFlushModifiedList     = int32(3)
	memoryPurgeStandbyList      = int32(4)
)

// CleanResult 记录一次无损内存释放的详细统计。
type CleanResult struct {
	Before         MemoryStats
	After          MemoryStats
	FreedBytes     uint64
	TrimmedCount   int
	DeepCleanUsed  bool
	Duration       time.Duration
}

// CleanMemory 执行无损内存释放：绝不终止任何进程。
// - 标准模式（普通权限）：修剪所有可访问用户态进程的工作集。
// - 深度模式（deepClean=true 且拥有管理员权限）：追加清理系统修改页列表与 Standby List 备用缓存。
func CleanMemory(deepClean bool) (CleanResult, error) {
	start := time.Now()
	before, err := ReadMemoryStats()
	if err != nil {
		return CleanResult{}, err
	}

	trimmed := trimAllAccessibleWorkingSets()
	deepUsed := false
	if deepClean && windows.GetCurrentProcessToken().IsElevated() {
		if purgeSystemStandbyList() {
			deepUsed = true
		}
	}

	// 短暂等待系统回收计数刷新
	time.Sleep(200 * time.Millisecond)

	after, err := ReadMemoryStats()
	if err != nil {
		after = before
	}

	var freed uint64
	if after.AvailableBytes > before.AvailableBytes {
		freed = after.AvailableBytes - before.AvailableBytes
	}

	return CleanResult{
		Before:        before,
		After:         after,
		FreedBytes:    freed,
		TrimmedCount:  trimmed,
		DeepCleanUsed: deepUsed,
		Duration:      time.Since(start),
	}, nil
}

func trimAllAccessibleWorkingSets() int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return 0
	}

	selfPID := uint32(os.Getpid())
	trimmed := 0
	for {
		pid := entry.ProcessID
		if pid > 4 && pid != selfPID {
			const access = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_SET_QUOTA
			h, openErr := windows.OpenProcess(access, false, pid)
			if openErr == nil {
				r1, _, _ := procEmptyWorkingSet.Call(uintptr(h))
				if r1 != 0 {
					trimmed++
				}
				_ = windows.CloseHandle(h)
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	// 也顺带修剪自身工作集，保持极低常驻内存
	if hSelf, err := windows.GetCurrentProcess(); err == nil {
		_, _, _ = procEmptyWorkingSet.Call(uintptr(hSelf))
	}
	return trimmed
}

func purgeSystemStandbyList() bool {
	_ = enablePrivilege("SeProfileSingleProcessPrivilege")
	_ = enablePrivilege("SeIncreaseQuotaPrivilege")

	success := false
	for _, cmd := range []int32{memoryEmptyWorkingSets, memoryFlushModifiedList, memoryPurgeStandbyList} {
		val := cmd
		status, _, _ := procNtSetSystemInfo.Call(
			uintptr(systemMemoryListInformation),
			uintptr(unsafe.Pointer(&val)),
			unsafe.Sizeof(val),
		)
		if status == 0 {
			success = true
		}
	}
	return success
}

func enablePrivilege(name string) error {
	var token windows.Token
	hProc, err := windows.GetCurrentProcess()
	if err != nil {
		return err
	}
	if err := windows.OpenProcessToken(hProc, windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()

	var luid windows.LUID
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if err := windows.LookupPrivilegeValue(nil, namePtr, &luid); err != nil {
		return err
	}

	tp := windows.Tokenprivileges{
		PrivilegeCount: 1,
		Privileges: [1]windows.LUIDAndAttributes{
			{
				Luid:       luid,
				Attributes: windows.SE_PRIVILEGE_ENABLED,
			},
		},
	}
	if err := windows.AdjustTokenPrivileges(token, false, &tp, 0, nil, nil); err != nil {
		return fmt.Errorf("AdjustTokenPrivileges(%s) 失败: %w", name, err)
	}
	return nil
}
