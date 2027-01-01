package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// handleAppDetail 返回单个应用的详细信息。
func (s *Server) handleAppDetail(w http.ResponseWriter, r *http.Request) {
	pkg := strings.TrimSpace(r.URL.Query().Get("package"))
	if pkg == "" {
		writeErr(w, http.StatusBadRequest, "请指定包名")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	d, err := s.adb.AppDetailOf(ctx, pkg)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	var secs []infoSection
	add := func(title string, rows ...infoRow) {
		rows = compactRows(rows)
		if len(rows) > 0 {
			secs = append(secs, infoSection{Title: title, Rows: rows})
		}
	}
	row := func(k, v string) infoRow { return infoRow{Key: k, Value: v} }
	or := func(v, fallback string) string {
		if strings.TrimSpace(v) == "" {
			return fallback
		}
		return v
	}

	kind := "第三方"
	if d.System {
		kind = "系统"
	}
	add("基本信息",
		row("包名", d.Package),
		row("类型", kind),
		row("版本名", or(d.VersionName, "—")),
		row("版本号", fmt.Sprint(d.VersionCode)),
		row("安装来源", or(installerLabel(d.Installer), "未知")),
		row("UID", or(func() string {
			if d.UID == 0 {
				return ""
			}
			return fmt.Sprint(d.UID)
		}(), "—")),
		row("首次安装", or(d.FirstInstall, "—")),
		row("最近更新", or(d.LastUpdate, "—")),
	)

	add("SDK 与架构",
		row("minSdk", fmt.Sprint(d.MinSDK)),
		row("targetSdk", fmt.Sprint(d.TargetSDK)),
		row("主 ABI", or(d.PrimaryABI, "—")),
		row("次 ABI", or(d.SecondaryABI, "—")),
		row("Split", or(strings.Join(d.Splits, " / "), "—")),
		row("签名方案", signingLabel(d.SigningScheme)),
	)

	apkSize := "—"
	if d.HasAPKSize {
		apkSize = humanSize(d.APKSize)
	}
	add("文件",
		row("APK 路径", or(d.APKPath, "—")),
		row("APK 大小", apkSize),
		row("codePath", or(d.CodePath, "—")),
		row("resourcePath", or(d.ResourcePath, "—")),
		row("dataDir", or(d.DataDir, "—")),
	)

	state := "运行中/可启动"
	switch {
	case !d.Installed:
		state = "未安装"
	case d.Stopped:
		state = "已被停止"
	}
	add("运行状态",
		row("状态", state),
		row("已安装", yesNo(d.Installed)),
		row("已启用", yesNo(d.Enabled)),
		row("从未启动", yesNo(d.NotLaunched)),
		row("被隐藏", yesNo(d.Hidden)),
		row("启动界面", or(d.Launcher, "无（后台服务型应用）")),
	)

	granted := make([]string, 0, len(d.Granted))
	denied := make([]string, 0, len(d.Granted))
	for name, ok := range d.Granted {
		if ok {
			granted = append(granted, shortPerm(name))
		} else {
			denied = append(denied, shortPerm(name))
		}
	}
	sort.Strings(granted)
	sort.Strings(denied)
	permRows := []infoRow{
		row("申请数量", fmt.Sprint(len(d.Requested))),
		row("已授予", fmt.Sprint(len(granted))),
	}
	if len(denied) > 0 {
		permRows = append(permRows, row("未授予", fmt.Sprint(len(denied))))
	}
	if len(granted) > 0 {
		permRows = append(permRows, row("已授予权限", joinCapped(granted, 40)))
	}
	if len(denied) > 0 {
		permRows = append(permRows, row("未授予权限", joinCapped(denied, 20)))
	}
	add("权限", permRows...)

	if len(d.Flags) > 0 || len(d.PrivateFlags) > 0 {
		add("系统标记",
			row("flags", or(strings.Join(d.Flags, " "), "—")),
			row("privateFlags", or(strings.Join(d.PrivateFlags, " "), "—")),
		)
	}

	writeJSON(w, map[string]any{
		"package":  d.Package,
		"apkPath":  d.APKPath,
		"launcher": d.Launcher,
		"system":   d.System,
		"stopped":  d.Stopped,
		"sections": secs,
	})
}

// handleAppLaunch 启动应用的 LAUNCHER 界面。
func (s *Server) handleAppLaunch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Package string `json:"package"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Package) == "" {
		writeErr(w, http.StatusBadRequest, "请指定包名")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()

	comp, out, err := s.adb.LaunchApp(ctx, req.Package)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "component": comp, "output": out})
}

// handleAppStop 强行停止应用。
func (s *Server) handleAppStop(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Package string `json:"package"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Package) == "" {
		writeErr(w, http.StatusBadRequest, "请指定包名")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	msg, err := s.adb.ForceStopApp(ctx, req.Package)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": msg})
}

func compactRows(rows []infoRow) []infoRow {
	out := rows[:0]
	for _, r := range rows {
		if strings.TrimSpace(r.Value) == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

func yesNo(b bool) string {
	if b {
		return "是"
	}
	return "否"
}

func shortPerm(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 && i < len(name)-1 {
		return name[i+1:]
	}
	return name
}

func joinCapped(items []string, max int) string {
	if len(items) > max {
		return strings.Join(items[:max], "、") + fmt.Sprintf(" 等 %d 项", len(items))
	}
	return strings.Join(items, "、")
}

func installerLabel(p string) string {
	switch p {
	case "com.android.vending":
		return "Google Play"
	case "com.xiaomi.market":
		return "小米应用商店"
	case "com.huawei.appmarket":
		return "华为应用市场"
	case "com.oppo.market":
		return "OPPO 软件商店"
	case "com.heytap.market":
		return "HeyTap 应用商店"
	case "com.bbk.appstore":
		return "vivo 应用商店"
	case "com.tencent.android.qqdownloader":
		return "应用宝"
	case "com.sec.android.app.samsungapps":
		return "三星应用商店"
	case "", "null":
		return ""
	}
	return p
}

func signingLabel(v string) string {
	switch v {
	case "1":
		return "v1 (JAR)"
	case "2":
		return "v2"
	case "3":
		return "v3"
	case "4":
		return "v3 + v2"
	}
	if v == "" || v == "0" {
		return "—"
	}
	return v
}
