package stream

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

var wts = windows.NewLazySystemDLL("wtsapi32.dll")

// 断开的用户会话与未登录的物理控制台必须同时存在。
func ConsoleAvailable(own, console uint32) (bool, error) {
	if own == console || console == ^uint32(0) {
		return false, nil
	}
	var sessions *windows.WTS_SESSION_INFO
	var n uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &sessions, &n); err != nil {
		return false, err
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(sessions)))
	var disconnected, available bool
	for _, s := range unsafe.Slice(sessions, n) {
		switch s.SessionID {
		case own:
			disconnected = s.State == windows.WTSDisconnected
		case console:
			available = s.State == windows.WTSConnected
		default:
			if s.State == windows.WTSActive {
				return false, nil
			}
		}
	}
	return disconnected && available, nil
}

type Recovery struct {
	hwnd    uintptr
	own     uint32
	enabled func() bool
	wake    func() error
	busy    func() bool
	idle    chan struct{}
	report  func(error)
	cancel  context.CancelFunc
	workers sync.WaitGroup
	serial  sync.Mutex
}

// Start、Handle 和 Stop 由同一个窗口线程调用。
func (r *Recovery) Start(hwnd uintptr, enabled, busy func() bool, wake func() error, report func(error)) error {
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &r.own); err != nil {
		return err
	}
	if ok, _, err := wts.NewProc("WTSRegisterSessionNotification").Call(hwnd, 0); ok == 0 {
		return fmt.Errorf("无法监听远程桌面断开事件 %w", err)
	}
	r.hwnd, r.enabled, r.busy, r.report = hwnd, enabled, busy, report
	r.wake = wake
	r.idle = make(chan struct{}, 1)
	return nil
}

func (r *Recovery) Idle() {
	select {
	case r.idle <- struct{}{}:
	default:
	}
}

func (r *Recovery) Handle(hwnd, event, session uintptr) {
	if r.hwnd == 0 || hwnd != r.hwnd || session != uintptr(r.own) {
		return
	}
	switch event {
	case windows.WTS_REMOTE_DISCONNECT, windows.WTS_REMOTE_CONNECT, windows.WTS_CONSOLE_CONNECT, windows.WTS_SESSION_LOGOFF:
		if r.cancel != nil {
			r.cancel()
			r.cancel = nil
		}
	default:
		return
	}
	if event != windows.WTS_REMOTE_DISCONNECT || !r.enabled() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.workers.Go(func() {
		defer cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
		for r.busy() {
			select {
			case <-ctx.Done():
				return
			case <-r.idle:
			}
		}
		r.serial.Lock()
		defer r.serial.Unlock()
		if ctx.Err() != nil {
			return
		}
		r.report(r.recover(ctx))
	})
}

func (r *Recovery) Stop() error {
	if r.hwnd == 0 {
		return nil
	}
	if r.cancel != nil {
		r.cancel()
	}
	hwnd := r.hwnd
	r.hwnd = 0
	if ok, _, err := wts.NewProc("WTSUnRegisterSessionNotification").Call(hwnd); ok == 0 {
		return err
	}
	return nil
}

func (r *Recovery) Wait() { r.workers.Wait() }

func (r *Recovery) allowed(ctx context.Context, console uint32) (bool, error) {
	if ctx.Err() != nil || !r.enabled() || r.busy() || windows.WTSGetActiveConsoleSessionId() != console {
		return false, nil
	}
	return ConsoleAvailable(r.own, console)
}

func (r *Recovery) recover(ctx context.Context) error {
	console := windows.WTSGetActiveConsoleSessionId()
	if ok, err := r.allowed(ctx, console); !ok {
		return err
	}
	c, err := findClient(r.own, installed())
	if err != nil || c == nil {
		return err
	}
	defer windows.CloseHandle(c.handle)
	service, err := openService(windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return err
	}
	defer service.Close()
	p, err := inspectComponents(service)
	if err != nil {
		return err
	}
	if err := p.checkSessions(r.own, console); err != nil {
		return err
	}
	if ok, err := r.allowed(ctx, console); !ok {
		return err
	}
	// 即使采集进程已就绪，系统也可能仍处于现代待机。
	wakeErr := r.wake()
	if p.ready(console) {
		return wakeErr
	}
	return errors.Join(wakeErr, r.repair(ctx, console, c, service, p))
}

func (r *Recovery) repair(ctx context.Context, console uint32, c *client, service *mgr.Service, p components) error {
	if windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("请以普通用户身份运行隐私屏")
	}
	if p.needsService(console) {
		control, err := openService(windows.SERVICE_QUERY_STATUS | controlRights)
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return errors.New("请重新开启串流唤醒以授权 PICO 服务")
		}
		if err != nil {
			return err
		}
		defer control.Close()
		if err := c.idle(); err != nil {
			return err
		}
		if ok, err := r.allowed(ctx, console); !ok {
			return err
		}
		if err := restartService(control); err != nil {
			return err
		}
		p, err = waitComponents(service, func(p components) bool { return p.agent.pid != 0 })
		if err != nil || p.ready(console) {
			return err
		}
		if p.agent.session != console {
			return errors.New("PICO 串流服务未进入物理控制台")
		}
		if err := p.checkSessions(r.own, console); err != nil {
			return err
		}
	}
	if err := c.idle(); err != nil {
		return err
	}
	if ok, err := r.allowed(ctx, console); !ok {
		return err
	}
	return c.recreateCapture(service, console)
}

func waitComponents(service *mgr.Service, ready func(components) bool) (components, error) {
	deadline := time.Now().Add(15 * time.Second)
	for {
		p, err := inspectComponents(service)
		if err != nil || ready(p) {
			return p, err
		}
		if time.Now().After(deadline) {
			return p, errors.New("等待 PICO 采集组件变更超时")
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (c *client) recreateCapture(service *mgr.Service, console uint32) error {
	if err := c.shutdown(); err != nil {
		return err
	}
	// 客户端退出后必须重新启动，重连、退出本程序或组件异常都不能中断。
	var stopErr error
	if result, err := windows.WaitForSingleObject(c.handle, 10000); err != nil || result != windows.WAIT_OBJECT_0 {
		stopErr = errors.Join(errors.New("等待 PICO 客户端退出超时"), err)
	} else {
		_, stopErr = waitComponents(service, func(p components) bool { return p.capture.pid == 0 })
	}
	if err := c.reopen(); err != nil {
		return errors.Join(stopErr, err)
	}
	if stopErr != nil {
		return fmt.Errorf("旧采集进程未退出 %w", stopErr)
	}
	_, err := waitComponents(service, func(p components) bool { return p.ready(console) })
	if err != nil {
		return fmt.Errorf("物理屏采集未就绪 %w", err)
	}
	return nil
}
