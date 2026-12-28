package frontend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/mod/semver"
	"golang.org/x/sys/windows"
	"picoconnectprotector/internal/display"
)

func TestStableTags(t *testing.T) {
	for _, r := range []release{{}, {Tag: "v2"}, {Tag: "v1.0.2/other"}, {Tag: "v1.0.03"}, {Tag: "v1.1.0-rc.1"}, {Tag: "v2.0.0", Draft: true}, {Tag: "v2.0.0", Prerelease: true}} {
		if _, err := r.version(); err == nil {
			t.Errorf("无效版本被接受 %+v", r)
		}
	}
	for tag, want := range map[string]int{"v1.0.10": 1, "1.0.3": 1, "v1.0.2": 0, "v1.0.2+build": 0, "v0.9.9": -1} {
		v, err := (release{Tag: tag}).version()
		if err != nil || semver.Compare(v, "v1.0.2") != want {
			t.Errorf("比较失败 %s %v", tag, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := checkSources(ctx, "v1.0.2", releaseSources); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestLiveReleaseSources(t *testing.T) {
	if os.Getenv("PICO_TEST_RELEASE") != "1" {
		t.Skip("需要访问 GitHub 和公开镜像")
	}
	for _, src := range releaseSources {
		r, err := fetchRelease(t.Context(), src)
		if err != nil {
			t.Errorf("%s %v", src, err)
			continue
		}
		v, err := r.version()
		if err != nil {
			t.Errorf("%s %v", src, err)
			continue
		}
		t.Log(src, v)
	}
	// 让首次查询访问 GitHub 上不存在的发布标签，随后通过真实镜像获取版本。
	missing := "https://api.github.com/repos/" + repository + "/releases/tags/invalid-tag"
	if _, err := checkSources(t.Context(), "v1.0.2", []string{missing}); err == nil {
		t.Fatal("失败时误报当前为最新版")
	}
	tag, err := checkSources(t.Context(), "v1.0.0", append([]string{missing}, releaseSources[1:]...))
	if err != nil || tag == "" {
		t.Fatal("镜像查询失败", tag, err)
	}
	t.Log("镜像返回", tag)
}

// 使用真实发布和隐藏 WebView2，分别以历史版本及当前版本检查更新。
func TestUpdateFooter(t *testing.T) {
	current := os.Getenv("PICO_TEST_UPDATE_UI")
	if current == "" {
		t.Skip("需要指定本地版本并访问项目发布页")
	}
	r, err := fetchRelease(t.Context(), latestAPI)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := r.version()
	if err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	exe := filepath.Join(t.TempDir(), "footer.exe")
	d := &Desktop{version: current, keys: display.NewRescueKeys(exe)}
	d.status.Store(&display.Status{State: "waiting"})
	d.app = application.New(application.Options{Name: "PICOUpdateTest", Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(assets)}, Services: []application.Service{application.NewService(d)}})
	opts := windowOptions()
	opts.Width, opts.Height = 460, 410
	d.createWindow(opts)
	reply := make(chan string, 1)
	d.app.Event.On("footer-result", func(e *application.CustomEvent) { reply <- fmt.Sprint(e.Data) })
	d.window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		d.window.ExecJS(fmt.Sprintf(`(async()=>{
			const el=id=>document.getElementById(id)
			const check=el("version"), badge=el("release"), github=el("github")
			const wait=async()=>{for(let i=0;i<400;i++){if(!check.disabled)return;await new Promise(resolve=>setTimeout(resolve,50))}throw Error("等待更新超时")}
			await wait()
			if(el("versionText").textContent!==%q||github.href!==%q||typeof window.wails.Browser.OpenURL!=="function")throw Error("版本或项目链接不正确")
			const expected=%t
			if((badge.offsetWidth>0)!==expected||expected&&badge.href!==%q)throw Error("新版本链接异常 "+badge.href)
			check.click()
			await wait()
			if(!expected&&el("updateStatus").textContent!=="已是最新版"||expected&&badge.hidden)throw Error("手动检查异常 "+el("updateStatus").textContent)
			const bar=github.closest("footer")
			if(bar.scrollWidth>bar.clientWidth || Math.abs(bar.getBoundingClientRect().bottom-innerHeight)>1 || document.documentElement.scrollHeight>innerHeight)throw Error("底栏布局异常")
			if(%t) {
				for(const link of expected?[github,badge]:[github]) {
					const event=new MouseEvent("click",{cancelable:true})
					await link.onclick(event)
					if(!event.defaultPrevented||el("updateStatus").textContent==="无法打开浏览器")throw Error("外部浏览器调用失败")
				}
			}
			window.wails.Events.Emit("footer-result","ok")
		})().catch(e=>window.wails.Events.Emit("footer-result",e.message))`, current, d.AppInfo().GitHub, semver.Compare(latest, current) > 0, d.AppInfo().GitHub+"/releases/tag/"+r.Tag, os.Getenv("PICO_TEST_OPEN_LINKS") == "1"))
	})
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			defer d.app.Quit()
			select {
			case got := <-reply:
				if got != "ok" || d.window.IsVisible() {
					t.Error(got)
				}
			case <-time.After(45 * time.Second):
				t.Error("等待底栏超时")
			}
		}()
	})
	if err := d.app.Run(); err != nil {
		t.Fatal(err)
	}
}
