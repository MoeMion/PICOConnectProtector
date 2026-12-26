package stream

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

type session struct {
	active             bool
	last, empty, ended time.Time
}

const (
	start = "streaming capture list after starting, "
	stop  = "streaming capture list after stopping, "
	stats = "receive json event, type: UpdateDesktopStreamingStatisticsEvent, content: "
)

func (s *session) consume(line []byte, now time.Time) {
	stamp, body, ok := bytes.Cut(line, []byte("] [info]  "))
	if !ok || len(stamp) == 0 || stamp[0] != '[' {
		return
	}
	// 轮换或重试时可能再次遇到已处理的记录。客户端按 Windows 本地时区写入时间。
	at, err := time.ParseInLocation("Jan-02-2006 15:04:05.000", string(stamp[1:]), time.Local)
	if err != nil || at.Before(s.last) || at.Sub(now) > time.Second || (!s.active && now.Sub(at) > 5*time.Second) {
		return
	}
	body = bytes.TrimSpace(body)
	msg := string(body)
	switch {
	case strings.HasPrefix(msg, "hmd disconnect callback,"),
		strings.HasPrefix(msg, "stop capture all, current streaming displays:"):
		*s = session{last: at, ended: at}
		return
	case strings.HasPrefix(msg, start), strings.HasPrefix(msg, stop):
		var ids []int64
		if json.Unmarshal(body[bytes.IndexByte(body, ',')+1:], &ids) != nil {
			return
		}
		if len(ids) == 0 {
			if s.active && s.empty.IsZero() {
				s.empty, s.last = at, at
			}
			return
		}
	case strings.HasPrefix(msg, stats):
		// 停止后仍可能收到已在传输中的统计。新采集成功事件始终立即生效。
		if at.Sub(s.ended) < 2*time.Second || at.Sub(s.empty) < 2*time.Second {
			return
		}
		var event struct {
			Content string     `json:"content_type"`
			Streams []struct{} `json:"video_stream_stats"`
		}
		if json.Unmarshal(body[len(stats):], &event) != nil || event.Content != "kStreamingContentDesktop" || len(event.Streams) == 0 {
			return
		}
	default:
		return
	}
	s.active, s.last, s.empty = true, at, time.Time{}
}

func (s *session) settle(now time.Time) {
	// PICO 切换采集目标时会先清空列表，再启动新目标。
	if !s.empty.IsZero() && now.Sub(s.empty) >= 2*time.Second {
		*s = session{last: s.empty, ended: s.empty}
	}
}
