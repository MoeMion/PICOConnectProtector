package display

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type kind uint8

const (
	physical kind = iota
	pico
	otherVirtual
)

type Bounds struct{ X, Y, Width, Height int }

type Monitor struct {
	Bounds
	ID, Name, Preview, Problem string
	Shared, Enabled            bool
	DevicePath                 string `json:"-"`
}

type Status struct {
	State, Problem, SettingsError string
	WakeOnStream                  bool
	WakeProblem                   string
	Streaming, Paused             bool
	Monitors                      []Monitor
	PICO                          []Bounds
	remoteDisplayError            bool
	preparing                     bool
}

func (s Status) ProtectionError() bool {
	return s.Streaming && !s.Paused && s.State == "error" && !s.remoteDisplayError
}

func (s Status) Busy() bool {
	return s.Streaming || s.preparing || s.State == "starting"
}

func classify(adapter, device, name string, tech uint32) kind {
	adapter = strings.ToUpper(adapter)
	if strings.HasPrefix(adapter, "\\\\?\\SWD#PICOVIRTUALDISPLAYDRIVER#") &&
		(strings.HasPrefix(strings.ToUpper(device), "\\\\?\\DISPLAY#BTD0001#") || strings.EqualFold(name, "PICODisplay")) {
		return pico
	}
	// 某些虚拟驱动会将接口报告为 HDMI。
	if tech == 15 || tech == 17 || strings.HasPrefix(adapter, "\\\\?\\ROOT#") || strings.HasPrefix(adapter, "\\\\?\\SWD#") {
		return otherVirtual
	}
	return physical
}

func Inspect() (Status, error) {
	var s Status
	paths, modes, err := query()
	if err != nil {
		return s, err
	}
	for _, p := range paths {
		if p.Available == 0 {
			continue
		}
		if int(p.SourceIndex) >= len(modes) || modes[p.SourceIndex].Kind != 1 {
			return s, errors.New("活动显示模式不完整")
		}
		name, device, adapter, err := identify(p)
		if err != nil {
			return s, err
		}
		m := modes[p.SourceIndex]
		b := Bounds{int(m.X), int(m.Y), int(m.Width), int(m.Height)}
		switch classify(adapter, device, name, p.Technology) {
		case pico:
			s.PICO = append(s.PICO, b)
		case physical:
			if name == "" {
				name = "显示器"
			}
			identity := device
			if identity == "" {
				identity = fmt.Sprintf("%s#%d", adapter, p.Target.ID)
			}
			sum := sha256.Sum256([]byte(strings.ToUpper(identity)))
			s.Monitors = append(s.Monitors, Monitor{Bounds: b, ID: fmt.Sprintf("%x", sum[:12]), Name: name, DevicePath: device})
		}
	}
	slices.SortFunc(s.Monitors, func(a, b Monitor) int {
		if a.X != b.X {
			return a.X - b.X
		}
		if a.Y != b.Y {
			return a.Y - b.Y
		}
		return strings.Compare(a.ID, b.ID)
	})
	s.State = "waiting"
	return s, nil
}
