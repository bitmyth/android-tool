package api

import (
	"net/http"
	"sort"
	"time"

	"androidtool/internal/adb"
)

type uidMapEntry struct {
	at  time.Time
	uid map[int]string
}

// handleNetUsage 返回自开机以来的流量：网卡总量 + 按应用排行。
func (s *Server) handleNetUsage(w http.ResponseWriter, r *http.Request) {
	usage, err := s.adb.NetStats(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取流量失败："+err.Error())
		return
	}

	// uid → 包名 的映射缓存 5 分钟，省掉每次翻页都 pm list
	s.uidMu.Lock()
	ent := s.uidCache
	s.uidMu.Unlock()
	if ent.at.IsZero() || time.Since(ent.at) > 5*time.Minute {
		if m, err := s.adb.UIDPackages(r.Context()); err == nil {
			ent = uidMapEntry{at: time.Now(), uid: m}
			s.uidMu.Lock()
			s.uidCache = ent
			s.uidMu.Unlock()
		}
	}

	// 把 isolated uid 合并到基础 uid（同一应用的多进程合并成一行）
	merged := map[int]*adb.UIDTraffic{}
	for _, u := range usage.UIDs {
		base := u.UID
		if base >= 900000 {
			base -= 900000
		}
		if cur, ok := merged[base]; ok {
			cur.Rx += u.Rx
			cur.Tx += u.Tx
			continue
		}
		cp := u
		cp.UID = base
		merged[base] = &cp
	}
	list := make([]adb.UIDTraffic, 0, len(merged))
	for _, u := range merged {
		if pkg, ok := ent.uid[u.UID]; ok {
			u.Package = pkg
			u.Name = pkg
		}
		list = append(list, *u)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Rx+list[i].Tx > list[j].Rx+list[j].Tx })

	writeJSON(w, map[string]any{
		"ifaces":      usage.Ifaces,
		"wifiRx":      usage.WifiRx,
		"wifiTx":      usage.WifiTx,
		"mobileRx":    usage.MobRx,
		"mobileTx":    usage.MobTx,
		"totalRx":     usage.TotalRx,
		"totalTx":     usage.TotalTx,
		"apps":        list,
		"appCount":    len(list),
		"collectedAt": time.Now().Format(time.RFC3339),
	})
}
