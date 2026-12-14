package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath    = `Software\Microsoft\Windows\CurrentVersion\Run`
	regValueName  = "MemoryGuard"
	schedTaskName = "MemoryGuardDeepClean"
)

// IsElevated 返回当前进程是否以管理员权限运行。
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// RelaunchElevated 以管理员身份（触发 UAC）重新启动当前可执行文件。
func RelaunchElevated(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	exePtr, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params := strings.Join(args, " ")
	var paramsPtr *uint16
	if params != "" {
		paramsPtr, err = windows.UTF16PtrFromString(params)
		if err != nil {
			return err
		}
	}
	dirPtr, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verbPtr, exePtr, paramsPtr, dirPtr, windows.SW_SHOWNORMAL)
}

// SyncAutostart 根据开关与深度清理模式，同步 Windows 登录自启配置。
// 普通模式使用 HKCU Run 注册表项；深度清理模式使用免 UAC 的最高权限计划任务。
func SyncAutostart(enabled bool, deepClean bool) error {
	if !enabled {
		_ = removeRegistryAutostart()
		_ = removeScheduledTask()
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}

	if deepClean {
		if !IsElevated() {
			return fmt.Errorf("注册免 UAC 深度清理计划任务需要管理员权限")
		}
		_ = removeRegistryAutostart()
		return createElevatedScheduledTask(exe)
	}

	_ = removeScheduledTask()
	return setRegistryAutostart(exe)
}

// IsRegistryAutostartEnabled 检查当前用户注册表自启是否开启。
func IsRegistryAutostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(regValueName)
	return err == nil && strings.TrimSpace(val) != ""
}

// IsScheduledTaskEnabled 检查免 UAC 管理员计划任务是否已存在。
func IsScheduledTaskEnabled() bool {
	cmd := exec.Command("schtasks.exe", "/Query", "/TN", schedTaskName)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

func setRegistryAutostart(exePath string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(regValueName, fmt.Sprintf(`"%s"`, exePath))
}

func removeRegistryAutostart() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.DeleteValue(regValueName)
}

func createElevatedScheduledTask(exePath string) error {
	tr := fmt.Sprintf(`"%s"`, exePath)
	cmd := exec.Command(
		"schtasks.exe",
		"/Create",
		"/TN", schedTaskName,
		"/TR", tr,
		"/SC", "ONLOGON",
		"/RL", "HIGHEST",
		"/F",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("创建计划任务失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func removeScheduledTask() error {
	cmd := exec.Command("schtasks.exe", "/Delete", "/TN", schedTaskName, "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
