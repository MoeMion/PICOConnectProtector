package frontend

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"picoconnectprotector/internal/display"
	"picoconnectprotector/internal/stream"
)

func checkKeyboardRegistration(d *Desktop) error {
	type device struct {
		page, usage uint16
		flags       uint32
		target      uintptr
	}
	get := windows.NewLazySystemDLL("user32.dll").NewProc("GetRegisteredRawInputDevices")
	check := func(enabled bool) error {
		var list [16]device
		count := uint32(len(list))
		n, _, err := get.Call(uintptr(unsafe.Pointer(&list[0])), uintptr(unsafe.Pointer(&count)), unsafe.Sizeof(list[0]))
		if n > uintptr(len(list)) {
			return err
		}
		for _, item := range list[:n] {
			if item.page != 1 || item.usage != 6 {
				continue
			}
			if !enabled || item.target != uintptr(d.window.NativeWindow()) || item.flags&0x100 == 0 {
				return fmt.Errorf("后台键盘注册异常，期望启用 %t，窗口 %d，实际 %+v", enabled, uintptr(d.window.NativeWindow()), item)
			}
			return nil
		}
		if enabled {
			return fmt.Errorf("未注册后台键盘")
		}
		return nil
	}
	if err := check(false); err != nil {
		return err
	}
	var last <-chan struct{}
	for range 2 {
		current, err := d.keys.Start()
		if err != nil {
			return err
		}
		registered := check(true)
		if err := d.keys.Stop(); err != nil {
			return err
		}
		if registered != nil {
			return registered
		}
		if current == last {
			return fmt.Errorf("急救事件未按串流隔离")
		}
		last = current
		if err := check(false); err != nil {
			return err
		}
	}
	return nil
}

// 单独运行，保持窗口隐藏，只接收急救信号，不启动显示保护或锁屏。
func TestPhysicalRescue(t *testing.T) {
	if os.Getenv("PICO_TEST_KEYS") != "1" {
		t.Skip("需要手动按住左右 Ctrl")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	d := newDesktop()
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			defer d.app.Quit()
			events, err := application.InvokeSyncWithResultAndError(d.keys.Start)
			if err != nil {
				t.Error(err)
				return
			}
			t.Log("后台已就绪，请同时按住左 Ctrl 和右 Ctrl 3 秒")
			select {
			case <-events:
				t.Log("已收到急救信号")
			case <-time.After(3 * time.Minute):
				t.Error("等待双 Ctrl 长按超时")
			}
			if err := application.InvokeSyncWithError(d.keys.Stop); err != nil {
				t.Error(err)
			}
		}()
	})
	if err := d.app.Run(); err != nil {
		t.Fatal(err)
	}
}

// 与已部署的托盘实例同时运行。观察真实断开消息，保持测试窗口的恢复开关关闭。
func TestRemoteDisconnect(t *testing.T) {
	if os.Getenv("PICO_TEST_RDP") != "1" {
		t.Skip("需要手动断开远程桌面")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	var own uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own); err != nil {
		t.Fatal(err)
	}
	d := &Desktop{power: display.NewDisplayPower(filepath.Join(t.TempDir(), "observer.exe"))}
	disconnected := make(chan struct{}, 1)
	d.app = application.New(application.Options{Name: "PICOConnectionTest", Windows: application.WindowsOptions{
		WndProcInterceptor: func(hwnd uintptr, msg uint32, wp, lp uintptr) (uintptr, bool) {
			if msg == 0x02b1 {
				d.recovery.Handle(hwnd, wp, lp)
				if wp == windows.WTS_REMOTE_DISCONNECT && lp == uintptr(own) {
					select {
					case disconnected <- struct{}{}:
					default:
					}
				}
			}
			return 0, false
		},
	}})
	d.window = d.app.Window.NewWithOptions(application.WebviewWindowOptions{Hidden: true, HTML: "<p>WTS</p>"})
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			defer d.app.Quit()
			if err := application.InvokeSyncWithError(func() error {
				return d.recovery.Start(uintptr(d.window.NativeWindow()), d.power.Enabled, func() bool { return d.Status().Busy() }, d.power.WakeConsole, func(err error) { t.Error("开关关闭时触发恢复", err) })
			}); err != nil {
				t.Error(err)
				return
			}
			defer func() {
				if err := application.InvokeSyncWithError(d.recovery.Stop); err != nil {
					t.Error(err)
				}
				d.recovery.Wait()
			}()
			t.Log("已注册 Windows 远程会话通知")
			select {
			case <-disconnected:
				t.Logf("已收到会话 %d 的断开事件", own)
			case <-time.After(4 * time.Minute):
				t.Error("等待远程断开超时")
				return
			}
			time.Sleep(3 * time.Second)
			console := windows.WTSGetActiveConsoleSessionId()
			ok, err := stream.ConsoleAvailable(own, console)
			if !ok || err != nil || d.window.IsVisible() {
				t.Errorf("控制台状态或静默窗口异常 %v %v", ok, err)
			}
			t.Logf("物理控制台 %d，可用 %v", console, ok)
		}()
	})
	if err := d.app.Run(); err != nil {
		t.Fatal(err)
	}
}

// 使用独立隐藏窗口和配置目录，允许托盘实例继续运行。
func TestRescueSettings(t *testing.T) {
	if os.Getenv("PICO_TEST_SHORTCUT") != "1" {
		t.Skip("单独验证 WebView2 急救键设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	exe := filepath.Join(t.TempDir(), "工具.exe")
	d := &Desktop{keys: display.NewRescueKeys(exe), power: display.NewDisplayPower(exe), changes: make(chan struct{}, 1)}
	initial := display.Status{State: "waiting"}
	d.power.Apply(&initial)
	d.status.Store(&initial)
	d.app = application.New(application.Options{
		Name:     "PICORescueTest",
		Assets:   application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Services: []application.Service{application.NewService(d)},
	})
	d.window = d.app.Window.NewWithOptions(application.WebviewWindowOptions{URL: "/", Width: 460, Height: 410, Hidden: true})
	reply := make(chan string, 1)
	d.app.Event.On("checked", func(e *application.CustomEvent) { reply <- fmt.Sprint(e.Data) })
	d.window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		d.window.ExecJS(`(async()=>{
			const $=id=>document.getElementById(id)
			const wait=async fn=>{
				for(let i=0;i<80;i++){
					if(fn()) return
					await new Promise(resolve=>setTimeout(resolve,40))
				}
				throw Error($("keyWarning").textContent||$("keyError").textContent||"未完成设置")
			}
			await wait(()=>!$("editKeys").disabled)
			const wake=$("wake")
			await wait(()=>!wake.disabled)
			if(wake.checked || wake.parentElement.scrollWidth>wake.parentElement.clientWidth) throw Error("唤醒开关初始状态或布局异常")
			const keys=()=>$("keyPair").textContent
			if(keys()!=="左 Ctrl+右 Ctrl") throw Error(keys())
			$("editKeys").click()
			if(!$("keyDialog").open || $("keyDialog").scrollWidth>$("keyDialog").clientWidth) throw Error("按键对话框异常")
			$("secondKey").value=$("firstKey").value
			$("secondKey").dispatchEvent(new Event("change",{bubbles:true}))
			if(!$("saveKeys").disabled||!$("keyError").textContent) throw Error("重复按键未拦截")
			$("cancelKeys").click()
			$("editKeys").click()
			if($("secondKey").value!=="163") throw Error("取消后仍保留未保存的设置")
			$("firstKey").value="161"
			$("secondKey").value="74"
			$("saveKeys").click()
			await wait(()=>!$("keyDialog").open)
			if(keys()!=="右 Shift+J") throw Error(keys())
			$("editKeys").click()
			$("firstKey").value="160"
			$("secondKey").value="161"
			$("saveKeys").click()
			await wait(()=>!$("keyDialog").open)
			const row=$("editKeys").closest(".row")
			const hint=row.querySelector("p")
			if(keys()!=="左 Shift+右 Shift" || row.scrollWidth>row.clientWidth ||
				hint.clientHeight>parseFloat(getComputedStyle(hint).lineHeight)+1) throw Error("最小窗口下急救键显示不完整")
			$("editKeys").click()
			$("defaultKeys").click()
			$("saveKeys").click()
			await wait(()=>!$("keyDialog").open)
			window.wails.Events.Emit("checked",keys())
		})().catch(e=>window.wails.Events.Emit("checked",e.message))`)
	})
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			defer d.app.Quit()
			select {
			case got := <-reply:
				if got != "左 Ctrl+右 Ctrl" {
					t.Error(got)
				}
			case <-time.After(14 * time.Second):
				t.Error("急救键设置未响应")
			}
		}()
	})
	if err := d.app.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "rescue.json")); err != nil {
		t.Fatal(err)
	}
	var saved display.Status
	display.NewDisplayPower(exe).Apply(&saved)
	if saved.WakeOnStream || saved.WakeProblem != "" {
		t.Fatal("唤醒默认开启或存在异常", saved)
	}
	reopened := display.NewRescueKeys(exe)
	if s := reopened.Settings(); s.Keys != s.Default || s.Problem != "" {
		t.Fatal("恢复默认组合后重新加载失败")
	}
}

// 只在隐藏的 WebView2 中操作，使用当前桌面的显示设备和独立图片目录。
func TestCoverSettings(t *testing.T) {
	if os.Getenv("PICO_TEST_COVERS") != "1" {
		t.Skip("需单独运行并设置 Windows 图片壁纸")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	screens, err := w32.GetAllScreens()
	if err != nil || len(screens) == 0 {
		t.Fatal("无法枚举当前桌面", err)
	}
	screen := screens[0]
	var device w32.DISPLAY_DEVICE
	*(*uint32)(unsafe.Pointer(&device)) = uint32(unsafe.Sizeof(device))
	enum := windows.NewLazySystemDLL("user32.dll").NewProc("EnumDisplayDevicesW")
	if ok, _, _ := enum.Call(uintptr(unsafe.Pointer(&screen.SzDevice[0])), 0, uintptr(unsafe.Pointer(&device)), 1); ok == 0 {
		t.Fatal("无法获取显示器设备路径")
	}
	m := display.Monitor{Name: screen.Name, ID: "123456789012345678901234", DevicePath: windows.UTF16ToString(device.DeviceID[:]),
		Bounds: display.Bounds{X: -30000, Y: -30000, Width: 64, Height: 36}}
	exe := filepath.Join(t.TempDir(), title+".exe")
	d := &Desktop{images: display.NewImages(exe), keys: display.NewRescueKeys(exe), protection: make(chan display.ProtectionRequest)}
	g := display.NewGuard(d.images, &d.keys)
	s := display.Status{Streaming: true, Monitors: []display.Monitor{m}}
	if err := g.SetProtection(false); err != nil {
		t.Fatal(err)
	}
	if err := g.Update(&s); err != nil {
		t.Fatal(err)
	}
	d.status.Store(&s)
	d.app = application.New(application.Options{
		Name: "CoverSettingsTest", Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Services: []application.Service{application.NewService(d)},
	})
	opts := windowOptions()
	opts.Width, opts.Height = 460, 410
	d.createWindow(opts)
	reply := make(chan string, 1)
	d.app.Event.On("step", func(e *application.CustomEvent) { t.Log(e.Data) })
	d.app.Event.On("checked", func(e *application.CustomEvent) { reply <- fmt.Sprint(e.Data) })
	d.window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		t.Log("窗口已就绪")
		d.window.ExecJS(`(async()=>{
			const $=id=>document.getElementById(id)
			window.wails.Events.Emit("step",$("state").textContent)
			const wait=async fn=>{
				for(let i=0;i<250;i++){
					if(fn()) return
					await new Promise(resolve=>setTimeout(resolve,40))
				}
				throw Error($("feedback").textContent||$("problem").textContent||"等待设置超时")
			}
			await wait(()=>document.querySelector(".choose"))
			const menu=document.querySelector(".choose")
			const options=Array.from(menu.options).filter(o=>!o.hidden).map(o=>o.text)
			if(options.join()!=="本地图片,纯黑,日辉,月影,桌面壁纸"||!document.querySelector(".display input").checked||document.documentElement.scrollWidth>innerWidth) throw Error("菜单或布局异常")
			const file=$("file")
			file.addEventListener("click",e=>e.preventDefault())
			for(const name of ["本地图片","日辉","月影","桌面壁纸","纯黑"]){
				window.wails.Events.Emit("step",name)
				menu.value=Array.from(menu.options).find(o=>o.text===name).value
				menu.dispatchEvent(new Event("change"))
				if(name==="本地图片"){
					const data=new DataTransfer()
					data.items.add(new File([await (await fetch("icon.png")).blob()],"图标.png",{type:"image/png"}))
					file.files=data.files
					file.dispatchEvent(new Event("change"))
				}
				await wait(()=>!$("monitors").inert)
				if(!$("feedback").textContent.includes("已保存"+name)) throw Error(name+" "+$("feedback").textContent)
			}
			for(const [action,state] of [["开启保护","protected"],["关闭保护","paused"]]){
				window.wails.Events.Emit("step",action)
				if($("protection").hidden||$("protection").textContent!==action) throw Error(action+" 不可用")
				$("protection").click()
				await wait(()=>!$("protection").disabled && document.body.dataset.state===state)
			}
			const toggle=document.querySelector(".display input")
			toggle.click()
			await wait(()=>!toggle.disabled)
			window.wails.Events.Emit("checked",$("feedback").textContent||"ok")
		})().catch(e=>window.wails.Events.Emit("checked",e.message))`)
	})
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			defer d.app.Quit()
			defer g.SetProtection(false)
			for _, want := range []bool{true, false} {
				select {
				case req := <-d.protection:
					if req.Enabled != want {
						t.Error("保护切换顺序异常")
					}
					next := display.Status{Streaming: true, Monitors: []display.Monitor{m}}
					err := g.SetProtection(req.Enabled)
					if err == nil {
						err = g.Update(&next)
					}
					if err != nil {
						t.Error(err)
					}
					d.status.Store(&next)
					d.app.Event.Emit("status", next)
					req.Result <- err
				case result := <-reply:
					t.Error("保护切换未完成", result)
					return
				case <-time.After(45 * time.Second):
					t.Error("遮罩设置超时")
					return
				}
			}
			select {
			case result := <-reply:
				if result != "ok" {
					t.Error(result)
					return
				}
			case <-time.After(12 * time.Second):
				t.Error("未完成单屏设置")
				return
			}
		}()
	})
	if err := d.app.Run(); err != nil {
		t.Fatal(err)
	}
	loaded := display.Status{Monitors: []display.Monitor{m}}
	display.NewImages(exe).Describe(&loaded)
	if loaded.Monitors[0].Enabled || loaded.Monitors[0].Preview != "" {
		t.Error("屏幕开关或纯黑设置未保存")
	}
}

func TestWindowControls(t *testing.T) {
	if os.Getenv("PICO_TEST_CAPTION") != "1" {
		t.Skip("单独验证无边框窗口和 WML 控制按钮")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	d := &Desktop{keys: display.NewRescueKeys(filepath.Join(t.TempDir(), title+".exe"))}
	d.app = application.New(application.Options{
		Name: "WindowControlsTest", Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Services: []application.Service{application.NewService(d)},
	})
	d.createWindow(windowOptions())
	d.tray = d.app.SystemTray.New().SetIcon(icon)
	d.window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		go func() {
			defer d.app.Quit()
			idleError := display.Status{State: "error", Problem: "读取显示路径失败"}
			protected := display.Status{State: "protected", Streaming: true}
			for _, s := range []display.Status{idleError, {State: "waiting"}, protected,
				{State: "error", Streaming: true, Paused: true}, idleError} {
				d.publish(s)
				if d.window.IsVisible() {
					t.Error("待命、正常保护或暂停期间意外弹窗", s)
					return
				}
			}
			// 待命和串流的状态名均为 error，仍需提示新出现的保护异常。
			alert := display.Status{State: "error", Streaming: true, Problem: "无法创建遮罩窗口"}
			d.publish(alert)
			if !d.window.IsVisible() {
				t.Error("串流保护异常未显示窗口")
				return
			}
			check := func(action string, changed func() bool) bool {
				t.Log(action)
				d.window.ExecJS(fmt.Sprintf(`document.querySelector('[data-wml-window="%s"]').click()`, action))
				for range 100 {
					time.Sleep(30 * time.Millisecond)
					if changed() {
						return true
					}
				}
				t.Error("标题栏操作未生效", action)
				return false
			}
			if !check("ToggleMaximise", d.window.IsMaximised) ||
				!check("ToggleMaximise", func() bool { return !d.window.IsMaximised() }) ||
				!check("Minimise", d.window.IsMinimised) {
				return
			}
			d.publish(protected)
			if !d.window.IsMinimised() {
				t.Error("保护恢复时意外还原窗口")
				return
			}
			d.publish(alert)
			if d.window.IsMinimised() || !check("Close", func() bool { return !d.window.IsVisible() }) {
				t.Error("新一轮保护异常未正常还原或关闭窗口")
				return
			}
			alert.Problem = "无法覆盖显示器"
			d.publish(alert)
			if d.window.IsVisible() {
				t.Error("连续异常重复弹窗")
			}
			d.publish(display.Status{State: "waiting"})
			d.show()
			if !d.window.IsVisible() {
				t.Error("手动打开设置失败")
			}
		}()
	})
	if err := d.app.Run(); err != nil {
		t.Fatal(err)
	}
}

func TestDesktop(t *testing.T) {
	if os.Getenv("PICO_TEST_UI") != "1" {
		t.Skip("仅在交互式桌面验证 WebView2")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	run, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	if _, _, err = run.GetStringValue(title); err != registry.ErrNotExist {
		t.Skip("保留已有启动项")
	}
	d := newDesktop()
	exe := filepath.Join(t.TempDir(), title+".exe")
	d.images = display.NewImages(exe)
	s, err := display.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Monitors) != 2 {
		t.Skip("需要两块物理屏")
	}
	ready := make(chan struct{}, 1)
	d.window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { ready <- struct{}{} })
	reply := make(chan string, 1)
	d.app.Event.On("checked", func(e *application.CustomEvent) { reply <- fmt.Sprint(e.Data) })
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			defer d.app.Quit()
			defer func() {
				if err := d.SetAutostart(false); err != nil {
					t.Error(err)
				}
			}()
			select {
			case <-ready:
			case <-time.After(8 * time.Second):
				t.Error("窗口未就绪")
				return
			}
			if d.window.IsVisible() {
				t.Error("启动时窗口未隐藏")
			}
			if err := application.InvokeSyncWithError(func() error { return checkKeyboardRegistration(d) }); err != nil {
				t.Error(err)
				return
			}
			d.images.Describe(&s)
			d.publish(s)
			d.show()
			d.window.ExecJS(`(async()=>{
			  const box=document.getElementById("boot")
			  const wait=()=>new Promise(resolve=>setTimeout(resolve,50))
			  for(let i=0;(box.disabled||document.querySelectorAll(".choose").length!==2)&&i<80;i++) await wait()
			  const checks=[document.getElementById("state").textContent,box.disabled,box.checked]
			  for(let i=0;i<2;i++) {
			    box.click()
			    for(let j=0;box.disabled&&j<40;j++) await wait()
			    checks.push(box.checked)
			  }
			  checks.push(document.getElementById("problem").textContent,document.documentElement.scrollHeight<=innerHeight)
			  const input=document.getElementById("file")
			  input.addEventListener("click",e=>e.preventDefault())
			  for(let i=0;i<2;i++){
			    const menu=document.querySelectorAll(".choose")[i]
			    menu.value="local"
			    menu.dispatchEvent(new Event("change"))
			    const data=new DataTransfer()
			    const blob=i===0?await (await fetch("icon.png")).blob():new Blob(['<svg xmlns="http://www.w3.org/2000/svg" width="250" height="90"><rect width="250" height="90" fill="red"/></svg>'],{type:"image/svg+xml"})
			    data.items.add(new File([blob],i===0?"图标.png":"红色.svg",{type:blob.type}))
			    input.files=data.files
			    input.dispatchEvent(new Event("change"))
			    for(let j=0;j<60&&document.getElementById("monitors").inert;j++) await wait()
			    checks.push(document.getElementById("feedback").textContent)
			  }
			  window.wails.Events.Emit("checked",checks.join("|"))
			})().catch(e=>window.wails.Events.Emit("checked",e.message))`)
			select {
			case result := <-reply:
				t.Log(result)
				if !strings.Contains(result, "等待 PICO 串流|false|false|true|false||true") || strings.Count(result, "已保存本地图片") != 2 {
					t.Error("WebView2 状态或自启开关异常")
				}
			case <-time.After(12 * time.Second):
				t.Error("WebView2 未响应")
				return
			}
			loaded, err := display.Inspect()
			if err != nil || len(loaded.Monitors) != 2 {
				t.Error("显示器变化", err)
				return
			}
			display.NewImages(exe).Describe(&loaded)
			if loaded.Monitors[0].Preview == "" || loaded.Monitors[1].Preview == "" || loaded.Monitors[0].Preview == loaded.Monitors[1].Preview {
				t.Error("重新加载预览失败")
			}
			d.publish(loaded)
			d.window.ExecJS(`(async()=>{
			  const menu=document.querySelector(".choose")
			  menu.value="black"
			  menu.dispatchEvent(new Event("change"))
			  while(document.getElementById("monitors").inert) await new Promise(resolve=>setTimeout(resolve,40))
			  window.wails.Events.Emit("checked",document.getElementById("feedback").textContent)
			})()`)
			select {
			case result := <-reply:
				t.Log(result)
				if !strings.Contains(result, "已保存纯黑") {
					t.Error("重置失败")
				}
			case <-time.After(5 * time.Second):
				t.Error("未收到重置结果")
			}
			display.NewImages(exe).Describe(&loaded)
			if loaded.Monitors[0].Preview != "" || loaded.Monitors[1].Preview == "" {
				t.Error("重置影响了其他屏幕")
			}
			if !d.window.IsVisible() {
				t.Error("未显示设置窗口")
			}
			d.window.Close()
			for range 40 {
				if !d.window.IsVisible() {
					break
				}
				time.Sleep(25 * time.Millisecond)
			}
			if d.window.IsVisible() {
				t.Error("关闭后窗口未隐藏")
			}
			d.show()
			if !d.window.IsVisible() {
				t.Error("无法重新打开设置窗口")
			}
			d.window.Hide()
		}()
	})
	if err := d.app.Run(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = run.GetStringValue(title); err != registry.ErrNotExist {
		t.Fatal("启动项未清理")
	}
}
