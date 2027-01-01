package adb

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// AppDetail 是单个已安装应用的详细信息，主要来自 dumpsys package。
type AppDetail struct {
	Package       string
	VersionName   string
	VersionCode   int
	MinSDK        int
	TargetSDK     int
	UID           int
	CodePath      string
	ResourcePath  string
	DataDir       string
	APKPath       string
	APKSize       int64
	HasAPKSize    bool
	PrimaryABI    string
	SecondaryABI  string
	Splits        []string
	SigningScheme string
	Flags         []string
	PrivateFlags  []string
	FirstInstall  string
	LastUpdate    string
	Installer     string
	Installed     bool
	Enabled       bool
	Stopped       bool
	NotLaunched   bool
	Hidden        bool
	Requested     []string
	Granted       map[string]bool
	Launcher      string
	System        bool
	DumpLines     int
}

// AppDetailOf 读取单个应用的详细信息。
func (a *ADB) AppDetailOf(ctx context.Context, pkg string) (*AppDetail, error) {
	out, err := a.Shell(ctx, "dumpsys package "+pkg)
	if err != nil && strings.TrimSpace(out) == "" {
		return nil, fmt.Errorf("读取应用信息失败: %w", err)
	}
	if strings.TrimSpace(out) == "" || strings.Contains(out, "Unable to find package") {
		return nil, fmt.Errorf("手机上找不到包 %s", pkg)
	}

	d := parseAppDump(pkg, out)

	if d.APKPath == "" {
		if p, err := a.Shell(ctx, "pm path "+pkg); err == nil {
			for _, line := range strings.Split(p, "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "package:") {
					d.APKPath = strings.TrimPrefix(line, "package:")
					break
				}
			}
		}
	}
	if d.APKPath != "" {
		if sz, err := a.Shell(ctx, "stat -c %s '"+d.APKPath+"'"); err == nil {
			if n, e2 := strconv.ParseInt(strings.TrimSpace(sz), 10, 64); e2 == nil && n > 0 {
				d.APKSize = n
				d.HasAPKSize = true
			}
		}
	}
	d.System = isSystemAPKPath(d.APKPath) || isSystemAPKPath(d.CodePath)
	if comp, err := a.resolveLauncher(ctx, pkg); err == nil {
		d.Launcher = comp
	}
	return d, nil
}

func parseAppDump(pkg, out string) *AppDetail {
	d := &AppDetail{Package: pkg, Granted: map[string]bool{}}
	all := strings.Split(out, "\n")
	d.DumpLines = len(all)

	// dumpsys 前面还有 Activity/Service Resolver Table 等噪音，只取 Package [pkg] 这一段
	lines := all
	for i, raw := range all {
		if strings.HasPrefix(strings.TrimSpace(raw), "Package ["+pkg+"]") {
			j := i + 1
			for ; j < len(all); j++ {
				if strings.TrimSpace(all[j]) == "" {
					continue
				}
				if len(all[j])-len(strings.TrimLeft(all[j], " ")) == 0 {
					break
				}
			}
			lines = all[i:j]
			break
		}
	}

	indentOf := func(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

	mode := ""      // requested / granted
	modeIndent := 0 // 所属小节的缩进

	for _, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		ind := indentOf(line)

		if mode != "" {
			if ind > modeIndent {
				switch mode {
				case "requested":
					name := trimmed
					if idx := strings.Index(name, ":"); idx > 0 {
						name = strings.TrimSpace(name[:idx])
					}
					if strings.Contains(name, ".") {
						d.Requested = append(d.Requested, name)
					}
				case "granted":
					name := trimmed
					granted := strings.Contains(trimmed, "granted=true")
					if idx := strings.Index(name, ":"); idx > 0 {
						name = strings.TrimSpace(name[:idx])
					}
					if strings.Contains(name, ".") {
						d.Granted[name] = granted
					}
				}
				continue
			}
			mode = ""
		}

		switch {
		case trimmed == "requested permissions:":
			mode, modeIndent = "requested", ind
			continue
		case trimmed == "install permissions:" || trimmed == "runtime permissions:":
			mode, modeIndent = "granted", ind
			continue
		}

		switch {
		case strings.HasPrefix(trimmed, "versionName="):
			if d.VersionName == "" {
				d.VersionName = strings.TrimPrefix(trimmed, "versionName=")
			}
		case strings.HasPrefix(trimmed, "versionCode="):
			if d.VersionCode == 0 {
				for _, f := range strings.Fields(trimmed) {
					k, v, ok := strings.Cut(f, "=")
					if !ok {
						continue
					}
					switch k {
					case "versionCode":
						d.VersionCode = atoiSafe(v)
					case "minSdk":
						d.MinSDK = atoiSafe(v)
					case "targetSdk":
						d.TargetSDK = atoiSafe(v)
					}
				}
			}
		case strings.HasPrefix(trimmed, "userId="):
			if d.UID == 0 {
				d.UID = atoiSafe(strings.TrimPrefix(trimmed, "userId="))
			}
		case strings.HasPrefix(trimmed, "appId="):
			if d.UID == 0 {
				d.UID = atoiSafe(strings.TrimPrefix(trimmed, "appId="))
			}
		case strings.HasPrefix(trimmed, "codePath="):
			if d.CodePath == "" {
				d.CodePath = strings.TrimPrefix(trimmed, "codePath=")
			}
		case strings.HasPrefix(trimmed, "resourcePath="):
			if d.ResourcePath == "" {
				d.ResourcePath = strings.TrimPrefix(trimmed, "resourcePath=")
			}
		case strings.HasPrefix(trimmed, "dataDir="):
			if d.DataDir == "" {
				d.DataDir = strings.TrimPrefix(trimmed, "dataDir=")
			}
		case strings.HasPrefix(trimmed, "primaryCpuAbi="):
			if d.PrimaryABI == "" {
				d.PrimaryABI = nullish(strings.TrimPrefix(trimmed, "primaryCpuAbi="))
			}
		case strings.HasPrefix(trimmed, "secondaryCpuAbi="):
			if d.SecondaryABI == "" {
				d.SecondaryABI = nullish(strings.TrimPrefix(trimmed, "secondaryCpuAbi="))
			}
		case strings.HasPrefix(trimmed, "firstInstallTime="):
			if d.FirstInstall == "" {
				d.FirstInstall = strings.TrimPrefix(trimmed, "firstInstallTime=")
			}
		case strings.HasPrefix(trimmed, "lastUpdateTime="):
			if d.LastUpdate == "" {
				d.LastUpdate = strings.TrimPrefix(trimmed, "lastUpdateTime=")
			}
		case strings.HasPrefix(trimmed, "installerPackageName="):
			d.Installer = strings.TrimPrefix(trimmed, "installerPackageName=")
		case strings.HasPrefix(trimmed, "splits="):
			d.Splits = bracketList(strings.TrimPrefix(trimmed, "splits="))
		case strings.HasPrefix(trimmed, "apkSigningVersion="):
			d.SigningScheme = strings.TrimPrefix(trimmed, "apkSigningVersion=")
		case strings.HasPrefix(trimmed, "flags=["):
			if len(d.Flags) == 0 {
				d.Flags = bracketList(strings.TrimPrefix(trimmed, "flags="))
			}
		case strings.HasPrefix(trimmed, "privateFlags=["):
			if len(d.PrivateFlags) == 0 {
				d.PrivateFlags = bracketList(strings.TrimPrefix(trimmed, "privateFlags="))
			}
		case strings.HasPrefix(trimmed, "User 0:"):
			d.Installed = true
			for _, f := range strings.Fields(trimmed) {
				k, v, ok := strings.Cut(f, "=")
				if !ok {
					continue
				}
				switch k {
				case "installed":
					d.Installed = v == "true"
				case "hidden":
					d.Hidden = v == "true"
				case "stopped":
					d.Stopped = v == "true"
				case "notLaunched":
					d.NotLaunched = v == "true"
				case "enabled":
					// 0=DEFAULT 1=ENABLED 2=DISABLED 3=DISABLED_USER 4=DISABLED_UNTIL_USED
					d.Enabled = v != "2" && v != "3" && v != "4"
				}
			}
		}
	}
	if d.VersionName == "" && d.VersionCode == 0 {
		d.Installed = false
	}
	return d
}

// resolveLauncher 返回 LAUNCHER 组件（pkg/.Activity），拿不到时返回空串。
func (a *ADB) resolveLauncher(ctx context.Context, pkg string) (string, error) {
	for _, cmd := range []string{
		"cmd package resolve-activity --brief -c android.intent.category.LAUNCHER " + pkg,
		"cmd package resolve-activity --brief " + pkg,
	} {
		out, err := a.Shell(ctx, cmd)
		if err != nil && strings.TrimSpace(out) == "" {
			continue
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			l := strings.TrimSpace(lines[i])
			if l == "" || strings.Contains(l, "=") || strings.Contains(l, "No activity found") {
				continue
			}
			if strings.Contains(l, "/") && !strings.Contains(l, " ") {
				return l, nil
			}
		}
	}
	return "", nil
}

// LaunchApp 启动应用的 LAUNCHER 界面，返回启动组件与延迟输出。
func (a *ADB) LaunchApp(ctx context.Context, pkg string) (component, output string, err error) {
	component, _ = a.resolveLauncher(ctx, pkg)
	if component != "" {
		out, e := a.Shell(ctx, "am start -W -n "+component)
		output = strings.TrimSpace(out)
		if e == nil && !strings.Contains(output, "Error") {
			return component, output, nil
		}
	}
	// 回退：monkey 拉起 LAUNCHER
	out, e := a.Shell(ctx, "monkey -p "+pkg+" -c android.intent.category.LAUNCHER 1")
	output = strings.TrimSpace(out)
	if e != nil {
		return component, output, fmt.Errorf("启动失败: %v", e)
	}
	switch {
	case strings.Contains(output, "monkey aborted"),
		strings.Contains(output, "No activities found"),
		strings.Contains(output, "Error"):
		return component, output, fmt.Errorf("该应用没有可启动的界面")
	}
	return component, output, nil
}

// ForceStopApp 强行停止应用。
func (a *ADB) ForceStopApp(ctx context.Context, pkg string) (string, error) {
	out, err := a.Shell(ctx, "am force-stop "+pkg)
	msg := strings.TrimSpace(out)
	if err != nil && msg == "" {
		return msg, fmt.Errorf("停止失败: %v", err)
	}
	if strings.Contains(msg, "Error") || strings.Contains(msg, "Exception") {
		return msg, fmt.Errorf("%s", msg)
	}
	return msg, nil
}

func atoiSafe(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

// bracketList 解析 "[a, b, c]" 形式的列表。
func bracketList(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if strings.TrimSpace(s) == "" || s == "null" {
		return nil
	}
	// flags 用空格分隔，splits 用逗号分隔，两种都拆
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" && p != "null" {
			out = append(out, p)
		}
	}
	return out
}

func nullish(s string) string {
	if s == "null" || s == "unknown" {
		return ""
	}
	return s
}

// isSystemAPKPath 判断 APK 是否位于系统分区。
func isSystemAPKPath(p string) bool {
	for _, prefix := range []string{"/system", "/product", "/vendor", "/apex", "/odm", "/system_ext"} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}
