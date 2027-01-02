package adb

import (
	"context"
	"fmt"
	"path"
	"strings"
)

// APKPaths 返回一个包对应的全部 apk 路径（base + split），base 排在第一位。
func (a *ADB) APKPaths(ctx context.Context, pkg string) ([]string, error) {
	out, err := a.Shell(ctx, "pm path "+shq(pkg))
	if err != nil && strings.TrimSpace(out) == "" {
		return nil, fmt.Errorf("读取 %s 的 apk 路径失败: %w", pkg, err)
	}
	var base []string
	var splits []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "package:") {
			continue
		}
		p := strings.TrimPrefix(line, "package:")
		if strings.HasSuffix(p, "/base.apk") {
			base = append(base, p)
		} else {
			splits = append(splits, p)
		}
	}
	all := append(base, splits...)
	if len(all) == 0 {
		return nil, fmt.Errorf("没有找到 %s 的 apk（应用可能已被卸载）", pkg)
	}
	return all, nil
}

// APKFileName 给 apk 生成落盘用的文件名：base 叫 <pkg>.apk，split 带后缀以免覆盖。
func APKFileName(pkg, remote string) string {
	name := path.Base(remote)
	if name == "base.apk" {
		return pkg + ".apk"
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	return pkg + "-" + stem + ext
}
