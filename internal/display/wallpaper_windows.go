package display

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

// ShObjIdl_core.h 中 IDesktopWallpaper 的前两个方法。
type wallpaperVtbl struct {
	ole.IUnknownVtbl
	setWallpaper, getWallpaper uintptr
}

func (m Monitor) WallpaperPath() (string, error) {
	if m.DevicePath == "" {
		return "", errors.New("无法识别这块显示器的壁纸")
	}
	device, err := windows.UTF16PtrFromString(m.DevicePath)
	if err != nil {
		return "", err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// S_FALSE 表示当前线程已初始化 COM，也需配对调用 CoUninitialize。
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
		return "", fmt.Errorf("初始化桌面壁纸服务失败 %w", err)
	}
	defer windows.CoUninitialize()
	desktop, err := ole.CreateInstance(
		ole.NewGUID("{C2CF3110-460E-4FC1-B9D0-8A1C0C9CC4BD}"),
		ole.NewGUID("{B92B56A9-8B55-4E14-9A89-0199BBB6F93B}"))
	if err != nil {
		return "", fmt.Errorf("打开桌面壁纸服务失败 %w", err)
	}
	defer desktop.Release()
	vt := (*wallpaperVtbl)(unsafe.Pointer(desktop.RawVTable))
	var path *uint16
	hr, _, _ := syscall.SyscallN(vt.getWallpaper, uintptr(unsafe.Pointer(desktop)),
		uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&path)))
	if path != nil {
		defer windows.CoTaskMemFree(unsafe.Pointer(path))
	}
	if int32(hr) < 0 {
		return "", fmt.Errorf("读取桌面壁纸失败 %w", ole.NewError(hr))
	}
	if path == nil || *path == 0 {
		return "", errors.New("这块显示器未设置图片壁纸")
	}
	return windows.UTF16PtrToString(path), nil
}
