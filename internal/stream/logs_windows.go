package stream

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

func candidate(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".log", ".txt", ".jsonl":
		return true
	}
	return false
}

func clientLine(line []byte, since time.Time) bool {
	stamp, body, ok := bytes.Cut(line, []byte("] [info]  "))
	if !ok || len(stamp) == 0 || stamp[0] != '[' {
		return false
	}
	for _, prefix := range []string{stats, start, stop, detect, request, "stop capture all, current streaming displays:", "hmd disconnect callback,", "receive json event, type: DesktopStreamingHmdEvent", "connect sdk is initialized", "initialized Windows notification identity"} {
		if bytes.HasPrefix(body, []byte(prefix)) {
			at, err := time.ParseInLocation("Jan-02-2006 15:04:05.000", string(stamp[1:]), time.Local)
			return err == nil && !at.Before(since)
		}
	}
	return false
}

func (c *client) isClientLog(path string) (bool, error) {
	var file tail
	if err := file.open(path); err != nil {
		return false, err
	}
	defer file.close()
	info, err := file.file.Stat()
	if err != nil {
		return false, err
	}
	const sample = 8192
	var buf [sample]byte
	var previous, recent bool
	for _, offset := range []int64{max(0, info.Size()-sample), 0} {
		n, err := file.file.ReadAt(buf[:], offset)
		if err != nil && err != io.EOF {
			return false, err
		}
		for line := range bytes.Lines(buf[:n]) {
			if clientLine(line, c.since) {
				return true, nil
			}
			if offset == 0 {
				previous = previous || clientLine(line, time.Time{})
			} else if !recent && len(line) > 1 && line[0] == '[' {
				if stamp, _, ok := bytes.Cut(line[1:], []byte("] [info]  ")); ok {
					at, err := time.ParseInLocation("Jan-02-2006 15:04:05.000", string(stamp), time.Local)
					recent = err == nil && !at.Before(c.since)
				}
			}
		}
		if offset == 0 {
			break
		}
	}
	// 重启时 PICO 会续写旧日志。只对已识别且本次启动后仍有写入的文件查找中段标记。
	if previous && recent {
		reader := bufio.NewReader(io.NewSectionReader(file.file, 0, info.Size()))
		for {
			line, err := reader.ReadSlice('\n')
			if clientLine(line, c.since) {
				return true, nil
			}
			if err == io.EOF {
				break
			}
			if err != nil && err != bufio.ErrBufferFull {
				return false, err
			}
		}
	}
	return false, nil
}

type logFile struct {
	path    string
	created int64
}

// 仅在客户端数据目录内按限定深度寻找候选。目录元数据里的大小和修改时间在写入时可能不更新。
func logFiles(root string, depth int) ([]logFile, error) {
	var files []logFile
	var problem error
	var collect func(string, int) error
	collect = func(dir string, remaining int) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if entry.IsDir() {
				if remaining > 0 {
					if err := collect(filepath.Join(dir, entry.Name()), remaining-1); err != nil && !errors.Is(err, os.ErrNotExist) {
						problem = err
					}
				}
				continue
			}
			if !candidate(entry.Name()) {
				continue
			}
			info, err := entry.Info()
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				problem = err
				continue
			}
			created := info.Sys().(*syscall.Win32FileAttributeData).CreationTime.Nanoseconds()
			files = append(files, logFile{filepath.Join(dir, entry.Name()), created})
		}
		return nil
	}
	if err := collect(root, depth); err != nil {
		return nil, err
	}
	slices.SortFunc(files, func(a, b logFile) int { return cmp.Compare(b.created, a.created) })
	return files, problem
}

func (c *client) latest(root string) (string, error) {
	// 升级后新旧目录可能同时存在。按创建时间统一检查，并排除上次运行的记录。
	files, problem := logFiles(root, 2)
	for _, file := range files {
		ok, err := c.isClientLog(file.path)
		if ok {
			return file.path, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			problem = err
		}
	}
	return "", problem
}

func (c *client) logPath() (string, error) {
	var roots []string
	var problem error
	if path := option(c.args, "--log-file"); filepath.IsAbs(path) {
		ok, err := c.isClientLog(path)
		if ok {
			return filepath.Clean(path), nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			problem = err
		}
		roots = append(roots, filepath.Dir(path))
	}
	if dir := option(c.args, "--logs-dir"); filepath.IsAbs(dir) {
		roots = append(roots, dir)
	}
	root, err := c.dataDir()
	if err != nil {
		return "", err
	}
	if root != "" {
		roots = append(roots, root)
	} else {
		name := filepath.Base(c.exe)
		for _, base := range []string{os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")} {
			if filepath.IsAbs(base) {
				roots = append(roots, filepath.Join(base, strings.TrimSuffix(name, filepath.Ext(name))), filepath.Join(base, product))
			}
		}
	}
	for _, base := range roots {
		path, err := c.latest(base)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			problem = err
		}
		if path != "" {
			return path, nil
		}
	}
	return "", problem
}
