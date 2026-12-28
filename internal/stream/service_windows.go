package stream

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName   = "PICO Streaming Service V2"
	controlRights = windows.SERVICE_START | windows.SERVICE_STOP
)

func openService(access uint32) (*mgr.Service, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, err
	}
	defer windows.CloseServiceHandle(scm)
	name, err := windows.UTF16PtrFromString(serviceName)
	if err != nil {
		return nil, err
	}
	h, err := windows.OpenService(scm, name, access)
	if err != nil {
		return nil, err
	}
	return &mgr.Service{Name: serviceName, Handle: h}, nil
}

type component struct {
	pid, session uint32
}

type components struct {
	host           uint32
	captureParent  uint32
	agent, capture component
}

// 服务宿主留在会话 0。重启服务后旧采集进程可能成为孤儿，不能只查询新宿主的子进程。
func inspectComponents(service *mgr.Service) (components, error) {
	status, err := service.Query()
	if err != nil {
		return components{}, err
	}
	if status.State != svc.Running || status.ProcessId == 0 {
		return components{}, errors.New("PICO 串流服务未运行")
	}
	state := components{host: status.ProcessId}
	// 普通用户无法逐一打开系统服务进程。由同一次系统快照读取父进程和会话。
	var buf []byte
	for size := uint32(1 << 20); ; size += 65536 {
		buf = make([]byte, size)
		err = windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&buf[0]), size, &size)
		if !errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			if err != nil {
				return components{}, err
			}
			break
		}
	}
	for {
		p := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&buf[0]))
		name := p.ImageName.String()
		var target *component
		switch {
		case strings.EqualFold(name, "PICO Streaming Service.exe") && uint32(p.InheritedFromUniqueProcessID) == state.host:
			target = &state.agent
		case strings.EqualFold(name, "PICO Connect.Remote Control.exe"):
			target = &state.capture
			state.captureParent = uint32(p.InheritedFromUniqueProcessID)
		}
		if target != nil {
			if target.pid != 0 {
				return components{}, fmt.Errorf("检测到多个 %s，已取消恢复", name)
			}
			*target = component{uint32(p.UniqueProcessID), p.SessionID}
		}
		if p.NextEntryOffset == 0 {
			break
		}
		buf = buf[p.NextEntryOffset:]
	}
	return state, nil
}

func (p components) ready(console uint32) bool {
	return !p.needsService(console) && p.capture.pid != 0 && p.capture.session == console && p.captureParent == p.agent.pid
}

func (p components) needsService(console uint32) bool {
	return p.agent.pid == 0 || p.agent.session != console
}

func (p components) checkSessions(own, console uint32) error {
	for _, c := range []component{p.agent, p.capture} {
		if c.pid != 0 && c.session != own && c.session != console {
			return errors.New("其他会话正在使用 PICO 组件")
		}
	}
	return nil
}

func waitService(service *mgr.Service, wanted svc.State) error {
	deadline := time.Now().Add(45 * time.Second)
	var checkpoint uint32
	for {
		var status windows.SERVICE_STATUS_PROCESS
		var size uint32
		if err := windows.QueryServiceStatusEx(service.Handle, windows.SC_STATUS_PROCESS_INFO, (*byte)(unsafe.Pointer(&status)), uint32(unsafe.Sizeof(status)), &size); err != nil {
			return err
		}
		state := svc.State(status.CurrentState)
		if state == wanted {
			return nil
		}
		// 服务仍报告进度时继续等待，卡在停止过程中时也允许托盘退出。
		if status.CheckPoint > checkpoint {
			checkpoint = status.CheckPoint
			deadline = time.Now().Add(max(45*time.Second, time.Duration(status.WaitHint)*time.Millisecond))
		}
		if wanted == svc.Running && state == svc.Stopped {
			return fmt.Errorf("PICO 服务启动失败，错误码 %d", status.Win32ExitCode)
		}
		if time.Now().After(deadline) {
			return errors.New("等待 PICO 服务变更状态超时")
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// 一旦发出停止请求，即使远程桌面已重连也要完成启动。
func restartService(service *mgr.Service) error {
	if _, err := service.Control(svc.Stop); err != nil {
		return fmt.Errorf("无法停止 PICO 服务 %w", err)
	}
	if err := waitService(service, svc.Stopped); err != nil {
		return err
	}
	if err := service.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("无法启动 PICO 服务 %w", err)
	}
	return waitService(service, svc.Running)
}
