package stream

import (
	"errors"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

const (
	objectCreate = 0x8000
	clientWindow = w32.WM_APP + 77
)

var (
	user32         = windows.NewLazySystemDLL("user32.dll")
	setHook        = user32.NewProc("SetWinEventHook")
	removeHook     = user32.NewProc("UnhookWinEvent")
	windowCallback = windows.NewCallback(func(_ uintptr, _ uint32, hwnd uintptr, object, child, _, _ uint32) uintptr {
		if object == 0 && child == 0 {
			if pid := electronWindow(hwnd); pid != 0 {
				w32.PostThreadMessage(w32.HANDLE(windows.GetCurrentThreadId()), clientWindow, uintptr(pid), 0)
			}
		}
		return 0
	})
)

func electronWindow(hwnd uintptr) uint32 {
	if hwnd == 0 || w32.GetWindowLong(hwnd, w32.GWL_STYLE)&w32.WS_CHILD != 0 || !strings.HasPrefix(w32.GetClassName(hwnd), "Chrome_") {
		return 0
	}
	_, pid := w32.GetWindowThreadProcessId(hwnd)
	return uint32(pid)
}

// 只在待命时监听新建的 Electron 窗口，隐藏窗口也会产生创建通知。
func waitClient(stop <-chan struct{}, ready func()) (*client, error) {
	var own uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own); err != nil {
		return nil, err
	}
	paths := installed()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var msg w32.MSG
	w32.PeekMessage(&msg, 0, 0, 0, w32.PM_NOREMOVE)
	// 在快照前订阅，避免客户端恰在初始化期间启动。
	hook, _, err := setHook.Call(objectCreate, objectCreate, 0, windowCallback, 0, 0, 2) // WINEVENT_OUTOFCONTEXT | WINEVENT_SKIPOWNPROCESS
	if hook == 0 {
		return nil, err
	}
	defer removeHook.Call(hook)
	c, err := findClient(own, paths)
	if err != nil {
		return nil, err
	}
	if ready != nil {
		ready()
	}
	if c != nil {
		return c, nil
	}
	thread := w32.HANDLE(windows.GetCurrentThreadId())
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-stop:
			w32.PostThreadMessage(thread, clientWindow, 0, 0)
		case <-done:
		}
	}()
	var previous uint32
	for {
		if int32(w32.GetMessage(&msg, 0, clientWindow, clientWindow)) <= 0 {
			return nil, errors.New("无法接收客户端启动通知")
		}
		pid := uint32(msg.WParam)
		if pid == 0 {
			return nil, nil
		}
		if pid == previous {
			continue
		}
		if c, err := identify(pid, own, false); c != nil || err != nil {
			return c, err
		}
		previous = pid
	}
}
