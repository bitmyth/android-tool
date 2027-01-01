package adb

import (
	"bufio"
	"context"
	"fmt"
	"strings"
)

// App 是一个已安装应用。
type App struct {
	Package     string `json:"package"`
	APKPath     string `json:"apkPath"`
	System      bool   `json:"system"`
	VersionCode int    `json:"versionCode"`
	UID         string `json:"uid,omitempty"`
}

// ListApps 列出已安装应用，filter 取值 all/third/system。
func (a *ADB) ListApps(ctx context.Context, filter string) ([]App, error) {
	args := []string{"list", "packages", "-f", "--show-versioncode"}
	switch filter {
	case "third":
		args = append(args, "-3")
	case "system":
		args = append(args, "-s")
	}
	out, err := a.Shell(ctx, "pm "+strings.Join(args, " "))
	if err != nil && strings.TrimSpace(out) == "" {
		// 老系统不支持 --show-versioncode，降级重试
		args = []string{"list", "packages", "-f"}
		switch filter {
		case "third":
			args = append(args, "-3")
		case "system":
			args = append(args, "-s")
		}
		out, err = a.Shell(ctx, "pm "+strings.Join(args, " "))
		if err != nil {
			return nil, fmt.Errorf("读取应用列表失败: %w", err)
		}
	}

	var list []App
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "package:") {
			continue
		}
		line = strings.TrimPrefix(line, "package:")

		var versionCode int
		if idx := strings.LastIndex(line, " versionCode:"); idx >= 0 {
			versionCode = parseInt(line[idx:])
			line = line[:idx]
		}

		// apkPath=pkg
		pkg := line
		apkPath := ""
		if idx := strings.LastIndex(line, "="); idx >= 0 {
			pkg = line[idx+1:]
			apkPath = line[:idx]
		}
		if pkg == "" {
			continue
		}
		isSystem := false
		for _, prefix := range []string{"/system", "/product", "/vendor", "/apex", "/odm", "/system_ext", "/privi-app"} {
			if strings.HasPrefix(apkPath, prefix) {
				isSystem = true
				break
			}
		}
		list = append(list, App{Package: pkg, APKPath: apkPath, System: isSystem, VersionCode: versionCode})
	}
	return list, nil
}

// Install 安装本地 APK，逐行回调 adb 输出。
func (a *ADB) Install(ctx context.Context, localPath string, onLine func(string)) error {
	a.sem <- struct{}{}
	defer func() { <-a.sem }()

	cmd, err := a.deviceCmd(ctx, "install", "-r", localPath)
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}

	success := false
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.Contains(line, "Success") {
			success = true
		}
		if onLine != nil {
			onLine(line)
		}
	}
	waitErr := cmd.Wait()
	if waitErr != nil {
		return fmt.Errorf("adb install 失败: %v", waitErr)
	}
	if !success {
		return fmt.Errorf("安装未成功，请查看安装日志")
	}
	return nil
}

// Uninstall 卸载应用，keepData 为 true 时保留数据。
func (a *ADB) Uninstall(ctx context.Context, pkg string, keepData bool) (string, error) {
	args := []string{"uninstall"}
	if keepData {
		args = append(args, "-k")
	}
	args = append(args, pkg)
	out, stderr, err := a.execWithSerial(ctx, args...)
	msg := strings.TrimSpace(out + stderr)
	if err != nil {
		return msg, fmt.Errorf("卸载失败: %s", msg)
	}
	if !strings.Contains(msg, "Success") {
		return msg, fmt.Errorf("卸载失败: %s", msg)
	}
	return msg, nil
}

// execWithSerial 执行带 -s 的 adb 命令并返回输出。
func (a *ADB) execWithSerial(ctx context.Context, args ...string) (string, string, error) {
	cmd, err := a.deviceCmd(ctx, args...)
	if err != nil {
		return "", "", err
	}
	a.sem <- struct{}{}
	defer func() { <-a.sem }()
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(interface{ Stderr() []byte }); ok {
			return string(out), string(ee.Stderr()), err
		}
		return string(out), "", err
	}
	return string(out), "", nil
}
