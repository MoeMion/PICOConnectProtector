package display

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

func TestWakeSettings(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "隐私屏.exe")
	p := NewDisplayPower(exe)
	var s Status
	p.Apply(&s)
	if s.WakeOnStream || s.WakeProblem != "" {
		t.Fatal(s)
	}
	for _, enabled := range []bool{false, true} {
		if err := p.saveSetting(wakeSetting{Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
		p = NewDisplayPower(exe)
		p.Apply(&s)
		if s.WakeOnStream != enabled || s.WakeProblem != "" {
			t.Fatal(s)
		}
	}
	if err := os.WriteFile(p.path, []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	p = NewDisplayPower(exe)
	p.Apply(&s)
	if s.WakeOnStream || s.WakeProblem == "" {
		t.Fatal("无效设置未提示")
	}
	if err := p.saveSetting(wakeSetting{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	p = NewDisplayPower(exe)
	p.Apply(&s)
	if !s.WakeOnStream || s.WakeProblem != "" {
		t.Fatal(s)
	}
	missing := NewDisplayPower(filepath.Join(t.TempDir(), "missing", "app.exe"))
	if err := missing.SetEnabled(0, true); err == nil || !missing.disabled {
		t.Fatal("写入失败时改变了设置")
	}
}

func TestWakeDuringDetection(t *testing.T) {
	p := DisplayPower{known: true, off: true}
	remote := Status{preparing: true, State: "error", remoteDisplayError: true}
	if remote.ProtectionError() || !p.shouldWake(remote) {
		t.Fatal("远程断开后空列表应允许检查唤醒，不应弹窗")
	}
	if p.shouldWake(Status{Streaming: true, State: "protected"}) {
		t.Fatal("实际采集开始时重复唤醒")
	}
	p.shouldWake(Status{})
	if p.shouldWake(Status{preparing: true, State: "error"}) {
		t.Fatal("遮罩异常时不应唤醒")
	}
	g := NewGuard(NewImages(filepath.Join(t.TempDir(), "app.exe")), nil)
	s := Status{preparing: true}
	if err := g.Update(&s); err != nil || s.Streaming || s.State != "waiting" || g.engaged || !p.shouldWake(s) {
		t.Fatal("提前唤醒不应触发锁屏", s, err)
	}
	p.shouldWake(Status{})
	p.disabled = true
	if p.shouldWake(remote) {
		t.Fatal("关闭设置后仍提前唤醒")
	}
	p.disabled = false
	p.wakeErr = windows.ERROR_ACCESS_DENIED
	if p.shouldWake(remote) || !p.shouldWake(Status{Streaming: true, State: "protected"}) {
		t.Fatal("预唤醒失败后应等到实际采集开始再试")
	}
}

func TestWakeOncePerStream(t *testing.T) {
	active := Status{Streaming: true, State: "protected"}
	idle := Status{State: "waiting"}
	p := DisplayPower{known: true, off: true}
	if p.shouldWake(idle) || p.shouldWake(Status{Streaming: true, State: "error"}) ||
		!p.shouldWake(active) || p.shouldWake(active) {
		t.Fatal("应在保护就绪后只唤醒一次")
	}
	p.shouldWake(idle)
	p.off = false
	if p.shouldWake(active) {
		t.Fatal("亮屏时不应唤醒")
	}
	p.off = true
	if p.shouldWake(active) {
		t.Fatal("串流期间再次熄屏不应唤醒")
	}
	p.shouldWake(idle)
	p.off = false
	if p.shouldWake(Status{Streaming: true, State: "error"}) {
		t.Fatal("保护异常期间不应唤醒")
	}
	p.off = true
	if p.shouldWake(active) {
		t.Fatal("亮屏开始串流后，保护恢复时不应唤醒")
	}
	p.shouldWake(idle)
	p.disabled = true
	if p.shouldWake(active) {
		t.Fatal("关闭开关后不应唤醒")
	}
	p.disabled = false
	if p.shouldWake(active) {
		t.Fatal("中途修改开关不应唤醒")
	}
	p.shouldWake(idle)
	if p.shouldWake(Status{Streaming: true, Paused: true, State: "paused"}) || p.shouldWake(active) {
		t.Fatal("暂停和恢复保护不应重复唤醒")
	}
	p.shouldWake(idle)
	p.known = false
	if p.shouldWake(active) {
		t.Fatal("未知状态不应唤醒")
	}
	p.known = true
	if !p.shouldWake(Status{Streaming: true, State: "inactive"}) {
		t.Fatal("新串流未在收到熄屏通知后唤醒")
	}
}

// 单独运行。只对本地控制台短暂熄屏，不启动串流、不触发锁屏。
func TestWindowsDisplayPower(t *testing.T) {
	mode := os.Getenv("PICO_TEST_POWER")
	if mode != "observe" && mode != "wake" {
		t.Skip("需单独验证 Windows 显示器电源通知")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil {
		t.Fatal(err)
	}
	if mode == "wake" && session != windows.WTSGetActiveConsoleSessionId() {
		t.Fatal("熄屏测试需要本地会话")
	}
	exe := filepath.Join(t.TempDir(), "app.exe")
	p := NewDisplayPower(exe)
	if mode == "wake" {
		if err := p.saveSetting(wakeSetting{Enabled: true}); err != nil {
			t.Fatal(err)
		}
		p = NewDisplayPower(exe)
	}
	changes := make(chan bool, 16)
	app := application.New(application.Options{
		Name: "PICOEnergyTest",
		Windows: application.WindowsOptions{WndProcInterceptor: func(hwnd uintptr, msg uint32, wp, lp uintptr) (uintptr, bool) {
			if msg == w32.WM_POWERBROADCAST && wp == w32.PBT_POWERSETTINGCHANGE {
				p.Handle(lp)
				p.mu.Lock()
				if p.known {
					select {
					case changes <- p.off:
					default:
					}
				}
				p.mu.Unlock()
			}
			return 0, false
		}},
	})
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{Hidden: true, HTML: "<p>Power test</p>"})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			defer app.Quit()
			var hwnd uintptr
			application.InvokeSync(func() { hwnd = uintptr(win.NativeWindow()); p.Start(hwnd) })
			if p.listenErr != nil || hwnd == 0 {
				t.Error("注册失败", p.listenErr)
				return
			}
			defer func() {
				if err := p.Stop(); err != nil {
					t.Error(err)
				}
			}()
			wait := func(off bool) bool {
				timeout := time.After(6 * time.Second)
				for {
					select {
					case got := <-changes:
						t.Logf("Windows 显示器熄屏状态 %v", got)
						if got == off {
							return true
						}
					case <-timeout:
						t.Errorf("未收到熄屏状态 %v", off)
						return false
					}
				}
			}
			if mode == "observe" {
				select {
				case off := <-changes:
					t.Logf("初始电源通知，熄屏 %v", off)
				case <-time.After(6 * time.Second):
					t.Error("未收到初始电源通知")
				}
				return
			}
			if !wait(false) {
				return
			}
			power := func(state uintptr) {
				application.InvokeSync(func() { w32.DefWindowProc(hwnd, w32.WM_SYSCOMMAND, w32.SC_MONITORPOWER, state) })
			}
			power(2)
			defer power(^uintptr(0))
			if !wait(true) {
				return
			}
			s := Status{Streaming: true}
			g := NewGuard(NewImages(exe), nil)
			if err := g.Update(&s); err != nil {
				t.Error(err)
				return
			}
			p.Apply(&s)
			if s.WakeProblem != "" || !p.handled || !s.WakeOnStream {
				t.Error(s)
				return
			}
			wait(false)
		}()
	})
	if err := app.Run(); err != nil {
		t.Fatal(err)
	}
}
