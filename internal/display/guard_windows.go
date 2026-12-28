package display

import (
	"errors"
	"slices"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
	"picoconnectprotector/internal/stream"
)

type Guard struct {
	images          *Images
	windows         masks
	engaged, paused bool
	keys            *RescueKeys
	emergency       <-chan struct{}
}

func NewGuard(images *Images, keys *RescueKeys) *Guard {
	return &Guard{images: images, windows: make(masks), keys: keys}
}

func (g *Guard) clear() error {
	if len(g.windows) == 0 && g.emergency == nil {
		return nil
	}
	return application.InvokeSyncWithError(func() error {
		if err := g.windows.sync(nil); err != nil {
			return err
		}
		if g.emergency != nil {
			if err := g.keys.Stop(); err != nil {
				return err
			}
			g.emergency = nil
		}
		return nil
	})
}

func (g *Guard) leave() error {
	if g.engaged && !g.paused {
		select {
		case <-g.emergency:
			g.paused = true
		default:
			if err := lockAndConfirm(g.emergency); err != nil {
				return err
			}
		}
	}
	g.engaged, g.paused = false, false
	return g.clear()
}

func (g *Guard) SetProtection(enabled bool) error {
	if enabled {
		g.paused = false
		return nil
	}
	g.engaged, g.paused = false, true
	return g.clear()
}

// 在解码图片之前确定保护范围，避免短暂遮住已关闭保护的屏幕。
func (images *Images) targets(s *Status) (map[Bounds]*picture, bool) {
	images.mu.Lock()
	defer images.mu.Unlock()
	s.SettingsError = images.settingsError
	enabled := make(map[Bounds]bool)
	wanted := make(map[Bounds]*picture)
	shared := false
	for i := range s.Monitors {
		d := &s.Monitors[i]
		d.Enabled, d.Shared = enabled[d.Bounds]
		if d.Shared {
			continue
		}
		d.Enabled = !slices.Contains(images.disabled, d.ID)
		enabled[d.Bounds] = d.Enabled
		if !d.Enabled {
			continue
		}
		if slices.Contains(s.PICO, d.Bounds) {
			shared = true
			continue
		}
		wanted[d.Bounds] = nil
	}
	return wanted, shared
}

func (images *Images) Describe(s *Status) {
	images.targets(s)
	images.previews(s, nil)
}

func (images *Images) previews(s *Status, wanted map[Bounds]*picture) {
	previews := make(map[Bounds]string)
	for i := range s.Monitors {
		d := &s.Monitors[i]
		if preview, ok := previews[d.Bounds]; ok {
			d.Preview, d.Problem = preview, "复制屏共用同一遮罩"
			continue
		}
		p := images.get(d.ID)
		d.Preview, d.Problem = p.preview, p.problem
		previews[d.Bounds] = p.preview
		if _, ok := wanted[d.Bounds]; ok {
			wanted[d.Bounds] = p
		}
	}
}

func (g *Guard) Update(s *Status) error {
	s.Paused = g.paused
	wanted, shared := g.images.targets(s)
	switch {
	case !s.Streaming:
		s.State = "waiting"
	case g.paused:
		s.State = "paused"
		if err := g.clear(); err != nil {
			return err
		}
	case len(wanted) == 0 && !shared:
		s.State = "inactive"
		if len(s.Monitors) > 0 {
			g.engaged = false
		}
		if err := g.clear(); err != nil {
			return err
		}
	default:
		if g.emergency == nil {
			events, err := application.InvokeSyncWithResultAndError(g.keys.Start)
			if err != nil {
				return err
			}
			g.emergency = events
		}
		g.engaged = true
		added := false
		for b := range wanted {
			if _, ok := g.windows[b]; !ok {
				added = true
				break
			}
		}
		// 先对新增区域铺黑，避免从磁盘解码图片期间显示桌面。
		if added || len(wanted) != len(g.windows) {
			if err := application.InvokeSyncWithError(func() error {
				for b, h := range g.windows {
					if _, ok := wanted[b]; ok {
						wanted[b] = paintData[h]
					}
				}
				return g.windows.sync(wanted)
			}); err != nil {
				return err
			}
		}
		g.images.previews(s, wanted)
		if err := application.InvokeSyncWithError(func() error { return g.windows.sync(wanted) }); err != nil {
			return err
		}
		if shared {
			return errors.New("PICO 与物理屏正在复制同一画面，该物理屏未遮盖。请切换到扩展模式")
		}
		s.State = "protected"
		return nil
	}
	g.images.previews(s, nil)
	return nil
}

type ProtectionRequest struct {
	Enabled bool
	Result  chan error
}

func Run(images *Images, keys *RescueKeys, power *DisplayPower, changes, quit <-chan struct{}, protection <-chan ProtectionRequest, publish func(Status)) {
	stop := make(chan struct{})
	defer close(stop)
	g := NewGuard(images, keys)
	updates := make(chan stream.State)
	go stream.Watch(stop, updates)
	var current stream.State
	var exit bool
	var pending chan error
	for {
		s := Status{Streaming: current.Active, Paused: g.paused}
		var err error
		next := updates
		// 串流结束时先锁定和撤罩，避免显示器热插拔期间枚举失败阻塞锁屏。
		if exit || !current.Active {
			// 断开和手动关闭同时到达时，在请求锁屏之前处理关闭操作。
			if g.engaged {
				select {
				case req := <-protection:
					if req.Enabled {
						req.Result <- errors.New("桌面串流已结束")
					} else {
						req.Result <- g.SetProtection(false)
					}
				default:
				}
			}
			err = g.leave()
			if err != nil {
				next = nil
			} else if exit {
				return
			}
		}
		if err == nil {
			s, err = Inspect()
			s.Streaming, s.Paused, s.preparing = current.Active, g.paused, current.Preparing
			if err == nil {
				err = g.Update(&s)
				if err == nil && current.Problem != "" && !g.paused {
					err = errors.New(current.Problem)
				}
			} else if (s.Streaming || s.preparing) && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				// 仅过滤非控制台会话的显示枚举权限错误。遮罩和急救键失败仍需告警。
				var session uint32
				s.remoteDisplayError = windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) == nil &&
					session != windows.WTSGetActiveConsoleSessionId()
			}
		}
		// 待命时由 Windows 的显示变化消息和串流事件唤醒。
		var refresh <-chan time.Time
		if g.engaged || err != nil {
			refresh = time.After(time.Second)
		}
		if err != nil {
			s.State = "error"
			s.Problem = err.Error()
		}
		power.Apply(&s)
		publish(s)
		if pending != nil {
			pending <- err
			pending = nil
		}
		select {
		case <-g.emergency:
			// 急救优先撤罩，显示器枚举失败也不影响恢复。
			if g.engaged || len(g.windows) > 0 {
				if err := g.SetProtection(false); err != nil {
					publish(Status{State: "error", Problem: err.Error(), Streaming: current.Active, Paused: true})
				}
			}
		case req := <-protection:
			if !current.Active || exit {
				req.Result <- errors.New("桌面串流已结束")
			} else if err := g.SetProtection(req.Enabled); err != nil {
				req.Result <- err
			} else {
				pending = req.Result
			}
		case current = <-next:
		case <-changes:
		case <-refresh:
		case <-quit:
			exit = true
		}
	}
}
