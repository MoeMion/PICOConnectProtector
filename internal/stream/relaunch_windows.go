package stream

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func (c *client) shutdown() error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, c.pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if state, err := windows.WaitForSingleObject(c.handle, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		return errors.Join(errors.New("PICO 客户端已退出"), err)
	}
	return windows.TerminateProcess(h, 0)
}

func (c *client) reopen() error {
	args := []string{"--openAsHidden"}
	for _, key := range []string{"--user-data-dir", "--logs-dir", "--log-file"} {
		if path := option(c.args, key); filepath.IsAbs(path) {
			args = append(args, key+"="+path)
		}
	}
	cmd := exec.Command(c.exe, args...)
	cmd.Dir = filepath.Dir(c.exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法重新启动 PICO 客户端 %w", err)
	}
	return cmd.Process.Release()
}

func (c *client) idle() error {
	path, err := c.logPath()
	if err != nil {
		return err
	}
	if path == "" {
		return errors.New("无法确认 PICO 客户端的串流状态")
	}
	t := tail{matched: true}
	if err := t.open(path); err != nil {
		return err
	}
	defer t.close()
	var s session
	now := time.Now()
	if err := t.read(&s, now); err != nil {
		return err
	}
	s.settle(now)
	if s.active || !s.preparing.IsZero() {
		return errors.New("无法确认 PICO 互联空闲，已保留当前连接")
	}
	return nil
}
