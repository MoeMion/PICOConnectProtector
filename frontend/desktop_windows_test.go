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
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"picoscreenprotector/internal/display"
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
	d := &Desktop{keys: display.NewRescueKeys(exe)}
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
	reopened := display.NewRescueKeys(exe)
	if s := reopened.Settings(); s.Keys != s.Default || s.Problem != "" {
		t.Fatal("恢复默认组合后重新加载失败")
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
	if _, _, err = run.GetStringValue("PICOScreenProtector"); err != registry.ErrNotExist {
		t.Skip("保留已有启动项")
	}
	d := newDesktop()
	exe := filepath.Join(t.TempDir(), "PICOScreenProtector.exe")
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
			    document.querySelectorAll(".choose")[i].click()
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
				if !strings.Contains(result, "等待 PICO 串流|false|false|true|false||true") || strings.Count(result, "已保存图片") != 2 {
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
			  const reset=()=>document.querySelectorAll(".reset")
			  for(let i=0;i<50&&reset()[0].hidden;i++) await new Promise(resolve=>setTimeout(resolve,40))
			  reset()[0].click()
			  while(document.getElementById("monitors").inert) await new Promise(resolve=>setTimeout(resolve,40))
			  window.wails.Events.Emit("checked",document.getElementById("feedback").textContent)
			})()`)
			select {
			case result := <-reply:
				t.Log(result)
				if !strings.Contains(result, "已恢复纯黑") {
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
	if _, _, err = run.GetStringValue("PICOScreenProtector"); err != registry.ErrNotExist {
		t.Fatal("启动项未清理")
	}
}
