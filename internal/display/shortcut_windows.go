package display

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

type KeyOption struct {
	Code uint16
	Name string
}

type RescueSettings struct {
	Keys, Default [2]uint16
	Options       []KeyOption
	Problem       string
}

var defaultKeys = [2]uint16{0xa2, 0xa3}

var rescueOptions = func() []KeyOption {
	keys := []KeyOption{
		{0xa2, "左 Ctrl"}, {0xa3, "右 Ctrl"}, {0xa0, "左 Shift"}, {0xa1, "右 Shift"},
		{0xa4, "左 Alt"}, {0xa5, "右 Alt"}, {0x20, "空格"}, {0x0d, "回车"},
		{0x08, "退格"}, {0x25, "左方向"}, {0x26, "上方向"}, {0x27, "右方向"}, {0x28, "下方向"},
	}
	for _, ch := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789" {
		keys = append(keys, KeyOption{uint16(ch), string(ch)})
	}
	return keys
}()

func validKeys(pair [2]uint16) bool {
	if pair[0] == pair[1] {
		return false
	}
	for _, code := range pair {
		if !slices.ContainsFunc(rescueOptions, func(k KeyOption) bool { return k.Code == code }) {
			return false
		}
	}
	return true
}

func NewRescueKeys(executable string) RescueKeys {
	k := RescueKeys{path: filepath.Join(filepath.Dir(executable), "rescue.json"), pair: defaultKeys}
	data, err := os.ReadFile(k.path)
	if errors.Is(err, os.ErrNotExist) {
		return k
	}
	var codes []uint16
	if err != nil || json.Unmarshal(data, &codes) != nil || len(codes) != 2 || !validKeys([2]uint16(codes)) {
		k.problem = "无法读取急救键设置，已使用默认组合。请重新保存。"
		return k
	}
	k.pair = [2]uint16(codes)
	return k
}

func (k *RescueKeys) Settings() RescueSettings {
	return RescueSettings{Keys: k.pair, Default: defaultKeys, Options: rescueOptions, Problem: k.problem}
}

// 保存失败时保留当前按键及计时。成功后必须重新按下两个键才开始新一轮计时。
func (k *RescueKeys) Save(first, second uint16) error {
	pair := [2]uint16{first, second}
	if !validKeys(pair) {
		return errors.New("请选择两个不同的可用按键")
	}
	data, err := json.Marshal(pair)
	if err != nil {
		return err
	}
	if err := saveFile(k.path, data); err != nil {
		return err
	}
	k.reset()
	k.pair, k.problem = pair, ""
	return nil
}
