package sysmem

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modPsapi                    = syscall.NewLazyDLL("psapi.dll")
	procGetProcessMemoryInfo    = modPsapi.NewProc("GetProcessMemoryInfo")
	modVersion                  = syscall.NewLazyDLL("version.dll")
	procGetFileVersionInfoSizeW = modVersion.NewProc("GetFileVersionInfoSizeW")
	procGetFileVersionInfoW     = modVersion.NewProc("GetFileVersionInfoW")
	procVerQueryValueW          = modVersion.NewProc("VerQueryValueW")
)

type processMemoryCountersEx struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
}

// RawProcess 表示从系统采集到的单个进程原始信息。
type RawProcess struct {
	PID         uint32
	ExeName     string
	FullPath    string
	DisplayName string
	MemoryBytes uint64
}

// AppMemoryUsage 表示按应用聚合后的内存占用条目。
type AppMemoryUsage struct {
	Key          string   // 标准化唯一标识（小写应用名或进程名）
	Name         string   // 面向用户展示的应用名称（如 Blender、Chrome、Python）
	ExeName      string   // 主可执行文件名（如 blender.exe）
	MemoryBytes  uint64   // 聚合后的总物理工作集内存
	ProcessCount int      // 聚合的进程数量
	PIDs         []uint32 // 属于该应用的所有 PID
}

// protectedSystemProcesses 为 Windows 关键系统进程硬保护名单，绝不展示在可退出列表中。
var protectedSystemProcesses = map[string]struct{}{
	"system":                    {},
	"registry":                  {},
	"memory compression":        {},
	"idle":                      {},
	"system idle process":       {},
	"smss.exe":                  {},
	"csrss.exe":                 {},
	"wininit.exe":               {},
	"winlogon.exe":              {},
	"services.exe":              {},
	"lsass.exe":                 {},
	"lsaiso.exe":                {},
	"svchost.exe":               {},
	"dwm.exe":                   {},
	"explorer.exe":              {},
	"fontdrvhost.exe":           {},
	"sihost.exe":                {},
	"taskhostw.exe":             {},
	"ctfmon.exe":                {},
	"conhost.exe":               {},
	"runtimebroker.exe":         {},
	"searchhost.exe":            {},
	"searchapp.exe":             {},
	"searchindexer.exe":         {},
	"startmenuexperiencehost.exe": {},
	"shellexperiencehost.exe":   {},
	"textinputhost.exe":         {},
	"applicationframehost.exe":  {},
	"audiodg.exe":               {},
	"spoolsv.exe":               {},
	"msmpeng.exe":               {},
	"nissrv.exe":                {},
	"securityhealthservice.exe": {},
	"securityhealthsystray.exe": {},
	"smartscreen.exe":           {},
	"dllhost.exe":               {},
	"wudfhost.exe":              {},
	"dashost.exe":               {},
	"wmiprvse.exe":              {},
	"trustedinstaller.exe":      {},
	"tiworker.exe":              {},
	"memoryguard.exe":           {},
}

// friendlyExeNames 为常见桌面/开发应用提供简洁直观的名称。
var friendlyExeNames = map[string]string{
	"chrome.exe":      "Google Chrome",
	"msedge.exe":      "Microsoft Edge",
	"firefox.exe":     "Firefox",
	"brave.exe":       "Brave",
	"code.exe":        "VS Code",
	"cursor.exe":      "Cursor",
	"blender.exe":     "Blender",
	"chatgpt.exe":     "ChatGPT",
	"python.exe":      "Python",
	"pythonw.exe":     "Python",
	"node.exe":        "Node.js",
	"java.exe":        "Java",
	"javaw.exe":       "Java",
	"go.exe":          "Go",
	"wechat.exe":        "微信",
	"weixin.exe":        "微信",
	"wechatappex.exe":   "微信",
	"wechatbrowser.exe": "微信",
	"wechatocr.exe":     "微信",
	"qq.exe":          "QQ",
	"lark.exe":        "飞书",
	"feishu.exe":      "飞书",
	"dingtalk.exe":    "钉钉",
	"slack.exe":       "Slack",
	"discord.exe":     "Discord",
	"telegram.exe":    "Telegram",
	"spotify.exe":     "Spotify",
	"steam.exe":       "Steam",
	"steamwebhelper.exe": "Steam",
	"photoshop.exe":   "Photoshop",
	"premiere.exe":    "Premiere Pro",
	"afterfx.exe":     "After Effects",
	"idea64.exe":      "IntelliJ IDEA",
	"goland64.exe":    "GoLand",
	"pycharm64.exe":   "PyCharm",
	"webstorm64.exe":  "WebStorm",
	"devenv.exe":      "Visual Studio",
	"docker desktop.exe": "Docker Desktop",
	"vmmem":           "WSL / Docker VM",
	"vmmemwsl":        "WSL VM",
	"obs64.exe":       "OBS Studio",
	"notion.exe":      "Notion",
	"obsidian.exe":    "Obsidian",
	"wps.exe":         "WPS Office",
	"winword.exe":     "Word",
	"excel.exe":       "Excel",
	"powerpnt.exe":    "PowerPoint",
	"msedgewebview2.exe": "WebView2",
	"notepad.exe":     "记事本",
	"windowsterminal.exe": "Windows Terminal",
	"powershell.exe":  "PowerShell",
	"pwsh.exe":        "PowerShell",
}

var (
	descCacheMu sync.RWMutex
	descCache   = make(map[string]string)
)

// IsProtectedProcess 判断进程是否为禁止关闭的系统关键进程或自身进程。
func IsProtectedProcess(pid uint32, exeName string, selfPID uint32) bool {
	if pid == 0 || pid == 4 || pid == selfPID {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(exeName))
	if lower == "" {
		return true
	}
	_, protected := protectedSystemProcesses[lower]
	return protected
}

// ResolveAppDisplayName 根据可执行文件名与可选 PE 元数据解析简洁的应用展示名称。
func ResolveAppDisplayName(exeName string, peDescription string) string {
	lower := strings.ToLower(strings.TrimSpace(exeName))
	if name, ok := friendlyExeNames[lower]; ok {
		return name
	}

	desc := strings.TrimSpace(peDescription)
	if desc != "" && !isGenericDescription(desc) {
		if len([]rune(desc)) > 28 {
			desc = string([]rune(desc)[:28])
		}
		return desc
	}

	base := strings.TrimSuffix(strings.TrimSpace(exeName), filepath.Ext(exeName))
	if base == "" {
		return exeName
	}
	// 首字母大写美化（如 myapp -> Myapp，若本身已有大写字母则保留原样）
	if base == strings.ToLower(base) && len(base) > 0 {
		return strings.ToUpper(base[:1]) + base[1:]
	}
	return base
}

func isGenericDescription(desc string) bool {
	l := strings.ToLower(desc)
	switch l {
	case "host process for windows services",
		"windows command processor",
		"console window host",
		"application",
		"electron",
		"node.js javascript runtime":
		return true
	}
	return false
}

// AggregateTopApps 将原始进程列表按应用聚合、过滤系统保护进程与用户白名单，并返回前 limit 名。
func AggregateTopApps(raw []RawProcess, selfPID uint32, whitelist []string, limit int) []AppMemoryUsage {
	wlSet := make(map[string]struct{}, len(whitelist))
	for _, item := range whitelist {
		k := strings.ToLower(strings.TrimSpace(item))
		if k != "" {
			wlSet[k] = struct{}{}
			wlSet[strings.TrimSuffix(k, ".exe")] = struct{}{}
		}
	}

	grouped := make(map[string]*AppMemoryUsage)
	for _, p := range raw {
		if IsProtectedProcess(p.PID, p.ExeName, selfPID) {
			continue
		}
		if p.MemoryBytes == 0 {
			continue
		}

		display := p.DisplayName
		if display == "" {
			display = ResolveAppDisplayName(p.ExeName, "")
		}

		exeLower := strings.ToLower(strings.TrimSpace(p.ExeName))
		exeNoExt := strings.TrimSuffix(exeLower, ".exe")
		dispLower := strings.ToLower(strings.TrimSpace(display))

		if _, blocked := wlSet[exeLower]; blocked {
			continue
		}
		if _, blocked := wlSet[exeNoExt]; blocked {
			continue
		}
		if _, blocked := wlSet[dispLower]; blocked {
			continue
		}

		key := dispLower
		entry, ok := grouped[key]
		if !ok {
			entry = &AppMemoryUsage{
				Key:     key,
				Name:    display,
				ExeName: p.ExeName,
			}
			grouped[key] = entry
		}
		entry.MemoryBytes += p.MemoryBytes
		entry.ProcessCount++
		entry.PIDs = append(entry.PIDs, p.PID)
	}

	result := make([]AppMemoryUsage, 0, len(grouped))
	for _, entry := range grouped {
		result = append(result, *entry)
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].MemoryBytes != result[j].MemoryBytes {
			return result[i].MemoryBytes > result[j].MemoryBytes
		}
		return result[i].Name < result[j].Name
	})

	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result
}

// ListTopApps 采集本机所有活动进程并按应用聚合返回占内存最多的前 limit 个应用。
func ListTopApps(whitelist []string, limit int) ([]AppMemoryUsage, error) {
	raw, err := enumerateProcesses()
	if err != nil {
		return nil, err
	}
	return AggregateTopApps(raw, uint32(os.Getpid()), whitelist, limit), nil
}

func enumerateProcesses() ([]RawProcess, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot 失败: %w", err)
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil, fmt.Errorf("Process32First 失败: %w", err)
	}

	selfPID := uint32(os.Getpid())
	results := make([]RawProcess, 0, 128)
	for {
		pid := entry.ProcessID
		exeName := windows.UTF16ToString(entry.ExeFile[:])
		if !IsProtectedProcess(pid, exeName, selfPID) {
			memBytes, fullPath := readProcessMemoryAndPath(pid)
			if memBytes > 0 {
				peDesc := ""
				if _, known := friendlyExeNames[strings.ToLower(exeName)]; !known && fullPath != "" {
					peDesc = lookupCachedPEDescription(fullPath)
				}
				results = append(results, RawProcess{
					PID:         pid,
					ExeName:     exeName,
					FullPath:    fullPath,
					DisplayName: ResolveAppDisplayName(exeName, peDesc),
					MemoryBytes: memBytes,
				})
			}
		}

		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return results, nil
}

func readProcessMemoryAndPath(pid uint32) (uint64, string) {
	const access = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_VM_READ
	h, err := windows.OpenProcess(access, false, pid)
	if err != nil {
		// 回退为最小查询权限（部分进程允许读取工作集但不允许 VM_READ）
		h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			return 0, ""
		}
	}
	defer windows.CloseHandle(h)

	var counters processMemoryCountersEx
	counters.CB = uint32(unsafe.Sizeof(counters))
	r1, _, _ := procGetProcessMemoryInfo.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&counters)),
		uintptr(counters.CB),
	)
	if r1 == 0 {
		return 0, ""
	}

	var buf [windows.MAX_PATH]uint16
	size := uint32(len(buf))
	fullPath := ""
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err == nil && size > 0 {
		fullPath = windows.UTF16ToString(buf[:size])
	}
	return uint64(counters.WorkingSetSize), fullPath
}

func lookupCachedPEDescription(fullPath string) string {
	key := strings.ToLower(fullPath)
	descCacheMu.RLock()
	if val, ok := descCache[key]; ok {
		descCacheMu.RUnlock()
		return val
	}
	descCacheMu.RUnlock()

	val := queryPEDescription(fullPath)
	descCacheMu.Lock()
	// 控制缓存上限，防止极端情况下持续增长
	if len(descCache) > 512 {
		descCache = make(map[string]string)
	}
	descCache[key] = val
	descCacheMu.Unlock()
	return val
}

func queryPEDescription(fullPath string) string {
	pathPtr, err := syscall.UTF16PtrFromString(fullPath)
	if err != nil {
		return ""
	}
	var handle uint32
	size, _, _ := procGetFileVersionInfoSizeW.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&handle)),
	)
	if size == 0 {
		return ""
	}
	buf := make([]byte, size)
	r1, _, _ := procGetFileVersionInfoW.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		0,
		size,
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if r1 == 0 {
		return ""
	}

	lang, codepage := uint16(0x0409), uint16(0x04b0)
	transQuery, _ := syscall.UTF16PtrFromString(`\VarFileInfo\Translation`)
	var transPtr unsafe.Pointer
	var transLen uint32
	r1, _, _ = procVerQueryValueW.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(transQuery)),
		uintptr(unsafe.Pointer(&transPtr)),
		uintptr(unsafe.Pointer(&transLen)),
	)
	if r1 != 0 && transLen >= 4 && transPtr != nil {
		pair := (*[2]uint16)(transPtr)
		lang = pair[0]
		codepage = pair[1]
	}

	// 优先读取 ProductName（更简洁如 "Blender" / "Visual Studio Code"），其次 FileDescription
	for _, field := range []string{"ProductName", "FileDescription"} {
		subBlock := fmt.Sprintf(`\StringFileInfo\%04x%04x\%s`, lang, codepage, field)
		qPtr, err := syscall.UTF16PtrFromString(subBlock)
		if err != nil {
			continue
		}
		var valPtr unsafe.Pointer
		var valLen uint32
		ok, _, _ := procVerQueryValueW.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(qPtr)),
			uintptr(unsafe.Pointer(&valPtr)),
			uintptr(unsafe.Pointer(&valLen)),
		)
		if ok != 0 && valPtr != nil && valLen > 1 {
			slice := unsafe.Slice((*uint16)(valPtr), valLen)
			s := strings.TrimSpace(windows.UTF16ToString(slice))
			if s != "" && !isGenericDescription(s) {
				return s
			}
		}
	}
	return ""
}
