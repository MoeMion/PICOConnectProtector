package display

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32      = windows.NewLazySystemDLL("user32.dll")
	bufferSizes = user32.NewProc("GetDisplayConfigBufferSizes")
	queryConfig = user32.NewProc("QueryDisplayConfig")
	deviceInfo  = user32.NewProc("DisplayConfigGetDeviceInfo")
)

const activePaths = 2

// Win32 CCD 的 LUID 按 4 字节对齐，路径使用非虚拟模式的完整索引。
type endpoint struct {
	Adapter windows.LUID
	ID      uint32
}

type path struct {
	Source                                                                  endpoint
	SourceIndex, SourceStatus                                               uint32
	Target                                                                  endpoint
	TargetIndex, Technology, Rotation, Scaling                              uint32
	RefreshNumerator, RefreshDenominator, ScanLine, Available, TargetStatus uint32
	Flags                                                                   uint32
}

// 只读取 DISPLAYCONFIG_SOURCE_MODE 中的桌面坐标与尺寸。
type mode struct {
	Kind, ID                   uint32
	Adapter                    windows.LUID
	Width, Height, PixelFormat uint32
	X, Y                       int32
	Rest                       [7]uint32
}

type header struct {
	Kind, Size uint32
	Device     endpoint
}

type targetName struct {
	Header                header
	Flags, Technology     uint32
	Manufacturer, Product uint16
	Connector             uint32
	Name                  [64]uint16
	Path                  [128]uint16
}

type adapterName struct {
	Header header
	Path   [128]uint16
}

func query() ([]path, []mode, error) {
	for range 4 {
		var n, m uint32
		rc, _, _ := bufferSizes.Call(activePaths, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&m)))
		if rc != 0 {
			return nil, nil, fmt.Errorf("读取显示配置大小失败 %w", syscall.Errno(rc))
		}
		paths, modes := make([]path, max(1, n)), make([]mode, max(1, m))
		rc, _, _ = queryConfig.Call(activePaths, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&paths[0])),
			uintptr(unsafe.Pointer(&m)), uintptr(unsafe.Pointer(&modes[0])), 0)
		if rc == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if rc != 0 {
			return nil, nil, fmt.Errorf("读取显示路径失败 %w", syscall.Errno(rc))
		}
		return paths[:n], modes[:m], nil
	}
	return nil, nil, errors.New("显示设备正在变化")
}

func identify(p path) (string, string, string, error) {
	var t targetName
	t.Header = header{2, uint32(unsafe.Sizeof(t)), p.Target}
	if rc, _, _ := deviceInfo.Call(uintptr(unsafe.Pointer(&t))); rc != 0 {
		return "", "", "", fmt.Errorf("识别显示器失败 %w", syscall.Errno(rc))
	}
	var a adapterName
	a.Header = header{4, uint32(unsafe.Sizeof(a)), endpoint{Adapter: p.Target.Adapter}}
	if rc, _, _ := deviceInfo.Call(uintptr(unsafe.Pointer(&a))); rc != 0 {
		return "", "", "", fmt.Errorf("识别显示适配器失败 %w", syscall.Errno(rc))
	}
	return windows.UTF16ToString(t.Name[:]), windows.UTF16ToString(t.Path[:]), windows.UTF16ToString(a.Path[:]), nil
}
