package display

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"golang.org/x/image/draw"
)

type picture struct {
	frame            *image.RGBA
	preview, problem string
}

type Images struct {
	dir           string
	mu            sync.Mutex
	cache         map[string]*picture
	disabled      []string
	settingsError string
}

func NewImages(executable string) *Images {
	im := &Images{dir: filepath.Join(filepath.Dir(executable), "images"), cache: make(map[string]*picture)}
	data, err := os.ReadFile(filepath.Join(im.dir, "disabled.json"))
	if !errors.Is(err, os.ErrNotExist) && (err != nil || json.Unmarshal(data, &im.disabled) != nil) {
		im.disabled = nil
		im.settingsError = "显示器设置读取失败，已启用全部屏幕"
	}
	return im
}

func (im *Images) SetEnabled(id string, enabled bool) error {
	if _, err := hex.DecodeString(id); err != nil || len(id) != 24 {
		return errors.New("无效的显示器标识")
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(im.disabled), func(item string) bool { return item == id })
	if !enabled {
		next = append(next, id)
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(im.dir, 0755); err != nil {
		return err
	}
	if err := saveFile(filepath.Join(im.dir, "disabled.json"), data); err != nil {
		return err
	}
	im.disabled, im.settingsError = next, ""
	return nil
}

func decode(data []byte) (*picture, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width > 16384 || cfg.Height > 16384 || cfg.Width*cfg.Height > 10000000 {
		return nil, errors.New("图片尺寸过大")
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	frame := image.NewRGBA(src.Bounds())
	draw.Draw(frame, frame.Bounds(), src, image.Point{}, draw.Src)
	thumb := image.NewRGBA(image.Rect(0, 0, 160, 92))
	draw.Draw(thumb, thumb.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), frame, frame.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, thumb); err != nil {
		return nil, err
	}
	// GDI 使用自顶向下的 BGRX 位图，预乘的 RGB 使透明部分显示为黑色。
	for i := 0; i < len(frame.Pix); i += 4 {
		frame.Pix[i], frame.Pix[i+2] = frame.Pix[i+2], frame.Pix[i]
	}
	return &picture{frame: frame, preview: "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())}, nil
}

func (im *Images) get(id string) *picture {
	im.mu.Lock()
	defer im.mu.Unlock()
	if p := im.cache[id]; p != nil {
		return p
	}
	data, err := os.ReadFile(filepath.Join(im.dir, id+".png"))
	p := &picture{}
	if err == nil {
		p, err = decode(data)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		p = &picture{problem: "图片读取失败，已使用纯黑。请重新选图"}
	}
	im.cache[id] = p
	return p
}

func (im *Images) Save(id, encoded string) error {
	if _, err := hex.DecodeString(id); err != nil || len(id) != 24 {
		return errors.New("无效的显示器标识")
	}
	path := filepath.Join(im.dir, id+".png")
	if encoded == "" {
		im.mu.Lock()
		defer im.mu.Unlock()
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		im.cache[id] = &picture{}
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return err
	}
	p, err := decode(data)
	if err != nil {
		return err
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	if err = os.MkdirAll(im.dir, 0755); err != nil {
		return err
	}
	if err := saveFile(path, data); err != nil {
		return err
	}
	im.cache[id] = p
	return nil
}

func saveFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pico-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
