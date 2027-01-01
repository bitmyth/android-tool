package adb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FSEntry 是设备上的一个文件或目录。
type FSEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Dir   bool   `json:"dir"`
	Link  bool   `json:"link"`
	Size  int64  `json:"size"`
	Mode  string `json:"mode"`
	Mtime int64  `json:"mtime"`
}

// ListDir 列出设备目录内容。
func (a *ADB) ListDir(ctx context.Context, dir string) ([]FSEntry, error) {
	dir = normalizeRemote(dir)
	// 末尾补 "/"：/sdcard 本身是软链接，不带斜杠时 ls 只返回链接本身
	target := dir
	if !strings.HasSuffix(target, "/") {
		target += "/"
	}
	out, err := a.Shell(ctx, "ls -la "+shq(target)+" 2>&1")
	if err != nil && strings.TrimSpace(out) == "" {
		return nil, err
	}
	if strings.Contains(out, "No such file or directory") {
		return nil, fmt.Errorf("目录不存在: %s", dir)
	}
	if strings.Contains(out, "Permission denied") {
		return nil, fmt.Errorf("没有权限访问: %s", dir)
	}
	if strings.Contains(out, "Not a directory") {
		return nil, fmt.Errorf("不是一个目录: %s", dir)
	}
	return parseLsOutput(out, dir), nil
}

// parseLsOutput 解析 `ls -la` 的输出。
// 字段顺序：权限 链接数 属主 属组 大小 日期 时间 名称（名称可能含空格）。
func parseLsOutput(out, dir string) []FSEntry {
	var entries []FSEntry
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "total ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			// 目录被截断或格式异常，跳过
			continue
		}
		mode := fields[0]
		if len(mode) < 10 {
			continue
		}
		size, _ := strconv.ParseInt(fields[4], 10, 64)
		mtime := parseLsTime(fields[5] + " " + fields[6])
		name := strings.Join(fields[7:], " ")
		link := strings.HasPrefix(mode, "l")
		if link {
			if idx := strings.Index(name, " -> "); idx >= 0 {
				name = name[:idx]
			}
		}
		if name == "." || name == ".." {
			continue
		}
		entries = append(entries, FSEntry{
			Name:  name,
			Path:  path.Join(dir, name),
			Dir:   strings.HasPrefix(mode, "d"),
			Link:  link,
			Size:  size,
			Mode:  mode,
			Mtime: mtime,
		})
	}
	// 目录优先，再按名称排序
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries
}

func parseLsTime(s string) int64 {
	for _, layout := range []string{"2006-01-02 15:04", "Jan _2 15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, strings.TrimSpace(s), time.Local); err == nil {
			return t.Unix()
		}
	}
	return 0
}

// normalizeRemote 规整远端路径。
func normalizeRemote(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/sdcard"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/sdcard/" + p
	}
	return path.Clean(p)
}

// Mkdir 创建目录。
func (a *ADB) Mkdir(ctx context.Context, dir string) error {
	_, err := a.Shell(ctx, "mkdir -p "+shq(normalizeRemote(dir)))
	return err
}

// Remove 删除文件或目录（递归）。
func (a *ADB) Remove(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		return errors.New("未指定要删除的路径")
	}
	var quoted []string
	for _, p := range paths {
		quoted = append(quoted, shq(normalizeRemote(p)))
	}
	out, err := a.Shell(ctx, "rm -rf "+strings.Join(quoted, " ")+" 2>&1")
	if err != nil && strings.TrimSpace(out) != "" {
		return errors.New(strings.TrimSpace(out))
	}
	return err
}

// OpenRead 打开远端文件的读取流（用于浏览器下载）。
func (a *ADB) OpenRead(ctx context.Context, remote string) (io.ReadCloser, error) {
	return a.ExecOut(ctx, "cat "+shq(normalizeRemote(remote)))
}

// OpenRange 从远端文件的 start 偏移开始读，用于视频拖动进度条时按段取数据。
// 调用方读够需要的字节数后关掉即可（多余部分由管道背压挡住）。
func (a *ADB) OpenRange(ctx context.Context, remote string, start int64) (io.ReadCloser, error) {
	if start <= 0 {
		return a.OpenRead(ctx, remote)
	}
	return a.ExecOut(ctx, fmt.Sprintf("tail -c +%d %s", start+1, shq(normalizeRemote(remote))))
}

// FileTree 递归扫描目录，返回扁平结构，用于采集文件清单。
// maxDepth 限制递归深度，limit 限制返回条目数，避免把手机整个存储拉爆。
func (a *ADB) FileTree(ctx context.Context, root string, maxDepth, limit int) ([]FSEntry, error) {
	root = normalizeRemote(root)
	cmd := fmt.Sprintf(
		"find -L %s -maxdepth %d \\( -type f -o -type d \\) -exec stat -c '%%s|%%Y|%%F|%%n' {} + 2>/dev/null | head -%d",
		shq(root), maxDepth, limit)
	out, err := a.Shell(ctx, cmd)
	if err != nil && strings.TrimSpace(out) == "" {
		return nil, err
	}

	var list []FSEntry
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 4)
		if len(parts) != 4 {
			continue
		}
		size, _ := strconv.ParseInt(parts[0], 10, 64)
		mtime, _ := strconv.ParseInt(parts[1], 10, 64)
		typ := parts[2]
		p := parts[3]
		if p == root {
			continue
		}
		list = append(list, FSEntry{
			Name:  path.Base(p),
			Path:  p,
			Dir:   strings.Contains(typ, "directory"),
			Size:  size,
			Mtime: mtime,
		})
	}
	return list, nil
}
