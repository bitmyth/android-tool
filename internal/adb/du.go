package adb

import (
	"context"
	"path"
	"sort"
	"strconv"
	"strings"
)

// DirSize 是一个子项（目录或文件）的占用。
type DirSize struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	KB    int64  `json:"kb"`
	Bytes int64  `json:"bytes"`
	Dir   bool   `json:"dir"`
}

// DirUsage 是一个目录的体积分析结果。
type DirUsage struct {
	Path      string    `json:"path"`
	TotalKB   int64     `json:"totalKb"`
	TotalByte int64     `json:"totalBytes"`
	Items     []DirSize `json:"items"`
}

// DirSizes 列出 root 下方每一项的体积（逐个 du -sk），按体积从大到小排。
// 注意不能直接 `du -d 1 /storage/emulated/0`：shell 用户对该目录本身没有权限，会一行都不输出；
// 用 `/sdcard/*` 展开成一个个子项就没问题，总量取各子项之和。
// 扫一层大约 5～10 秒，调用方应做缓存。
func (a *ADB) DirSizes(ctx context.Context, root string) (*DirUsage, error) {
	root = normalizeRemote(root)
	glob := shq(root) + "/* " + shq(root) + "/.[!.]*"
	out, err := a.Shell(ctx, "du -sk "+glob+" 2>/dev/null; echo ___LS; ls -ld "+glob+" 2>/dev/null")
	if err != nil && strings.TrimSpace(out) == "" {
		return nil, err
	}

	usage := &DirUsage{Path: root}
	parts := strings.SplitN(out, "___LS", 2)
	for _, line := range strings.Split(parts[0], "\n") {
		fields := strings.SplitN(strings.TrimSpace(line), "\t", 2)
		if len(fields) != 2 {
			continue
		}
		kb, err := strconv.ParseInt(strings.TrimSpace(fields[0]), 10, 64)
		if err != nil {
			continue
		}
		p := path.Clean(strings.TrimSpace(fields[1]))
		usage.Items = append(usage.Items, DirSize{Path: p, Name: path.Base(p), KB: kb, Bytes: kb * 1024})
		usage.TotalKB += kb
	}
	usage.TotalByte = usage.TotalKB * 1024

	// ls -ld 的第一列能看出是不是目录，前端只对目录做下钻
	if len(parts) == 2 {
		dirs := map[string]bool{}
		for _, line := range strings.Split(parts[1], "\n") {
			fields := strings.Fields(line)
			if len(fields) < 8 {
				continue
			}
			dirs[path.Clean(fields[len(fields)-1])] = strings.HasPrefix(fields[0], "d")
		}
		for i := range usage.Items {
			usage.Items[i].Dir = dirs[usage.Items[i].Path]
		}
	}

	sort.SliceStable(usage.Items, func(i, j int) bool { return usage.Items[i].KB > usage.Items[j].KB })
	return usage, nil
}
