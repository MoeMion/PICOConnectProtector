package stream

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

func TestWakeBeforeCapture(t *testing.T) {
	now := time.Date(2026, 12, 28, 23, 47, 57, 828000000, time.Local)
	line := func(offset time.Duration, event string) []byte {
		return []byte(now.Add(offset).Format("[Jan-02-2006 15:04:05.000] [info]  ") + event)
	}
	empty := detect + `"{\"display_infos\":[]}"`
	startRequest := request + `{"streaming_params":[{"display_id":"1"}]}`
	var s session
	for _, event := range []string{
		"receive json event, type: StartDisplayDetectRequest, content: {}",
		detect + `"{\"display_infos\":[{}]}"`,
		detect + `"{\"display_infos\":null}"`,
		detect + `"{}"`, detect + `"bad`, request + `{"streaming_params":[]}`,
	} {
		s.consume(line(0, event), now)
		if s.active || !s.preparing.IsZero() {
			t.Fatal("无效事件触发了唤醒", event)
		}
	}
	s.consume(line(-6*time.Second, empty), now)
	if !s.preparing.IsZero() {
		t.Fatal("旧响应触发唤醒")
	}
	if !clientLine(line(0, empty), now) || !clientLine(line(0, startRequest), now) {
		t.Fatal("无法识别轮换后的唤醒日志")
	}
	s.consume(line(0, empty), now)
	if s.preparing.IsZero() || s.active {
		t.Fatal("空列表应仅请求唤醒")
	}
	pending := s
	pending.consume(line(time.Millisecond, "hmd disconnect callback, result_code: 0"), now)
	if pending.active || !pending.preparing.IsZero() {
		t.Fatal("断开后仍在准备")
	}
	s.settle(now.Add(5 * time.Second))
	if s.active || !s.preparing.IsZero() {
		t.Fatal("未采集时准备状态没有结束")
	}
	s.consume(line(6*time.Second, startRequest), now.Add(6*time.Second))
	if s.active || s.preparing.IsZero() {
		t.Fatal("未在采集请求时提前唤醒")
	}
	s.consume(line(6*time.Second, start+"[1]"), now.Add(6*time.Second))
	if !s.active || !s.preparing.IsZero() {
		t.Fatal("采集确认后未切换到串流")
	}
}

func TestCaptureChanges(t *testing.T) {
	var s session
	now := time.Date(2025, 1, 15, 10, 11, 32, 600000000, time.Local)
	s.consume([]byte("[Jan-15-2025 10:11:32.079] [info]  streaming capture list after stopping, [101,102]"), now)
	s.consume([]byte("[Jan-15-2025 10:11:32.557] [info]  streaming capture list after stopping, [102]"), now)
	if !s.active || !s.empty.IsZero() {
		t.Fatal("单路停止影响了其他串流")
	}
	empty := []byte("[Jan-15-2025 10:11:32.593] [info]  streaming capture list after stopping, []")
	s.consume(empty, now)
	s.settle(now.Add(time.Second))
	if !s.active {
		t.Fatal("切屏期间提前停止")
	}
	waiting := s
	waiting.settle(now.Add(2 * time.Second))
	if waiting.active {
		t.Fatal("最后一路停止后未结束串流")
	}
	s.consume([]byte("[Jan-15-2025 10:11:33.399] [info]  streaming capture list after starting, [102]"), now.Add(time.Second))
	s.settle(now.Add(3 * time.Second))
	if !s.active {
		t.Fatal("更换目标后串流中断")
	}
	disconnected := s
	disconnected.consume([]byte("[Jan-15-2025 10:15:01.677] [info]  hmd disconnect callback, result_code: 0,"), now.Add(209*time.Second))
	s.consume([]byte("[Jan-15-2025 10:15:01.658] [info]  stop capture all, current streaming displays: [101]"), now.Add(209*time.Second))
	if s.active || disconnected.active {
		t.Fatal("未及时识别停止或断开")
	}
	s.consume([]byte("[Jan-15-2025 10:15:01.785] [info]  receive json event, type: UpdateDesktopStreamingStatisticsEvent, content: {\"content_type\":\"kStreamingContentDesktop\",\"video_stream_stats\":[{}]}"), now.Add(210*time.Second))
	if s.active {
		t.Fatal("断开后的延迟统计触发了保护")
	}
	s.consume([]byte("[Jan-15-2025 10:15:02.000] [info]  streaming capture list after starting, [102]"), now.Add(210*time.Second))
	s.consume([]byte("[Jan-15-2025 10:15:01.677] [info]  hmd disconnect callback, result_code: 0,"), now.Add(210*time.Second))
	if !s.active || s.ended.IsZero() {
		t.Fatal("重新读取旧断开事件影响了新串流")
	}
}

func TestAppendAndTruncate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var r tail
	if err := r.open(path); err != nil {
		t.Fatal(err)
	}
	defer r.close()
	now := time.Date(2025, 1, 15, 10, 11, 34, 0, time.Local)
	var s session
	appendLine := func(data string) {
		t.Helper()
		if _, err := f.WriteString(data); err != nil {
			t.Fatal(err)
		}
		if err := r.read(&s, now); err != nil {
			t.Fatal(err)
		}
	}
	appendLine("[Jan-15-2025 09:55:09.318] [info]  streaming capture list after starting, [101]\r\n")
	prefix := "[Jan-15-2025 10:11:33.528] [info]  receive json event, type: UpdateDesktopStreamingStatisticsEvent, content: "
	appendLine(prefix + "{\"content_type\":\"kStreamingContentDesktop\",\"video_stream_stats\":[]}\r\n")
	appendLine(prefix + "{\"content_type\":\"kStreamingContentDesktop\",")
	if s.active {
		t.Fatal("旧串流、空统计或半行触发了保护")
	}
	appendLine("\"video_stream_stats\":[{}]}\r\n")
	if !s.active {
		t.Fatal("无法识别持续写入的桌面统计")
	}
	if err := f.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2025, 1, 15, 10, 15, 2, 0, time.Local)
	appendLine("[Jan-15-2025 10:15:01.658] [info]  stop capture all, current streaming displays: [101]\r\n")
	if s.active {
		t.Fatal("截断后未处理新事件")
	}
}

func TestRotationAndReconnect(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "测试 目录", "新位置")
	c := client{handle: windows.CurrentProcess(), pid: windows.GetCurrentProcessId(), args: []string{"--user-data-dir=" + root}}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	line := func(at time.Time, msg string) string {
		return at.Format("[Jan-02-2006 15:04:05.000] [info]  ") + msg + "\r\n"
	}
	started := "streaming capture list after starting, [101]"
	ended := "stop capture all, current streaming displays: [101]"
	now := time.Now()
	c.since = now.Add(-2 * time.Second)
	if err := os.WriteFile(filepath.Join(root, "旧目录.log"), []byte(line(now.Add(-time.Hour), started)), 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := c.logPath(); err != nil || p != "" {
		t.Fatal("错误识别上次运行遗留的日志", p, err)
	}
	path := filepath.Join(dir, "display capture 8.log")
	if err := os.WriteFile(path, []byte(line(now.Add(-time.Second), started)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sdk.log"), []byte("[2025-01-15 09:30:00.000] [PSS] [debug]"), 0600); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(dir, "刚创建的文件.jsonl")
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(next, nil, 0600); err != nil {
		t.Fatal(err)
	}
	locked, err := windows.UTF16PtrFromString(filepath.Join(dir, "其他组件.log"))
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(locked, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	done, closed := make(chan struct{}), make(chan struct{})
	updates := make(chan State)
	go func() {
		defer close(closed)
		c.watch(done, updates)
	}()
	defer func() { close(done); <-closed }()
	expect := func(active bool) {
		t.Helper()
		select {
		case got := <-updates:
			if got.Active != active || got.Problem != "" {
				t.Fatalf("期望串流状态 %t，收到 %+v", active, got)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("未收到串流状态 %t", active)
		}
	}
	expect(true)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line(now.Add(-500*time.Millisecond), ended) + line(now, started)); err != nil {
		t.Fatal(err)
	}
	expect(false)
	expect(true)
	write := func(name, event string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(line(time.Now(), event)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(next, ended)
	expect(false)
	current := filepath.Join(dir, "renamed.TXT")
	write(current, started)
	expect(true)
	header := strings.Repeat(line(time.Now(), "checking for updates"), 200)
	next = filepath.Join(dir, "new.log")
	if err := os.WriteFile(next, []byte(header), 0600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(750 * time.Millisecond)
	if err := os.WriteFile(next, []byte(header+line(time.Now(), ended)), 0600); err != nil {
		t.Fatal(err)
	}
	expect(false)
	write(filepath.Join(dir, "replacement.log"), started)
	expect(true)
	current = filepath.Join(dir, "replacement.log")
	// 旧文件写入最后一条事件后立即改名，原位建立同名空文件。
	last, err := os.OpenFile(current, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = last.WriteString(line(time.Now(), ended))
	last.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(current, current+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(current, nil, 0600); err != nil {
		t.Fatal(err)
	}
	expect(false)
	write(current, started)
	expect(true)
}

func TestReusedLog(t *testing.T) {
	now := time.Now().Truncate(time.Millisecond)
	c := client{since: now}
	old := now.Add(-time.Hour).Format("[Jan-02-2006 15:04:05.000] [info]  ")
	current := now.Format("[Jan-02-2006 15:04:05.000] [info]  ")
	path := filepath.Join(t.TempDir(), "reused.log")
	head := old + "connect sdk is initialized\n" + strings.Repeat(old+"network changed\n", 200)
	tail := strings.Repeat(current+"network changed\n", 200)
	for _, stamp := range []string{old, current} {
		if err := os.WriteFile(path, []byte(head+stamp+"connect sdk is initialized\n"+tail), 0600); err != nil {
			t.Fatal(err)
		}
		if ok, err := c.isClientLog(path); err != nil || ok != (stamp == current) {
			t.Fatal("续写日志识别错误", ok, err)
		}
	}
}

func TestLocationHints(t *testing.T) {
	path := "D:\\新目录, test\\任意名称.exe"
	for _, icon := range []string{path, "\"" + path + "\",-1", path + ",0"} {
		if got := iconPath(icon); got != path {
			t.Fatalf("未识别注册表路径 %q", got)
		}
	}
	if iconPath("other.dll,1") != "" {
		t.Fatal("错误地把图标库当成程序")
	}
	root := t.TempDir()
	c := client{args: []string{"--user-data-dir", root}}
	if dir, err := c.logPath(); err != nil || dir != "" {
		t.Fatal("空目录应等待日志出现", dir, err)
	}
	explicit := filepath.Join(root, "日志.custom")
	for _, name := range []string{explicit, filepath.Join(root, "other.log")} {
		if err := os.WriteFile(name, []byte("[Jan-15-2025 10:15:02.000] [info]  streaming capture list after starting, [102]"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c.args = append(c.args, "--log-file", explicit)
	if got, err := c.logPath(); err != nil || got != explicit {
		t.Fatal("未优先使用指定日志", got, err)
	}
}

func TestLiveDiscovery(t *testing.T) {
	if os.Getenv("PICO_TEST_DISCOVERY") != "1" {
		t.Skip("需要运行中的客户端")
	}
	began := time.Now()
	paths := installed()
	var own uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	main, err := waitClient(ctx.Done(), nil)
	if err != nil || main == nil {
		t.Fatal("启动时未识别正在运行的客户端", err)
	}
	defer windows.CloseHandle(main.handle)
	if !hasClientWindow(main.pid) {
		t.Fatal("客户端没有符合启动监听条件的窗口")
	}
	began = time.Now()
	for _, hints := range [][]string{paths, nil} {
		c, err := findClient(own, hints)
		if err != nil || c == nil {
			t.Fatalf("未识别主进程 %v", err)
		}
		defer windows.CloseHandle(c.handle)
		data, err := c.dataDir()
		if err != nil || data == "" {
			t.Fatal("未识别数据目录", err)
		}
		path, err := c.logPath()
		if err != nil || path == "" {
			t.Fatal("未识别日志文件", err)
		}
		t.Logf("安装线索 %d 个，进程 %d，文件 %s，耗时 %s", len(hints), c.pid, filepath.Base(path), time.Since(began))
		if c.pid != main.pid {
			t.Fatal("不同探测方式返回了不同的主进程")
		}
		began = time.Now()
	}
}

func hasClientWindow(pid uint32) bool {
	found := false
	w32.EnumWindows(windows.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		if electronWindow(hwnd) == pid {
			found = true
			return 0
		}
		return 1
	}), 0)
	return found
}

func TestLiveDesktopStream(t *testing.T) {
	if os.Getenv("PICO_TEST_STREAM") != "1" {
		t.Skip("需要正在串流的 PICO 互联客户端")
	}
	c, err := waitClient(t.Context().Done(), nil)
	if err != nil || c == nil {
		t.Fatal("未找到 PICO", err)
	}
	defer windows.CloseHandle(c.handle)
	path, err := c.logPath()
	if err != nil {
		t.Fatal(err)
	}
	var r tail
	if err := r.open(path); err != nil {
		t.Fatal(err)
	}
	defer r.close()
	var s session
	if err := r.read(&s, time.Now()); err != nil {
		t.Fatal(err)
	}
	initial, stamp := r.offset, s.last
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	counter := kernel.NewProc("QueryPerformanceCounter")
	var freq int64
	kernel.NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&freq)))
	var total int64
	for range 10 {
		time.Sleep(500 * time.Millisecond)
		var before, after int64
		counter.Call(uintptr(unsafe.Pointer(&before)))
		if err := r.read(&s, time.Now()); err != nil {
			t.Fatal(err)
		}
		counter.Call(uintptr(unsafe.Pointer(&after)))
		total += after - before
	}
	t.Log("5 秒内新增字节", r.offset-initial, "平均检查和解析用时", time.Duration(total*1e9/freq/10))
	if !s.active || !s.last.After(stamp) {
		t.Fatal("未检测到桌面串流更新")
	}
	stop := make(chan struct{})
	defer close(stop)
	updates := make(chan State)
	go Watch(stop, updates)
	select {
	case state := <-updates:
		if !state.Active || state.Problem != "" {
			t.Fatal(state)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("未收到串流状态")
	}
}
