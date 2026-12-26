package frontend

import (
	"embed"
	"errors"
	"log"
	"os"
	"reflect"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"picoscreenprotector/internal/display"
)

//go:embed index.html icon.png
var assets embed.FS

//go:embed icon.png
var icon []byte

const title = "PICO互联隐私屏"

type Desktop struct {
	app           *application.App
	window        *application.WebviewWindow
	tray          *application.SystemTray
	status        atomic.Pointer[display.Status]
	images        *display.Images
	keys          display.RescueKeys
	changes, quit chan struct{}
}

func (d *Desktop) Status() display.Status {
	if s := d.status.Load(); s != nil {
		return *s
	}
	return display.Status{State: "starting"}
}

func (d *Desktop) Autostart() (bool, error) { return d.app.Autostart.IsEnabled() }

func (d *Desktop) RescueSettings() display.RescueSettings {
	return application.InvokeSyncWithResult(d.keys.Settings)
}

func (d *Desktop) SetRescueKeys(first, second uint16) (display.RescueSettings, error) {
	return application.InvokeSyncWithResultAndError(func() (display.RescueSettings, error) {
		err := d.keys.Save(first, second)
		return d.keys.Settings(), err
	})
}

func (d *Desktop) SetImage(id, data string) error {
	for _, m := range d.Status().Monitors {
		if m.ID != id || m.Shared {
			continue
		}
		if err := d.images.Save(id, data); err != nil {
			return err
		}
		select {
		case d.changes <- struct{}{}:
		default:
		}
		return nil
	}
	return errors.New("显示器已断开")
}

func (d *Desktop) SetAutostart(enable bool) error {
	if enable {
		return d.app.Autostart.EnableWithOptions(application.AutostartOptions{Identifier: "PICOScreenProtector"})
	}
	return d.app.Autostart.Disable()
}

func (d *Desktop) show() {
	if d.window.IsMinimised() {
		d.window.UnMinimise()
	}
	if s := d.Status(); s.Streaming && len(s.PICO) > 0 && s.State != "paused" {
		p := s.PICO[0]
		application.InvokeSync(func() {
			h := uintptr(d.window.NativeWindow())
			r := w32.GetWindowRect(h)
			w32.SetWindowPos(h, 0, p.X+(p.Width-int(r.Right-r.Left))/2, p.Y+(p.Height-int(r.Bottom-r.Top))/2, 0, 0, w32.SWP_NOSIZE|w32.SWP_NOZORDER|w32.SWP_NOACTIVATE)
		})
	} else if !d.window.IsVisible() {
		d.window.Center()
	}
	d.window.Show().Focus()
}

func (d *Desktop) publish(s display.Status) {
	prev := d.Status()
	if reflect.DeepEqual(prev, s) {
		return
	}
	d.status.Store(&s)
	label := map[string]string{"waiting": "等待 PICO 串流", "protected": "隐私保护中", "paused": "已恢复全部屏幕", "error": "保护异常"}
	d.tray.SetTooltip(title + " · " + label[s.State])
	d.app.Event.Emit("status", s)
	if (s.State == "error" || s.State == "protected" && d.window.IsVisible()) && prev.State != s.State {
		d.show()
	}
}

func newDesktop() *Desktop {
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	d := &Desktop{images: display.NewImages(exe), keys: display.NewRescueKeys(exe), changes: make(chan struct{}, 1), quit: make(chan struct{}, 1)}
	d.app = application.New(application.Options{
		Name: title, Icon: icon,
		Assets:   application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Services: []application.Service{application.NewService(d)},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "PICOScreenProtector",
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
				switch msg {
				case 0x007e, 0x0219, 0x0218: // WM_DISPLAYCHANGE、WM_DEVICECHANGE、WM_POWERBROADCAST
					select {
					case d.changes <- struct{}{}:
					default:
					}
				}
				return 0, false
			},
		},
	})
	d.window = d.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: title, URL: "/", Width: 514, Height: 600, MinWidth: 460, MinHeight: 410, Hidden: true,
	})
	d.keys.Window = d.window
	d.window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		d.window.Hide()
	})
	d.tray = d.app.SystemTray.New().SetIcon(icon).OnClick(d.show)
	d.tray.SetTooltip(title)
	menu := d.app.NewMenu()
	menu.Add("打开" + title + "设置").OnClick(func(*application.Context) { d.show() })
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

func Run() {
	d := newDesktop()
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			display.Run(d.images, &d.keys, d.changes, d.quit, d.publish)
			d.app.Quit()
		}()
	})
	if err := d.app.Run(); err != nil {
		log.Fatal(err)
	}
}
