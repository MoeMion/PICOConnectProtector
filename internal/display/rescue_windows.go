package display

import (
	"errors"
	"fmt"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

var (
	registerInput     = user32.NewProc("RegisterRawInputDevices")
	readInput         = user32.NewProc("GetRawInputData")
	registerSession   = wtsapi32.NewProc("WTSRegisterSessionNotification")
	unregisterSession = wtsapi32.NewProc("WTSUnRegisterSessionNotification")
)

const (
	inputSink           = 0x100
	deviceNotify        = 0x2000
	removeInput         = 1
	wmInputDeviceChange = 0xfe
	wmSessionChange     = 0x2b1
	keyUp               = 1
	extendedKey         = 2
)

type rawDevice struct {
	Page, Usage uint16
	Flags       uint32
	Target      uintptr
}

type rawHeader struct {
	Kind, Size    uint32
	Device, Param uintptr
}

type rawKeyboard struct {
	MakeCode, Flags, Reserved, VK uint16
	Message, Extra                uint32
}

func registerKeyboard(target uintptr, flags uint32) error {
	device := rawDevice{Page: 1, Usage: 6, Flags: flags, Target: target}
	ok, _, err := registerInput.Call(uintptr(unsafe.Pointer(&device)), 1, unsafe.Sizeof(device))
	if ok == 0 {
		return fmt.Errorf("无法更新急救快捷键注册 %w", err)
	}
	return nil
}

// RescueKeys 的注册和消息处理都在 Wails 窗口线程上进行。
type RescueKeys struct {
	Window          *application.WebviewWindow
	path, problem   string
	pair            [2]uint16
	target          uintptr
	events          chan struct{}
	down            uint8
	timer, sequence uintptr
}

func (k *RescueKeys) Start() (<-chan struct{}, error) {
	hwnd := uintptr(k.Window.NativeWindow())
	if hwnd == 0 {
		return nil, errors.New("急救快捷键所需的窗口尚未就绪")
	}
	if ok, _, err := registerSession.Call(hwnd, 0); ok == 0 {
		return nil, fmt.Errorf("无法监听 Windows 会话变化 %w", err)
	}
	if err := registerKeyboard(hwnd, inputSink|deviceNotify); err != nil {
		unregisterSession.Call(hwnd)
		return nil, err
	}
	k.target = hwnd
	k.events = make(chan struct{}, 1)
	return k.events, nil
}

func (k *RescueKeys) Stop() error {
	k.reset()
	if k.target == 0 {
		return nil
	}
	if err := registerKeyboard(0, removeInput); err != nil {
		return err
	}
	if ok, _, err := unregisterSession.Call(k.target); ok == 0 {
		return fmt.Errorf("无法注销 Windows 会话通知 %w", err)
	}
	k.target, k.events = 0, nil
	return nil
}

func (k *RescueKeys) Handle(hwnd uintptr, msg uint32, wp, lp uintptr) {
	if k.target == 0 || k.target != hwnd {
		return
	}
	switch msg {
	case w32.WM_INPUT:
		var input struct {
			Header rawHeader
			Key    rawKeyboard
			_      [8]byte // 为 RAWINPUT 的联合体保留完整空间
		}
		size := uint32(unsafe.Sizeof(input))
		n, _, _ := readInput.Call(lp, 0x10000003, uintptr(unsafe.Pointer(&input)), uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(input.Header))
		if n < unsafe.Sizeof(input.Header)+unsafe.Sizeof(input.Key) || n > unsafe.Sizeof(input) || input.Header.Kind != 1 || input.Key.MakeCode == 0xff {
			k.reset()
			return
		}
		k.key(input.Key)
	case w32.WM_TIMER:
		if k.timer != 0 && wp == k.timer {
			k.cancel()
			select {
			case k.events <- struct{}{}:
			default:
			}
		}
	case wmInputDeviceChange:
		if wp == 2 { // GIDC_REMOVAL
			k.reset()
		}
	case wmSessionChange, w32.WM_DESTROY:
		k.reset()
	case w32.WM_POWERBROADCAST:
		if wp == w32.PBT_APMSUSPEND || wp == w32.PBT_APMRESUMEAUTOMATIC {
			k.reset()
		}
	}
}

func (k *RescueKeys) reset() {
	k.down = 0
	k.cancel()
}

func (k *RescueKeys) cancel() {
	if k.timer != 0 {
		w32.KillTimer(k.target, k.timer)
		k.timer = 0
	}
}

func (k *RescueKeys) key(key rawKeyboard) {
	code := key.VK
	switch code {
	case 0x10: // Shift 的左右键使用不同扫描码
		if key.Flags&extendedKey != 0 {
			return
		}
		code = 0xa0
		if key.MakeCode == 0x36 {
			code = 0xa1
		}
	case 0x11, 0x12: // Ctrl 和 Alt 的右键带 E0 前缀
		code = 0xa2 + (code-0x11)*2
		if key.Flags&extendedKey != 0 {
			code++
		}
	}
	var side uint8
	switch code {
	case k.pair[0]:
		side = 1
	case k.pair[1]:
		side = 2
	default:
		return
	}
	if key.Flags&keyUp != 0 {
		k.down &^= side
		k.cancel()
		return
	}
	if k.down&side != 0 {
		return
	}
	k.down |= side
	if k.down != 3 {
		return
	}
	// WM_TIMER 在输入消息之后分发。每轮用独立标识，忽略取消前已排队的消息。
	k.sequence++
	k.timer = w32.SetTimer(k.target, 0x50490000+k.sequence, 3000, 0)
}
