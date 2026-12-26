package stream

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const product = "PICO Connect"

type client struct {
	pid    uint32
	handle windows.Handle
	exe    string
	args   []string
	dir    string
	since  time.Time
}

func iconPath(icon string) string {
	path := strings.TrimSpace(icon)
	if i := strings.LastIndexByte(path, ','); i >= 0 {
		if _, err := strconv.Atoi(strings.TrimSpace(path[i+1:])); err == nil {
			path = strings.TrimSpace(path[:i])
		}
	}
	path = strings.Trim(path, "\"")
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return ""
	}
	return filepath.Clean(path)
}

// 卸载项只提供安装线索。免安装版本和改名后的副本由文件版本资源识别。
func installed() []string {
	const uninstall = "Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall"
	var paths []string
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			parent, err := registry.OpenKey(root, uninstall, registry.ENUMERATE_SUB_KEYS|view)
			if err != nil {
				continue
			}
			names, err := parent.ReadSubKeyNames(-1)
			parent.Close()
			if err != nil {
				continue
			}
			for _, name := range names {
				key, err := registry.OpenKey(root, uninstall+"\\"+name, registry.QUERY_VALUE|view)
				if err != nil {
					continue
				}
				display, _, _ := key.GetStringValue("DisplayName")
				if !strings.EqualFold(display, product) {
					key.Close()
					continue
				}
				icon, kind, err := key.GetStringValue("DisplayIcon")
				key.Close()
				if err != nil {
					continue
				}
				if kind == registry.EXPAND_SZ {
					icon, _ = registry.ExpandString(icon)
				}
				if path := iconPath(icon); path != "" && !slices.Contains(paths, path) {
					paths = append(paths, path)
				}
			}
		}
	}
	return paths
}

func isClientImage(path string) bool {
	var unused windows.Handle
	size, err := windows.GetFileVersionInfoSize(path, &unused)
	if err != nil || size == 0 {
		return false
	}
	data := make([]byte, size)
	block := unsafe.Pointer(&data[0])
	if windows.GetFileVersionInfo(path, 0, size, block) != nil {
		return false
	}
	var langs *[2]uint16
	var length uint32
	if windows.VerQueryValue(block, "\\VarFileInfo\\Translation", unsafe.Pointer(&langs), &length) != nil {
		return false
	}
	for _, l := range unsafe.Slice(langs, length/4) {
		prefix := fmt.Sprintf("\\StringFileInfo\\%04x%04x\\", l[0], l[1])
		field := func(name string) string {
			var p *uint16
			var n uint32
			if windows.VerQueryValue(block, prefix+name, unsafe.Pointer(&p), &n) != nil {
				return ""
			}
			return windows.UTF16ToString(unsafe.Slice(p, n))
		}
		if strings.EqualFold(field("ProductName"), product) && strings.EqualFold(field("CompanyName"), "PICO") {
			return true
		}
	}
	return false
}

func processes() ([]windows.ProcessEntry32, error) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	var entries []windows.ProcessEntry32
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = windows.Process32First(h, &p); err == nil; err = windows.Process32Next(h, &p) {
		entries = append(entries, p)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return entries, nil
}

func imagePath(h windows.Handle) (string, error) {
	var path [32768]uint16
	n := uint32(len(path))
	if err := windows.QueryFullProcessImageName(h, 0, &path[0], &n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(path[:n]), nil
}

// 仅查询已识别客户端及其同路径子进程的启动参数。
func commandLine(h windows.Handle) ([]string, error) {
	var size uint32
	err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, nil, 0, &size)
	if size < uint32(unsafe.Sizeof(windows.NTUnicodeString{})) {
		return nil, fmt.Errorf("无法查询 PICO 启动参数 %v", err)
	}
	data := make([]byte, size)
	p := unsafe.Pointer(&data[0])
	if err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, p, size, &size); err != nil {
		return nil, err
	}
	return windows.DecomposeCommandLine((*windows.NTUnicodeString)(p).String())
}

func option(args []string, key string) string {
	for i, arg := range args {
		if value, ok := strings.CutPrefix(arg, key+"="); ok {
			return value
		}
		if arg == key && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func identify(pid, own uint32, registered bool) (*client, error) {
	var other uint32
	if windows.ProcessIdToSessionId(pid, &other) != nil || other != own {
		return nil, nil
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		if registered && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return nil, fmt.Errorf("无法访问当前会话的 PICO 进程 %w", err)
		}
		return nil, nil
	}
	path, err := imagePath(h)
	if err != nil || !isClientImage(path) {
		windows.CloseHandle(h)
		return nil, nil
	}
	args, err := commandLine(h)
	if err != nil || option(args, "--type") != "" {
		windows.CloseHandle(h)
		return nil, err
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	since := time.Unix(0, created.Nanoseconds()).Truncate(time.Millisecond)
	return &client{pid: pid, handle: h, exe: path, args: args, since: since}, nil
}

func findClient(own uint32, paths []string) (*client, error) {
	entries, err := processes()
	if err != nil {
		return nil, err
	}
	// 优先检查注册表指向的程序，再检查有同名子进程的 Electron 主进程。
	parents := make(map[uint32]string)
	for _, p := range entries {
		name := windows.UTF16ToString(p.ExeFile[:])
		parents[p.ProcessID] = name
		for _, path := range paths {
			if strings.EqualFold(filepath.Base(path), name) {
				if c, err := identify(p.ProcessID, own, true); c != nil || err != nil {
					return c, err
				}
				break
			}
		}
	}
	for _, p := range entries {
		if strings.EqualFold(parents[p.ParentProcessID], windows.UTF16ToString(p.ExeFile[:])) {
			if c, err := identify(p.ParentProcessID, own, false); c != nil || err != nil {
				return c, err
			}
			delete(parents, p.ParentProcessID)
		}
	}
	return nil, nil
}

func (c *client) dataDir() (string, error) {
	if c.dir != "" {
		return c.dir, nil
	}
	if dir := option(c.args, "--user-data-dir"); filepath.IsAbs(dir) {
		return filepath.Clean(dir), nil
	}
	entries, err := processes()
	if err != nil {
		return "", err
	}
	for _, p := range entries {
		if p.ParentProcessID != c.pid {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.ProcessID)
		if err != nil {
			continue
		}
		path, err := imagePath(h)
		if err != nil || !strings.EqualFold(path, c.exe) {
			windows.CloseHandle(h)
			continue
		}
		args, err := commandLine(h)
		windows.CloseHandle(h)
		if err != nil {
			continue
		}
		if dir := option(args, "--user-data-dir"); filepath.IsAbs(dir) {
			c.dir = filepath.Clean(dir)
			return c.dir, nil
		}
	}
	return "", nil
}
