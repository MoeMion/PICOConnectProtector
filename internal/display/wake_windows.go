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
	"picoconnectprotector/internal/stream"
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
	changing                        sync.Mutex
	managed                         bool
	recoveryErr                     error
	path                            string
	notification                    uintptr
	disabled, known, off            bool
	handled                         bool
	settingsErr, listenErr, wakeErr error
}

func NewDisplayPower(exe string) *DisplayPower {
	p := &DisplayPower{disabled: true}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		p.settingsErr = err
		return p
	}
	p.path = filepath.Join(filepath.Dir(exe), "wake-"+user.User.Sid.String()+".json")
	data, err := os.ReadFile(p.path)
	if errors.Is(err, os.ErrNotExist) {
		return p
	}
	var setting *wakeSetting
	if err != nil || json.Unmarshal(data, &setting) != nil || setting == nil {
		p.settingsErr = errors.New("无法读取唤醒设置，请重新保存")
		return p
	}
	if setting.Managed {
		ok, err := stream.HasServiceAccess()
		if err != nil || !ok {
			p.settingsErr = err
			return p
		}
	}
	p.disabled, p.managed = !setting.Enabled, setting.Managed
	return p
}

type wakeSetting struct {
	Enabled bool
	Managed bool
}

func (p *DisplayPower) Enabled() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.disabled
}

func (p *DisplayPower) RecoveryError(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.recoveryErr = err
}

func (p *DisplayPower) SetEnabled(hwnd uintptr, enabled bool) error {
	p.changing.Lock()
	defer p.changing.Unlock()
	if p.Enabled() == enabled {
		return nil
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("请以普通用户身份运行隐私屏")
	}
	setting := wakeSetting{Enabled: enabled}
	var saveErr error
	if enabled {
		access, err := stream.HasServiceAccess()
		if err != nil {
			return err
		}
		setting.Managed = !access
		// 先保存权限归属。中途退出时由下次启动核实授权是否成功。
		if err := p.saveSetting(setting); err != nil {
			return err
		}
		if setting.Managed {
			if err := stream.RequestAccess(hwnd, true); err != nil {
				return errors.Join(err, p.saveSetting(wakeSetting{}))
			}
		}
	} else {
		if p.managed {
			if err := stream.RequestAccess(hwnd, false); err != nil {
				return err
			}
		}
		// 撤权成功后开关立即关闭。若写入失败，启动时也会按实际权限保持关闭。
		saveErr = p.saveSetting(setting)
		if saveErr != nil && !p.managed {
			return saveErr
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.disabled, p.managed, p.settingsErr, p.recoveryErr = !setting.Enabled, setting.Managed, saveErr, nil
	return nil
}

func (p *DisplayPower) saveSetting(setting wakeSetting) error {
	data, err := json.Marshal(setting)
	if err != nil {
		return err
	}
	if err := saveFile(p.path, data); err != nil {
		return fmt.Errorf("无法保存唤醒设置 %w", err)
	}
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
	p.changing.Lock()
	defer p.changing.Unlock()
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
		if available, err := stream.ConsoleAvailable(self, console); !available {
			return false, err
		}
	} else if s.remoteDisplayError {
		return false, nil
	} else if s.preparing {
		// 已登录的本机桌面必须等实际采集开始、遮罩就绪后才能亮屏。
		if secure, err := locked(); err != nil || !secure {
			return false, err
		}
	}
	err := wakeDisplays()
	return err == nil, err
}

// 物理控制台可能在首次采集重试结束后才退出待机。断开远程桌面时提前请求一次。
func (p *DisplayPower) WakeConsole() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.disabled || !p.known || !p.off {
		return nil
	}
	return wakeDisplays()
}

func wakeDisplays() error {
	// ES_DISPLAY_REQUIRED 只重置一次显示器空闲计时器。
	if ok, _, err := setExecutionState.Call(2); ok == 0 {
		return fmt.Errorf("无法唤醒显示器 %w", err)
	}
	return nil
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
	if err := errors.Join(p.settingsErr, p.listenErr, p.wakeErr, p.recoveryErr); err != nil {
		s.WakeProblem = err.Error()
	}
}
