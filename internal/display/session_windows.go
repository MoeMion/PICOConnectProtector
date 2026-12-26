package display

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wtsapi32        = windows.NewLazySystemDLL("wtsapi32.dll")
	querySession    = wtsapi32.NewProc("WTSQuerySessionInformationW")
	lockWorkStation = user32.NewProc("LockWorkStation")
)

func locked() (bool, error) {
	// WTSINFOEXW 的 Level 1 数据按 8 字节对齐，只读取 SessionFlags 以前的字段。
	var info *struct {
		Level, Padding, ID, State, Flags uint32
	}
	var size uint32
	ok, _, err := querySession.Call(0, 0xffffffff, 25, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return false, fmt.Errorf("无法查询会话 %w", err)
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	if info == nil || size < uint32(unsafe.Sizeof(*info)) || info.Level != 1 || info.Flags > 1 {
		return false, errors.New("会话锁定状态未知")
	}
	return info.Flags == 0, nil
}

func lockAndConfirm(emergency <-chan struct{}) error {
	done, err := locked()
	if err != nil || done {
		return err
	}
	// 查询会话期间可能已达到长按时限。
	select {
	case <-emergency:
		return nil
	default:
	}
	if ok, _, e := lockWorkStation.Call(); ok == 0 {
		return fmt.Errorf("请求锁屏失败 %w", e)
	}
	for range 100 {
		time.Sleep(30 * time.Millisecond)
		done, err = locked()
		if err != nil || done {
			return err
		}
	}
	return errors.New("Windows 尚未确认锁屏")
}
