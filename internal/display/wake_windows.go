package display

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	consoleDisplayState = windows.GUID{Data1: 0x6fe69556, Data2: 0x704a, Data3: 0x47a0, Data4: [8]byte{0x8f, 0x24, 0xc2, 0x8d, 0x93, 0x6f, 0xda, 0x47}}
	registerPower       = user32.NewProc("RegisterPowerSettingNotification")
	unregisterPower     = user32.NewProc("UnregisterPowerSettingNotification")
	setExecutionState   = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")
)

// 监听实体控制台。远程桌面的亮灭与物理显示器可能不同步。
type DisplayPower struct {
	mu                              sync.Mutex
	path                            string
	notification                    uintptr
	disabled, known, off            bool
	handled                         bool
	settingsErr, listenErr, wakeErr error
}

func NewDisplayPower(exe string) *DisplayPower {
	p := &DisplayPower{path: filepath.Join(filepath.Dir(exe), "wake.json")}
	data, err := os.ReadFile(p.path)
	if errors.Is(err, os.ErrNotExist) {
		return p
	}
	var enabled *bool
	if err != nil || json.Unmarshal(data, &enabled) != nil || enabled == nil {
		p.settingsErr = errors.New("无法读取唤醒设置，请重新保存")
		p.disabled = true
		return p
	}
	p.disabled = !*enabled
	return p
}

func (p *DisplayPower) SetEnabled(enabled bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := json.Marshal(enabled)
	if err != nil {
		return err
	}
	if err := saveFile(p.path, data); err != nil {
		return fmt.Errorf("无法保存唤醒设置 %w", err)
	}
	p.disabled, p.settingsErr = !enabled, nil
	return nil
}

func (p *DisplayPower) Start(hwnd uintptr) {
	h, _, err := registerPower.Call(hwnd, uintptr(unsafe.Pointer(&consoleDisplayState)), 0)
	p.mu.Lock()
	defer p.mu.Unlock()
	if h == 0 {
		p.listenErr = fmt.Errorf("无法监听显示器电源状态 %w", err)
		return
	}
	p.notification = h
}

func (p *DisplayPower) Stop() error {
	if p.notification != 0 {
		if ok, _, err := unregisterPower.Call(p.notification); ok == 0 {
			return fmt.Errorf("无法注销显示器电源通知 %w", err)
		}
		p.notification = 0
	}
	return nil
}

// 在 WM_POWERBROADCAST 返回前复制 POWERBROADCAST_SETTING 的 DWORD 数据。
func (p *DisplayPower) Handle(address uintptr) {
	var event struct {
		Setting       windows.GUID
		Length, State uint32
	}
	if windows.ReadProcessMemory(windows.CurrentProcess(), address, (*byte)(unsafe.Pointer(&event)), unsafe.Sizeof(event), nil) != nil ||
		event.Setting != consoleDisplayState || event.Length != 4 || event.State > 2 {
		return
	}
	p.mu.Lock()
	p.known, p.off = true, event.State == 0
	p.mu.Unlock()
}

// 预唤醒和随后开始的采集共用一次唤醒机会。
func (p *DisplayPower) shouldWake(s Status) bool {
	if !s.Streaming && !s.preparing {
		p.handled = false
		p.wakeErr = nil
		return false
	}
	if p.handled {
		return false
	}
	if p.disabled || s.Paused || (p.known && !p.off) {
		p.handled = s.Streaming
		return false
	}
	if !p.known || (s.preparing && p.wakeErr != nil) {
		return false
	}
	ready := s.State == "protected" || s.State == "inactive" || s.remoteDisplayError
	if !ready && !(s.preparing && s.State == "waiting") {
		return false
	}
	p.handled = true
	return true
}

// 远程断开时，只允许对没有活动用户的控制台发送电源请求。不会切换或解锁会话。
func requestWake(s Status) (bool, error) {
	var self uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &self); err != nil {
		return false, err
	}
	console := windows.WTSGetActiveConsoleSessionId()
	if self != console {
		if !s.remoteDisplayError {
			return false, nil
		}
		var sessions *windows.WTS_SESSION_INFO
		var n uint32
		if err := windows.WTSEnumerateSessions(0, 0, 1, &sessions, &n); err != nil {
			return false, err
		}
		defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(sessions)))
		var disconnected, available bool
		for _, s := range unsafe.Slice(sessions, n) {
			if s.SessionID == self {
				disconnected = s.State == windows.WTSDisconnected
			}
			if s.SessionID == console {
				available = s.State == windows.WTSConnected
			}
		}
		if !disconnected || !available {
			return false, nil
		}
	} else if s.remoteDisplayError {
		return false, nil
	} else if s.preparing {
		// 已登录的本机桌面必须等实际采集开始、遮罩就绪后才能亮屏。
		if secure, err := locked(); err != nil || !secure {
			return false, err
		}
	}
	// ES_DISPLAY_REQUIRED 只重置一次显示器空闲计时器。
	if ok, _, err := setExecutionState.Call(2); ok == 0 {
		return false, fmt.Errorf("无法唤醒显示器 %w", err)
	}
	return true, nil
}

func (p *DisplayPower) Apply(s *Status) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s.WakeOnStream = !p.disabled
	s.WakeProblem = ""
	if p.shouldWake(*s) {
		p.handled, p.wakeErr = requestWake(*s)
		// 预唤醒失败时允许正式采集再请求一次，避免随状态刷新反复调用。
		if p.wakeErr != nil && s.Streaming {
			p.handled = true
		}
	}
	if err := errors.Join(p.settingsErr, p.listenErr, p.wakeErr); err != nil {
		s.WakeProblem = err.Error()
	}
}
