package display

import (
	"errors"
	"slices"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"picoscreenprotector/internal/stream"
)

type guard struct {
	images          *Images
	windows         masks
	engaged, paused bool
	keys            *RescueKeys
	emergency       <-chan struct{}
}

func (g *guard) clear() error {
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

func (g *guard) leave() error {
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

func (g *guard) rescue() error {
	g.engaged, g.paused = false, true
	return g.clear()
}

func (images *Images) Describe(s *Status) map[Bounds]*picture {
	wanted := make(map[Bounds]*picture)
	for i := range s.Monitors {
		d := &s.Monitors[i]
		if p, ok := wanted[d.Bounds]; ok {
			d.Preview, d.Problem, d.Shared = p.preview, "复制屏共用同一遮罩", true
			continue
		}
		p := images.get(d.ID)
		d.Preview, d.Problem = p.preview, p.problem
		wanted[d.Bounds] = p
	}
	return wanted
}

func (g *guard) update(s *Status) error {
	switch {
	case !s.Streaming:
		s.State = "waiting"
	case g.paused:
		s.State = "paused"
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
		initial := make(map[Bounds]*picture)
		shared := false
		added := false
		for _, d := range s.Monitors {
			if slices.Contains(s.PICO, d.Bounds) {
				shared = true
				continue
			}
			initial[d.Bounds] = nil
			if _, ok := g.windows[d.Bounds]; !ok {
				added = true
			}
		}
		// 先对新增区域铺黑，避免从磁盘解码图片期间显示桌面。
		if added || len(initial) != len(g.windows) {
			if err := application.InvokeSyncWithError(func() error {
				for b, h := range g.windows {
					if _, ok := initial[b]; ok {
						initial[b] = paintData[h]
					}
				}
				return g.windows.sync(initial)
			}); err != nil {
				return err
			}
		}
		wanted := g.images.Describe(s)
		for _, p := range s.PICO {
			delete(wanted, p)
		}
		if err := application.InvokeSyncWithError(func() error { return g.windows.sync(wanted) }); err != nil {
			return err
		}
		if shared {
			return errors.New("PICO 与物理屏正在复制同一画面，该物理屏未遮盖。请切换到扩展模式")
		}
		s.State = "protected"
		return nil
	}
	g.images.Describe(s)
	return nil
}

func Run(images *Images, keys *RescueKeys, changes, quit <-chan struct{}, publish func(Status)) {
	stop := make(chan struct{})
	defer close(stop)
	g := guard{images: images, windows: make(masks), keys: keys}
	updates := make(chan stream.State)
	go stream.Watch(stop, updates)
	var current stream.State
	var exit bool
	for {
		var s Status
		var err error
		next := updates
		// 串流结束时先锁定和撤罩，避免显示器热插拔期间枚举失败阻塞锁屏。
		if exit || !current.Active {
			err = g.leave()
			if err != nil {
				next = nil
			} else if exit {
				return
			}
		}
		if err == nil {
			s, err = Inspect()
			if err == nil {
				s.Streaming = current.Active
				err = g.update(&s)
				if err == nil && current.Problem != "" && !g.paused {
					err = errors.New(current.Problem)
				}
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
		publish(s)
		select {
		case <-g.emergency:
			// 急救优先撤罩，显示器枚举失败也不影响恢复。
			if g.engaged || len(g.windows) > 0 {
				if err := g.rescue(); err != nil {
					publish(Status{State: "error", Problem: err.Error()})
				}
			}
		case current = <-next:
		case <-changes:
		case <-refresh:
		case <-quit:
			exit = true
		}
	}
}
