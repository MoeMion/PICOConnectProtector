package frontend

import (
	"embed"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows/registry"
	"picoconnectprotector/internal/display"
	"picoconnectprotector/internal/stream"
)

//go:embed index.html icon.png evening.svg valley.svg
var assets embed.FS

//go:embed icon.png
var icon []byte

const (
	title = "PICOConnectProtector"
	// 与旧版共用互斥标识，防止两个托盘进程同时控制屏幕。
	instanceID = "PICOScreenProtector"
)

type Desktop struct {
	version       string
	app           *application.App
	window        *application.WebviewWindow
	tray          *application.SystemTray
	status        atomic.Pointer[display.Status]
	images        *display.Images
	power         *display.DisplayPower
	recovery      stream.Recovery
	keys          display.RescueKeys
	changes, quit chan struct{}
	protection    chan display.ProtectionRequest
	stopped       chan struct{}
}

func (d *Desktop) Status() display.Status {
	if s := d.status.Load(); s != nil {
		return *s
	}
	return display.Status{State: "starting"}
}

func (d *Desktop) Autostart() (bool, error) { return d.app.Autostart.IsEnabled() }

func (d *Desktop) reportRecovery(err error) {
	d.power.RecoveryError(err)
	d.refresh()
}

// 只迁移与本程序位于同一目录的旧版启动项。
func (d *Desktop) migrateAutostart() error {
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), title+".exe") {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	old, _, err := key.GetStringValue(instanceID)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil || !strings.EqualFold(strings.Trim(old, `"`), filepath.Join(filepath.Dir(exe), instanceID+".exe")) {
		return err
	}
	if err := d.SetAutostart(true); err != nil {
		return err
	}
	return key.DeleteValue(instanceID)
}

func (d *Desktop) RescueSettings() display.RescueSettings {
	return application.InvokeSyncWithResult(d.keys.Settings)
}

func (d *Desktop) SetRescueKeys(first, second uint16) (display.RescueSettings, error) {
	return application.InvokeSyncWithResultAndError(func() (display.RescueSettings, error) {
		err := d.keys.Save(first, second)
		return d.keys.Settings(), err
	})
}

func (d *Desktop) monitor(id string) (display.Monitor, error) {
	for _, m := range d.Status().Monitors {
		if m.ID == id && !m.Shared {
			return m, nil
		}
	}
	return display.Monitor{}, errors.New("显示器已断开或正在复制其他屏幕")
}

func (d *Desktop) Wallpaper(id string) (string, error) {
	m, err := d.monitor(id)
	if err != nil {
		return "", err
	}
	path, err := m.WallpaperPath()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("无法读取当前壁纸文件")
	}
	return "data:" + http.DetectContentType(data) + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func (d *Desktop) SetImage(id, data string) error {
	if _, err := d.monitor(id); err != nil {
		return err
	}
	if err := d.images.Save(id, data); err != nil {
		return err
	}
	d.refresh()
	return nil
}

func (d *Desktop) SetMonitorEnabled(id string, enabled bool) error {
	if _, err := d.monitor(id); err != nil {
		return err
	}
	if err := d.images.SetEnabled(id, enabled); err != nil {
		return err
	}
	d.refresh()
	return nil
}

func (d *Desktop) SetProtection(enabled bool) error {
	if !d.Status().Streaming {
		return errors.New("桌面串流已结束")
	}
	req := display.ProtectionRequest{Enabled: enabled, Result: make(chan error, 1)}
	select {
	case d.protection <- req:
		return <-req.Result
	case <-d.stopped:
		return errors.New("保护服务已退出")
	}
}

func (d *Desktop) refresh() {
	select {
	case d.changes <- struct{}{}:
	default:
	}
}

func (d *Desktop) SetAutostart(enable bool) error {
	if enable {
		return d.app.Autostart.EnableWithOptions(application.AutostartOptions{Identifier: title})
	}
	return d.app.Autostart.Disable()
}

func (d *Desktop) SetWakeOnStream(enabled bool) error {
	hwnd := application.InvokeSyncWithResult(func() uintptr { return uintptr(d.window.NativeWindow()) })
	if err := d.power.SetEnabled(hwnd, enabled); err != nil {
		return err
	}
	d.refresh()
	return nil
}

func (d *Desktop) position(s display.Status) {
	if s.Streaming && len(s.PICO) > 0 && !s.Paused {
		p := s.PICO[0]
		application.InvokeSync(func() {
			h := uintptr(d.window.NativeWindow())
			r := w32.GetWindowRect(h)
			w32.SetWindowPos(h, 0, p.X+(p.Width-int(r.Right-r.Left))/2, p.Y+(p.Height-int(r.Bottom-r.Top))/2, 0, 0, w32.SWP_NOSIZE|w32.SWP_NOZORDER|w32.SWP_NOACTIVATE)
		})
	} else if !d.window.IsVisible() {
		d.window.Center()
	}
}

func (d *Desktop) show() {
	if d.window.IsMinimised() {
		d.window.UnMinimise()
	}
	d.position(d.Status())
	d.window.Show().Focus()
}

func (d *Desktop) publish(s display.Status) {
	prev := d.Status()
	if reflect.DeepEqual(prev, s) {
		return
	}
	d.status.Store(&s)
	if prev.Busy() && !s.Busy() {
		d.recovery.Idle()
	}
	label := map[string]string{"waiting": "等待 PICO 串流", "protected": "隐私保护中", "paused": "已暂停保护", "inactive": "未启用屏幕保护", "error": "保护异常"}
	d.tray.SetTooltip(title + " · " + label[s.State])
	d.app.Event.Emit("status", s)
	if s.ProtectionError() && !prev.ProtectionError() {
		d.show()
	} else if s.State == "protected" && prev.State != s.State && d.window.IsVisible() && !d.window.IsMinimised() {
		d.position(s)
	}
}

func windowOptions() application.WebviewWindowOptions {
	return application.WebviewWindowOptions{
		Title: title, URL: "/", Width: 514, Height: 668, MinWidth: 460, MinHeight: 410,
		Hidden: true, Frameless: true,
		MinimiseButtonState: application.ButtonEnabled,
		MaximiseButtonState: application.ButtonEnabled,
		CloseButtonState:    application.ButtonEnabled,
		Windows:             application.WindowsWindow{NonClientRegionSupport: true},
	}
}

func (d *Desktop) createWindow(opts application.WebviewWindowOptions) {
	d.window = d.app.Window.NewWithOptions(opts)
	d.keys.Window = d.window
	d.window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		d.window.Hide()
	})
}

func newDesktop() *Desktop {
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	d := &Desktop{
		images: display.NewImages(exe), keys: display.NewRescueKeys(exe),
		power:   display.NewDisplayPower(exe),
		changes: make(chan struct{}, 1), quit: make(chan struct{}, 1),
		protection: make(chan display.ProtectionRequest), stopped: make(chan struct{}),
	}
	d.app = application.New(application.Options{
		Name: title, Icon: icon,
		Assets:   application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Services: []application.Service{application.NewService(d)},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: instanceID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if d.window != nil {
					d.show()
				}
			},
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
			WndProcInterceptor: func(hwnd uintptr, msg uint32, wp, lp uintptr) (uintptr, bool) {
				d.keys.Handle(hwnd, msg, wp, lp)
				if msg == w32.WM_POWERBROADCAST && wp == w32.PBT_POWERSETTINGCHANGE {
					d.power.Handle(lp)
				}
				switch msg {
				case 0x02b1: // WM_WTSSESSION_CHANGE
					d.recovery.Handle(hwnd, wp, lp)
				case 0x007e, 0x0219, 0x0218: // WM_DISPLAYCHANGE、WM_DEVICECHANGE、WM_POWERBROADCAST
					d.refresh()
				}
				return 0, false
			},
		},
	})
	d.createWindow(windowOptions())
	d.tray = d.app.SystemTray.New().SetIcon(icon).OnClick(d.show)
	d.tray.SetTooltip(title)
	menu := d.app.NewMenu()
	menu.Add("打开 " + title + " 设置").OnClick(func(*application.Context) { d.show() })
	menu.AddSeparator()
	menu.Add("退出（保护中将锁屏并恢复）").OnClick(func(*application.Context) {
		select {
		case d.quit <- struct{}{}:
		default:
		}
	})
	d.tray.SetMenu(menu)
	return d
}

func Run(version string) {
	d := newDesktop()
	d.version = version
	if err := d.migrateAutostart(); err != nil {
		log.Printf("迁移旧版启动项失败 %v", err)
	}
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			application.InvokeSync(func() {
				hwnd := uintptr(d.window.NativeWindow())
				d.power.Start(hwnd)
				if err := d.recovery.Start(hwnd, d.power.Enabled, func() bool { return d.Status().Busy() }, d.power.WakeConsole, d.reportRecovery); err != nil {
					d.reportRecovery(err)
				}
			})
			display.Run(d.images, &d.keys, d.power, d.changes, d.quit, d.protection, d.publish)
			if err := application.InvokeSyncWithError(d.recovery.Stop); err != nil {
				log.Print(err)
			}
			d.recovery.Wait()
			if err := d.power.Stop(); err != nil {
				log.Print(err)
			}
			close(d.stopped)
			d.app.Quit()
		}()
	})
	if err := d.app.Run(); err != nil {
		log.Fatal(err)
	}
}
