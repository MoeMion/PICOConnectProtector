package display

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

func TestProtectionError(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status Status
		want   bool
	}{
		{"待命异常", Status{State: "error"}, false},
		{"正常串流", Status{Streaming: true, State: "protected"}, false},
		{"暂停保护", Status{Streaming: true, Paused: true, State: "error"}, false},
		{"远程桌面切换", Status{Streaming: true, State: "error", remoteDisplayError: true}, false},
		{"串流保护异常", Status{Streaming: true, State: "error"}, true},
	} {
		if got := tc.status.ProtectionError(); got != tc.want {
			t.Errorf("%s 的保护告警为 %t，期望 %t", tc.name, got, tc.want)
		}
	}
}

func TestInspect(t *testing.T) {
	if unsafe.Sizeof(path{}) != 72 || unsafe.Sizeof(mode{}) != 64 || unsafe.Sizeof(targetName{}) != 420 || unsafe.Sizeof(adapterName{}) != 276 {
		t.Fatal("Win32 数据结构大小异常")
	}
	s, err := Inspect()
	if err != nil {
		t.Fatal(err)
	}
	t.Log("PICO", s.PICO)
	for _, m := range s.Monitors {
		t.Log(m.Name, m.Bounds)
	}
	if _, err := locked(); err != nil {
		t.Fatal(err)
	}
	if classify(`\\?\SWD#PICOVirtualDisplayDriver#PICOVirtualDisplayDriver#`, "", "PICODisplay", 5) != pico ||
		classify(`\\?\PCI#VEN_10DE#`, "", "PICODisplay", 5) != physical ||
		classify(`\\?\ROOT#DISPLAY#0001#`, "", "MuMu", 5) != otherVirtual {
		t.Fatal("设备识别错误")
	}
}

func timerWindow(t *testing.T) uintptr {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	hwnd := w32.CreateWindowEx(0, w32.MustStringToUTF16Ptr("STATIC"), nil, 0, 0, 0, 0, 0, w32.HWND_MESSAGE, 0, w32.GetModuleHandle(""), nil)
	if hwnd == 0 {
		t.Fatal("无法创建计时测试窗口")
	}
	t.Cleanup(func() { w32.DestroyWindow(hwnd) })
	return hwnd
}

func TestCtrlHold(t *testing.T) {
	hwnd := timerWindow(t)
	k := NewRescueKeys(filepath.Join(t.TempDir(), "工具.exe"))
	k.target, k.events = hwnd, make(chan struct{}, 1)
	defer k.reset()
	send := func(flags uint16) { k.key(rawKeyboard{VK: 0x11, Flags: flags}) }
	send(0)
	send(0)
	if k.timer != 0 {
		t.Fatal("单键启动了计时器")
	}
	send(extendedKey)
	first := k.timer
	send(keyUp)
	if first == 0 || k.timer != 0 {
		t.Fatal("松开左 Ctrl 未取消计时")
	}
	send(0)
	send(extendedKey | keyUp)
	if k.timer != 0 {
		t.Fatal("松开右 Ctrl 未取消计时")
	}
	send(extendedKey)
	second := k.timer
	k.Handle(hwnd, w32.WM_TIMER, first, 0)
	send(extendedKey)
	k.key(rawKeyboard{VK: 0x41})
	if second == 0 || first == second || k.timer != second || len(k.events) != 0 {
		t.Fatal("重复按键或过期消息影响计时")
	}
	var msg w32.MSG
	time.Sleep(2800 * time.Millisecond)
	if w32.PeekMessage(&msg, hwnd, w32.WM_TIMER, w32.WM_TIMER, w32.PM_REMOVE) {
		t.Fatal("急救提前触发")
	}
	time.Sleep(350 * time.Millisecond)
	if !w32.PeekMessage(&msg, hwnd, w32.WM_TIMER, w32.WM_TIMER, w32.PM_REMOVE) {
		t.Fatal("未收到 Windows 计时消息")
	}
	k.Handle(hwnd, msg.Message, msg.WParam, msg.LParam)
	if k.timer != 0 || len(k.events) != 1 {
		t.Fatal("长按未触发急救")
	}
	<-k.events
	k.Handle(hwnd, msg.Message, msg.WParam, msg.LParam)
	send(0)
	if k.timer != 0 || len(k.events) != 0 {
		t.Fatal("同一次长按重复触发急救")
	}
	k.reset()
	for _, message := range []uint32{wmInputDeviceChange, wmSessionChange, w32.WM_POWERBROADCAST, w32.WM_DESTROY} {
		k.key(rawKeyboard{VK: 0xa3})
		k.key(rawKeyboard{VK: 0xa2})
		if k.timer == 0 {
			t.Fatal("双 Ctrl 未启动计时")
		}
		wp := uintptr(2)
		if message == w32.WM_POWERBROADCAST {
			wp = w32.PBT_APMSUSPEND
		}
		k.Handle(hwnd, message, wp, 0)
		if k.timer != 0 || k.down != 0 {
			t.Fatalf("消息 %#x 未取消计时", message)
		}
	}
}

func TestCustomRescue(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "工具.exe")
	k := NewRescueKeys(exe)
	k.target, k.events = timerWindow(t), make(chan struct{}, 1)
	defer k.reset()
	k.key(rawKeyboard{VK: 0xa2})
	k.key(rawKeyboard{VK: 0xa3})
	old := k.timer
	if old == 0 {
		t.Fatal("默认按键未启动计时")
	}
	for _, invalid := range [][2]uint16{{'A', 'A'}, {0x70, 'A'}, {0, 0x20}, {0x11, 0xa2}} {
		if k.Save(invalid[0], invalid[1]) == nil || k.timer != old || k.pair != defaultKeys {
			t.Fatal("无效组合影响了当前按键", invalid)
		}
	}
	if err := k.Save(0xa1, 'J'); err != nil {
		t.Fatal(err)
	}
	k.Handle(k.target, w32.WM_TIMER, old, 0)
	if k.down != 0 || k.timer != 0 || len(k.events) != 0 {
		t.Fatal("更改按键时旧计时未取消")
	}
	reloaded := NewRescueKeys(exe)
	if reloaded.pair != [2]uint16{0xa1, 'J'} || reloaded.problem != "" {
		t.Fatal("重启后未使用已保存的按键")
	}
	k.key(rawKeyboard{VK: 0x11})
	k.key(rawKeyboard{VK: 0x11, Flags: extendedKey})
	k.key(rawKeyboard{VK: 'J'})
	k.key(rawKeyboard{VK: 0x10, MakeCode: 0x2a})
	if k.timer != 0 {
		t.Fatal("旧按键或错误方向的 Shift 启动计时")
	}
	k.key(rawKeyboard{VK: 0x10, MakeCode: 0x36})
	if k.timer == 0 {
		t.Fatal("右 Shift 和 J 未启动计时")
	}
	k.key(rawKeyboard{VK: 'J', Flags: keyUp})
	if k.timer != 0 {
		t.Fatal("松开字母键后未停止计时")
	}
	k.key(rawKeyboard{VK: 'J'})
	time.Sleep(3150 * time.Millisecond)
	var msg w32.MSG
	if !w32.PeekMessage(&msg, k.target, w32.WM_TIMER, w32.WM_TIMER, w32.PM_REMOVE) {
		t.Fatal("自定义组合未收到计时消息")
	}
	k.Handle(k.target, msg.Message, msg.WParam, msg.LParam)
	if len(k.events) != 1 {
		t.Fatal("自定义组合未触发急救")
	}
	if err := k.Save(0xa5, '9'); err != nil {
		t.Fatal(err)
	}
	k.key(rawKeyboard{VK: 0x12})
	k.key(rawKeyboard{VK: '9'})
	if k.timer != 0 {
		t.Fatal("左 Alt 被识别为右 Alt")
	}
	k.key(rawKeyboard{VK: 0x12, Flags: extendedKey})
	if k.timer == 0 {
		t.Fatal("右 Alt 未启动计时")
	}
	if err := k.Save(defaultKeys[0], defaultKeys[1]); err != nil {
		t.Fatal(err)
	}
	if NewRescueKeys(exe).pair != defaultKeys {
		t.Fatal("未恢复默认键")
	}
}

func TestRescueFileErrors(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "工具.exe")
	k := NewRescueKeys(exe)
	for _, data := range []string{"broken", "[65]", "[65,65]", "[65,66,67]", "[112,65]"} {
		if err := os.WriteFile(k.path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got := NewRescueKeys(exe)
		if got.pair != defaultKeys || got.problem == "" {
			t.Fatal("未提示无效设置", data)
		}
	}
	if err := os.Remove(k.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(k.path, 0700); err != nil {
		t.Fatal(err)
	}
	if k.Save('A', 'B') == nil || k.pair != defaultKeys {
		t.Fatal("保存失败后当前组合被改变")
	}
}

func TestEmergency(t *testing.T) {
	g := Guard{engaged: true, images: NewImages(filepath.Join(t.TempDir(), "工具.exe"))}
	if err := g.SetProtection(false); err != nil {
		t.Fatal(err)
	}
	s := Status{Streaming: true}
	if err := g.Update(&s); err != nil || s.State != "paused" || g.engaged {
		t.Fatal("急救后重复进入保护")
	}
	s.PICO = []Bounds{{Width: 1920, Height: 1080}}
	if err := g.Update(&s); err != nil || s.State != "paused" {
		t.Fatal("串流期间更改虚拟屏不应重新启用保护")
	}
	if err := g.SetProtection(true); err != nil || g.paused {
		t.Fatal("急救后手动开启保护失败", err)
	}
	if err := g.SetProtection(false); err != nil || !g.paused {
		t.Fatal("手动关闭保护失败", err)
	}
	s.Streaming = false
	if err := g.leave(); err != nil {
		t.Fatal(err)
	}
	if err := g.Update(&s); err != nil || s.State != "waiting" || g.paused {
		t.Fatal("断开后未重新待命")
	}
}

func TestMonitorSelection(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "工具.exe")
	a := Monitor{ID: "123456789012345678901234", Bounds: Bounds{Width: 100, Height: 50}}
	b := Monitor{ID: "abcdefabcdefabcdefabcdef", Bounds: Bounds{X: 100, Width: 100, Height: 50}}
	s := Status{Streaming: true, Monitors: []Monitor{a, b}}
	im := NewImages(exe)
	if targets, shared := im.targets(&s); shared || len(targets) != 2 {
		t.Fatal("默认保护全部屏幕")
	}
	if err := im.SetEnabled(a.ID, false); err != nil {
		t.Fatal(err)
	}
	im = NewImages(exe)
	targets, _ := im.targets(&s)
	if _, ok := targets[b.Bounds]; !ok || len(targets) != 1 || s.Monitors[0].Enabled {
		t.Fatal("重启后未保留单屏选择")
	}
	s.PICO = []Bounds{b.Bounds}
	if targets, shared := im.targets(&s); !shared || len(targets) != 0 {
		t.Fatal("不应遮住与 PICO 共用的画面")
	}
	s.PICO = nil
	if err := im.SetEnabled(b.ID, false); err != nil {
		t.Fatal(err)
	}
	g := Guard{images: im, engaged: true}
	if err := g.Update(&s); err != nil || s.State != "inactive" || g.engaged {
		t.Fatal("关闭最后一块屏幕后仍在保护", err)
	}
	if err := im.SetEnabled(a.ID, true); err != nil {
		t.Fatal(err)
	}
	s.Monitors[1].Bounds = a.Bounds
	targets, _ = NewImages(exe).targets(&s)
	if len(targets) != 1 || !s.Monitors[1].Shared || !s.Monitors[1].Enabled {
		t.Fatal("物理复制屏未共用保护设置")
	}
	if err := im.SetEnabled("", true); err == nil {
		t.Fatal("错误标识不应被保存")
	}
}

func TestDesktopWallpaper(t *testing.T) {
	if os.Getenv("PICO_TEST_WALLPAPER") != "1" {
		t.Skip("需要已设置图片壁纸的 Windows 桌面")
	}
	paths, _, err := query()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		_, device, _, err := identify(p)
		if err != nil {
			t.Fatal(err)
		}
		file, err := (Monitor{DevicePath: device}).WallpaperPath()
		if err != nil {
			t.Error(err)
			continue
		}
		info, err := os.Stat(file)
		if err != nil || info.Size() == 0 {
			t.Fatal("无法读取壁纸文件")
		}
		t.Log("已读取桌面壁纸", info.Size(), "字节")
	}
}

func sampleImage(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := range 4 {
		src.SetRGBA(i%2, i/2, c)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, src); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPortableImages(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "工具.exe")
	a, b := "123456789012345678901234", "abcdefabcdefabcdefabcdef"
	images := NewImages(exe)
	for id, c := range map[string]color.RGBA{a: {255, 0, 0, 255}, b: {0, 0, 255, 255}} {
		if err := images.Save(id, base64.StdEncoding.EncodeToString(sampleImage(t, c))); err != nil {
			t.Fatal(err)
		}
	}
	if err := images.Save(a, "YmFk"); err == nil {
		t.Fatal("损坏的图片被接受")
	}
	reopened := NewImages(exe)
	if reopened.get(a).preview == reopened.get(b).preview || reopened.get(a).frame.Pix[2] != 255 || reopened.get(b).frame.Pix[0] != 255 {
		t.Fatal("重启后图片错配")
	}
	encoded := strings.TrimPrefix(reopened.get(a).preview, "data:image/png;base64,")
	thumb, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []int{0, thumb.Bounds().Dx() - 1} {
		for _, y := range []int{0, thumb.Bounds().Dy() - 1} {
			if red, _, _, _ := thumb.At(x, y).RGBA(); red != 0xffff {
				t.Errorf("缩略图未铺满 (%d, %d)", x, y)
			}
		}
	}
	if err := reopened.Save(a, ""); err != nil {
		t.Fatal(err)
	}
	check := NewImages(exe)
	if check.get(a).frame != nil || check.get(b).preview == "" {
		t.Fatal("单屏重置异常")
	}
	if err := os.WriteFile(filepath.Join(check.dir, a+".png"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if p := NewImages(exe).get(a); p.frame != nil || p.problem == "" {
		t.Fatal("损坏文件应显示纯黑并提示")
	}
}

func TestNativeMask(t *testing.T) {
	if os.Getenv("PICO_TEST_UI") != "1" {
		t.Skip("需要交互式桌面")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	m := make(masks)
	defer m.sync(nil)
	// 四角各占一个像素，裁剪或留黑都会丢失标记。
	src := image.NewRGBA(image.Rect(0, 0, 8, 8))
	src.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	src.SetRGBA(7, 0, color.RGBA{0, 255, 0, 255})
	src.SetRGBA(0, 7, color.RGBA{0, 0, 255, 255})
	src.SetRGBA(7, 7, color.RGBA{255, 255, 0, 255})
	src.SetRGBA(4, 4, color.RGBA{255, 255, 255, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	p, err := decode(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	a, b := Bounds{-128, 20, 64, 32}, Bounds{20, 20, 64, 32}
	if err := m.sync(map[Bounds]*picture{a: nil, b: nil}); err != nil {
		t.Fatal(err)
	}
	if err := m.sync(map[Bounds]*picture{a: p, b: {}}); err != nil {
		t.Fatal(err)
	}
	getAffinity := user32.NewProc("GetWindowDisplayAffinity")
	getPixel := windows.NewLazySystemDLL("gdi32.dll").NewProc("GetPixel")
	for rect, h := range m {
		var affinity uint32
		if ok, _, err := getAffinity.Call(h, uintptr(unsafe.Pointer(&affinity))); ok == 0 || affinity != 17 {
			t.Fatalf("排除采集失败 %x %v", affinity, err)
		}
		r := w32.GetWindowRect(h)
		dc := w32.GetDC(h)
		var colors [5]uintptr
		if rect == a {
			colors = [5]uintptr{0x0000ff, 0x00ff00, 0xff0000, 0x00ffff, 0xffffff}
		}
		right, bottom := rect.Width-1, rect.Height-1
		for i, point := range []image.Point{{0, 0}, {right, 0}, {0, bottom}, {right, bottom}, {rect.Width / 2, rect.Height / 2}} {
			pixel, _, _ := getPixel.Call(dc, uintptr(point.X), uintptr(point.Y))
			if pixel != colors[i] {
				t.Errorf("遮罩 %v 在 %v 处颜色为 %#x，期望 %#x", rect, point, pixel, colors[i])
			}
		}
		w32.ReleaseDC(h, dc)
		if int(r.Left) != rect.X || int(r.Top) != rect.Y || int(r.Right-r.Left) != rect.Width || int(r.Bottom-r.Top) != rect.Height {
			t.Error("遮罩尺寸异常")
		}
	}
	if err := m.sync(nil); err != nil || len(m) != 0 || len(paintData) != 0 {
		t.Fatal("未释放遮罩", err)
	}
}
