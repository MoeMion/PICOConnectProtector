package display

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

var (
	className, _ = windows.UTF16PtrFromString("PICOConnectProtector.Cover")
	black        = w32.GetStockObject(w32.BLACK_BRUSH)
	stretch      = windows.NewLazySystemDLL("gdi32.dll").NewProc("StretchDIBits")
	// 窗口及其绘制数据只在 Wails 的 Windows 消息线程上访问。
	paintData     = map[w32.HWND]*picture{}
	registerClass = sync.OnceValue(func() bool {
		c := w32.WNDCLASSEX{Instance: w32.GetModuleHandle(""), ClassName: className,
			Background: black, WndProc: windows.NewCallback(maskProc)}
		c.Size = uint32(unsafe.Sizeof(c))
		return w32.RegisterClassEx(&c) != 0
	})
)

func maskProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case w32.WM_PAINT:
		var ps w32.PAINTSTRUCT
		dc := w32.BeginPaint(hwnd, &ps)
		defer w32.EndPaint(hwnd, &ps)
		rect := w32.GetClientRect(hwnd)
		w32.FillRect(dc, rect, black)
		if pic := paintData[hwnd]; pic != nil && pic.frame != nil {
			src := pic.frame
			w, h := src.Bounds().Dx(), src.Bounds().Dy()
			bmi := w32.BITMAPINFOHEADER{BiSize: 40, BiWidth: int32(w), BiHeight: -int32(h), BiPlanes: 1, BiBitCount: 32}
			stretch.Call(dc, 0, 0, uintptr(rect.Right), uintptr(rect.Bottom),
				0, 0, uintptr(w), uintptr(h), uintptr(unsafe.Pointer(&src.Pix[0])), uintptr(unsafe.Pointer(&bmi)), w32.DIB_RGB_COLORS, w32.SRCCOPY)
		}
		return 0
	case w32.WM_CLOSE:
		return 0
	}
	return w32.DefWindowProc(hwnd, msg, wp, lp)
}

type masks map[Bounds]w32.HWND

func newMask(b Bounds) (w32.HWND, error) {
	if !registerClass() {
		return 0, errors.New("无法注册遮罩窗口")
	}
	style := uint(w32.WS_EX_TOOLWINDOW | w32.WS_EX_NOACTIVATE | w32.WS_EX_LAYERED | w32.WS_EX_TRANSPARENT | w32.WS_EX_TOPMOST)
	h := w32.CreateWindowEx(style, className, nil, w32.WS_POPUP, b.X, b.Y, b.Width, b.Height, 0, 0, w32.GetModuleHandle(""), nil)
	if h == 0 {
		return 0, errors.New("无法创建遮罩窗口")
	}
	if !w32.SetLayeredWindowAttributes(h, 0, 255, w32.LWA_ALPHA) || !w32.SetWindowDisplayAffinity(h, w32.WDA_EXCLUDEFROMCAPTURE) {
		w32.DestroyWindow(h)
		return 0, errors.New("Windows 无法将遮罩排除在屏幕采集之外")
	}
	return h, nil
}

func (m masks) sync(wanted map[Bounds]*picture) error {
	var problems []error
	for b, p := range wanted {
		h := m[b]
		created := h == 0 || !w32.IsWindow(h)
		if created {
			delete(paintData, h)
			var err error
			h, err = newMask(b)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			m[b] = h
		}
		changed := created || paintData[h] != p
		paintData[h] = p
		if !w32.SetWindowPos(h, w32.HWND_TOPMOST, b.X, b.Y, b.Width, b.Height, w32.SWP_NOACTIVATE|w32.SWP_SHOWWINDOW) {
			problems = append(problems, fmt.Errorf("无法覆盖 %d × %d 显示器", b.Width, b.Height))
		}
		if changed {
			w32.InvalidateRect(h, nil, false)
			w32.UpdateWindow(h)
		}
	}
	for b, h := range m {
		if _, keep := wanted[b]; keep {
			continue
		}
		if w32.IsWindow(h) && !w32.DestroyWindow(h) {
			problems = append(problems, errors.New("未能撤销遮罩"))
			continue
		}
		delete(m, b)
		delete(paintData, h)
	}
	return errors.Join(problems...)
}
