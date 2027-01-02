package adb

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// IfaceStat 是一块网卡的累计流量。
type IfaceStat struct {
	Name string `json:"name"`
	Rx   int64  `json:"rx"`
	Tx   int64  `json:"tx"`
}

// UIDTraffic 是一个 uid（通常对应一个应用）的累计流量。
type UIDTraffic struct {
	UID     int    `json:"uid"`
	Package string `json:"package"`
	Name    string `json:"name"`
	Rx      int64  `json:"rx"`
	Tx      int64  `json:"tx"`
}

// NetUsage 是流量统计结果（自开机累计）。
type NetUsage struct {
	Ifaces  []IfaceStat  `json:"ifaces"`
	WifiRx  int64        `json:"wifiRx"`
	WifiTx  int64        `json:"wifiTx"`
	MobRx   int64        `json:"mobRx"`
	MobTx   int64        `json:"mobTx"`
	TotalRx int64        `json:"totalRx"`
	TotalTx int64        `json:"totalTx"`
	UIDs    []UIDTraffic `json:"uids"`
}

// NetStats 读取自开机以来的流量：网卡总量 + 按 uid 汇总。
// 新版 Android 的 dumpsys netstats 里 uid 明细在 BPF map 的 mAppUidStatsMap 里，这里直接从那里取。
func (a *ADB) NetStats(ctx context.Context) (*NetUsage, error) {
	uidsOut, ifaceOut := "", ""
	done := make(chan struct{}, 2)
	go func() {
		uidsOut, _ = a.Shell(ctx, `dumpsys netstats full 2>/dev/null | grep -A 500 "mAppUidStatsMap:" | grep -E "^ +[0-9]+ "`)
		done <- struct{}{}
	}()
	go func() {
		ifaceOut, _ = a.Shell(ctx, `dumpsys netstats full 2>/dev/null | grep -A 60 "mIfaceStatsMap:" | grep -E "^ +[0-9]+ +[a-z]"`)
		done <- struct{}{}
	}()
	<-done
	<-done
	if strings.TrimSpace(uidsOut) == "" && strings.TrimSpace(ifaceOut) == "" {
		return nil, errNetstatsUnavailable
	}

	usage := &NetUsage{}
	// 网卡：ifaceIndex ifaceName rxBytes rxPackets txBytes txPackets
	for _, line := range strings.Split(ifaceOut, "\n") {
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		rx, err1 := strconv.ParseInt(f[2], 10, 64)
		tx, err2 := strconv.ParseInt(f[4], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		name := f[1]
		usage.Ifaces = append(usage.Ifaces, IfaceStat{Name: name, Rx: rx, Tx: tx})
		switch {
		case strings.HasPrefix(name, "wlan") || strings.HasPrefix(name, "wifi") || strings.HasPrefix(name, "p2p"):
			usage.WifiRx += rx
			usage.WifiTx += tx
		case strings.HasPrefix(name, "rmnet") || strings.HasPrefix(name, "ccmni") || strings.HasPrefix(name, "v4-"):
			usage.MobRx += rx
			usage.MobTx += tx
		}
		usage.TotalRx += rx
		usage.TotalTx += tx
	}
	sort.SliceStable(usage.Ifaces, func(i, j int) bool {
		return usage.Ifaces[i].Rx+usage.Ifaces[i].Tx > usage.Ifaces[j].Rx+usage.Ifaces[j].Tx
	})

	// uid：uid rxBytes rxPackets txBytes txPackets
	for _, line := range strings.Split(uidsOut, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		uid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		rx, err1 := strconv.ParseInt(f[1], 10, 64)
		tx, err2 := strconv.ParseInt(f[3], 10, 64)
		if err1 != nil || err2 != nil || (rx == 0 && tx == 0) {
			continue
		}
		// 999 开头的是隔离进程（isolated uid），归到基础 uid 方便看
		base := uid
		if uid >= 900000 {
			base = uid - 900000
		}
		usage.UIDs = append(usage.UIDs, UIDTraffic{UID: uid, Rx: rx, Tx: tx, Name: "uid " + strconv.Itoa(base)})
	}
	sort.SliceStable(usage.UIDs, func(i, j int) bool {
		return usage.UIDs[i].Rx+usage.UIDs[i].Tx > usage.UIDs[j].Rx+usage.UIDs[j].Tx
	})
	return usage, nil
}

// UIDPackages 用 pm list packages -U 建 uid → 包名 的映射。
func (a *ADB) UIDPackages(ctx context.Context) (map[int]string, error) {
	out, err := a.Shell(ctx, "pm list packages -U --user 0 2>/dev/null")
	if err != nil && strings.TrimSpace(out) == "" {
		return nil, err
	}
	res := map[int]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "package:") {
			continue
		}
		body := strings.TrimPrefix(line, "package:")
		pkg, uidStr, found := strings.Cut(body, " uid:")
		if !found {
			continue
		}
		uid, err := strconv.Atoi(strings.TrimSpace(uidStr))
		if err != nil {
			continue
		}
		if _, dup := res[uid]; !dup {
			res[uid] = strings.TrimSpace(pkg)
		}
	}
	return res, nil
}

type netstatsError struct{}

func (netstatsError) Error() string {
	return "这台手机没有暴露 per-app 流量（dumpsys netstats 里缺少 BPF 统计），只能显示网卡总量"
}

var errNetstatsUnavailable = netstatsError{}
