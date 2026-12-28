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
	sessionDisplayStatus = windows.GUID{Data1: 0x2b84c20e, Data2: 0xad23, Data3: 0x4ddf, Data4: [8]byte{0x93, 0xdb, 0x05, 0xff, 0xbd, 0x7e, 0xfc, 0xa5}}
	registerPower        = user32.NewProc("RegisterPowerSettingNotification")
	unregisterPower      = user32.NewProc("UnregisterPowerSettingNotification")
	setExecutionState    = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")
)

// Windows 按会话报告显示器电源状态。未知和变暗都不能当作熄屏。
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
	h, _, err := registerPower.Call(hwnd, uintptr(unsafe.Pointer(&sessionDisplayStatus)), 0)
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
		event.Setting != sessionDisplayStatus || event.Length != 4 || event.State > 2 {
		return
	}
	p.mu.Lock()
	p.known, p.off = true, event.State == 0
	p.mu.Unlock()
}

// 先完成本次遮罩更新。等待首次电源通知时保留本次请求，后续休眠不重复唤醒。
func (p *DisplayPower) shouldWake(s Status) bool {
	if !s.Streaming {
		p.handled = false
		p.wakeErr = nil
		return false
	}
	if p.disabled || s.Paused || (p.known && !p.off) {
		p.handled = true
	}
	if p.handled || !p.known || (s.State != "protected" && s.State != "inactive") {
		return false
	}
	p.handled = true
	return true
}

func (p *DisplayPower) Apply(s *Status) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s.WakeOnStream = !p.disabled
	s.WakeProblem = ""
	if p.shouldWake(*s) {
		var session uint32
		if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil {
			p.wakeErr = err
		} else if session == windows.WTSGetActiveConsoleSessionId() {
			// ES_DISPLAY_REQUIRED 只重置一次显示器空闲计时器。
			if ok, _, err := setExecutionState.Call(2); ok == 0 {
				p.wakeErr = fmt.Errorf("无法唤醒显示器 %w", err)
			}
		}
	}
	if err := errors.Join(p.settingsErr, p.listenErr, p.wakeErr); err != nil {
		s.WakeProblem = err.Error()
	}
}
