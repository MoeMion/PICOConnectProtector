package stream

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fsnotify/fsnotify"
	"golang.org/x/sys/windows"
)

type State struct {
	Active    bool
	Preparing bool
	Problem   string
}

type tail struct {
	file      *os.File
	offset    int64
	partial   []byte
	matched   bool
	formatted bool
	since     time.Time
}

func (t *tail) close() {
	if t.file != nil {
		t.file.Close()
		*t = tail{}
	}
}

func (t *tail) open(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	// 允许 PICO 在本程序读取期间重命名、替换和清理文件。
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	t.file = os.NewFile(uintptr(h), path)
	return nil
}

func (t *tail) read(s *session, now time.Time) error {
	if t.file == nil {
		return nil
	}
	info, err := t.file.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	if size == t.offset {
		return nil
	}
	const limit = 128 << 10
	if size < t.offset || t.offset == 0 {
		t.offset = max(0, size-limit)
		t.partial = nil
	}
	for t.offset < size {
		data := make([]byte, int64(len(t.partial))+min(size-t.offset, limit))
		copy(data, t.partial)
		n, err := t.file.ReadAt(data[len(t.partial):], t.offset)
		if err != nil && err != io.EOF {
			return err
		}
		t.offset += int64(n)
		data = data[:len(t.partial)+n]
		for {
			line, rest, ok := bytes.Cut(data, []byte{'\n'})
			if !ok {
				t.partial = bytes.Clone(data)
				break
			}
			if !t.matched {
				t.matched = clientLine(line, t.since)
				t.formatted = t.formatted || bytes.Contains(line, []byte("] [info]  "))
			}
			if t.matched {
				s.consume(line, now)
			}
			data = rest
		}
		if err == io.EOF {
			break
		}
	}
	return nil
}

func Watch(stop <-chan struct{}, out chan<- State) {
	var failed bool
	for {
		c, err := waitClient(stop, func() {
			if failed {
				select {
				case out <- State{}:
				case <-stop:
				}
				failed = false
			}
		})
		if err != nil {
			failed = true
			select {
			case out <- State{Problem: fmt.Sprintf("无法识别 PICO 互联，正在重试。%v", err)}:
			case <-stop:
				return
			}
			select {
			case <-time.After(5 * time.Second):
				continue
			case <-stop:
				return
			}
		}
		if c == nil {
			return
		}
		c.watch(stop, out)
		windows.CloseHandle(c.handle)
		select {
		case <-stop:
			return
		default:
		}
	}
}

func (c *client) watch(stop <-chan struct{}, out chan<- State) {
	var s session
	var previous State
	var ended time.Time
	send := func(state State) {
		if state != previous {
			select {
			case out <- state:
				previous = state
			case <-stop:
			}
		}
	}
	publish := func(problem string) {
		// 同一批记录可能同时包含断开和重连，必须先结束上一轮保护或急救暂停。
		if (previous.Active || previous.Preparing) && (s.active || !s.preparing.IsZero()) && s.ended.After(ended) {
			send(State{})
		}
		ended = s.ended
		send(State{Active: s.active, Preparing: !s.preparing.IsZero(), Problem: problem})
	}
	retry := 500 * time.Millisecond
	for {
		path, err := c.logPath()
		if err == nil && path != "" {
			err = c.follow(path, &s, stop, func(problem string) {
				retry = 500 * time.Millisecond
				publish(problem)
			})
			if err == nil {
				send(State{})
				return
			}
		}
		if err != nil && !errors.Is(err, errRotated) && !errors.Is(err, os.ErrNotExist) {
			publish(fmt.Sprintf("无法检测 PICO 串流，正在重试。%v", err))
		} else if retry >= 4*time.Second {
			publish("未找到当前 PICO 客户端的桌面串流日志，正在重新检测")
		}
		select {
		case <-stop:
			return
		case <-time.After(retry):
			retry = min(2*retry, 15*time.Second)
		}
		if status, err := windows.WaitForSingleObject(c.handle, 0); err == nil && status == windows.WAIT_OBJECT_0 {
			send(State{})
			return
		}
	}
}

var errRotated = errors.New("正在切换串流日志")

func (c *client) follow(path string, s *session, stop <-chan struct{}, publish func(string)) error {
	dir := filepath.Dir(path)
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer watcher.Close()
	if err := watcher.Add(dir); err != nil {
		return err
	}
	var t tail
	defer t.close()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	if err := t.open(path); err != nil {
		return err
	}
	t.matched = true
	// 新文件可能已经创建但尚无正文。保留共享句柄，等实际写入后再确认来源。
	var pending []*tail
	defer func() {
		for _, p := range pending {
			p.close()
		}
	}()
	add := func(name string) {
		for _, p := range pending {
			if p.file.Name() == name {
				return
			}
		}
		p := &tail{since: c.since}
		// 同目录可能还有其他组件独占的文件，不能因此中断当前日志。
		if err := p.open(name); err != nil {
			return
		}
		pending = append(pending, p)
	}
	if filepath.Clean(option(c.args, "--log-file")) != path {
		files, err := logFiles(dir, 0)
		if err != nil {
			return err
		}
		for i, f := range files {
			if f.path == path {
				for j := i - 1; j >= 0; j-- {
					add(files[j].path)
				}
				break
			}
		}
	}
	var removed time.Time
	for {
		now := time.Now()
		status, err := windows.WaitForSingleObject(c.handle, 0)
		if err != nil {
			return err
		}
		if status == windows.WAIT_OBJECT_0 {
			return nil
		}
		if err := t.read(s, now); err != nil {
			return err
		}
		for i, p := range pending {
			if err := p.read(s, now); err != nil {
				p.close()
				continue
			}
			if p.matched {
				t.close()
				t = *p
				*p = tail{}
				path = t.file.Name()
				removed = time.Time{}
				for _, old := range pending[:i] {
					old.close()
				}
			} else if !p.formatted && (p.offset >= 8192 || p.offset > int64(len(p.partial))) {
				p.close()
			}
		}
		pending = slices.DeleteFunc(pending, func(p *tail) bool { return p.file == nil })
		s.settle(now)
		if s.active && now.Sub(s.last) >= 10*time.Second {
			publish("串流统计已中断，保留当前保护状态。需要恢复时请同时按住急救组合键 3 秒")
		} else {
			publish("")
		}
		if !removed.IsZero() && now.Sub(removed) > 2*time.Second {
			return errRotated
		}
		// 写入句柄未关闭时，Windows 可能不通知追加操作。
	wait:
		for {
			select {
			case <-stop:
				return nil
			case err, ok := <-watcher.Errors:
				if !ok {
					return errors.New("PICO 日志目录监听已中断")
				}
				return err
			case e, ok := <-watcher.Events:
				if !ok || e.Name == dir {
					if err := t.read(s, time.Now()); err != nil {
						return err
					}
					publish("")
					return errRotated
				}
				if e.Has(fsnotify.Remove | fsnotify.Rename) {
					if e.Name == path {
						removed = time.Now()
					}
					pending = slices.DeleteFunc(pending, func(p *tail) bool {
						if p.file.Name() == e.Name {
							p.close()
							return true
						}
						return false
					})
				}
				if e.Has(fsnotify.Create) && candidate(e.Name) {
					add(e.Name)
				}
			case <-tick.C:
				break wait
			}
		}
	}
}
