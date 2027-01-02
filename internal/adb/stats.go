package adb

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ThermalZone 是一路温度传感器读数。
type ThermalZone struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"` // 摄氏度
	Kind  string  `json:"kind"`  // battery / cpu / skin / 其他
}

// ProcStat 是 top 里的一行进程占用。
type ProcStat struct {
	PID   int     `json:"pid"`
	Name  string  `json:"name"`
	CPU   float64 `json:"cpu"`   // %CPU
	MemKB int64   `json:"memKb"` // RES（取自 %MEM × 总内存更可靠，这里直接记 %MEM 换算）
	Mem   float64 `json:"mem"`   // %MEM
}

// Stats 是一次实时性能采样。
type Stats struct {
	Battery       Battery       `json:"battery"`
	Memory        Memory        `json:"memory"`
	MemPercent    float64       `json:"memPercent"`
	CPUPercent    float64       `json:"cpuPercent"`
	Cores         []float64     `json:"cores"`
	Load1         float64       `json:"load1"`
	Load5         float64       `json:"load5"`
	Load15        float64       `json:"load15"`
	UptimeSec     int64         `json:"uptimeSec"`
	Uptime        string        `json:"uptime"`
	ThermalStatus int           `json:"thermalStatus"`
	Thermal       []ThermalZone `json:"thermal"`
	Processes     []ProcStat    `json:"processes"`
	Storage       []Storage     `json:"storage"`
	CollectedAt   string        `json:"collectedAt"`
}

var thermalRe = regexp.MustCompile(`Temperature\{mValue=([-0-9.]+), mType=(\d+), mName=([^,]+), mStatus=(\d+)\}`)

// Stats 采一次实时性能数据。各采集命令互相独立，并发跑，整体通常在 1 秒内返回。
func (a *ADB) Stats(ctx context.Context) (*Stats, error) {
	st := &Stats{}
	var wg sync.WaitGroup
	var mu sync.Mutex

	batteryOut, memOut, miscOut, cpuOut, topOut := "", "", "", "", ""
	run := func(dst *string, remote string) {
		defer wg.Done()
		if out, err := a.Shell(ctx, remote); err == nil {
			mu.Lock()
			*dst = out
			mu.Unlock()
		}
	}

	wg.Add(5)
	go run(&batteryOut, "dumpsys battery")
	go run(&memOut, "cat /proc/meminfo")
	go run(&miscOut, "cat /proc/loadavg; cat /proc/uptime; echo ___DF; df -k /data /storage/emulated/0 2>/dev/null; echo ___TH; dumpsys thermalservice 2>/dev/null | grep -E \"Thermal Status|Temperature\\{\"")
	go run(&cpuOut, "cat /proc/stat | grep '^cpu'; sleep 0.3; echo ---; cat /proc/stat | grep '^cpu'")
	go run(&topOut, "top -n 1 -b -m 8")
	wg.Wait()

	st.Battery = parseBattery(batteryOut)
	st.Memory = parseMeminfo(memOut)
	if st.Memory.TotalKB > 0 {
		st.Memory.UsedKB = st.Memory.TotalKB - st.Memory.AvailableKB
		st.MemPercent = float64(st.Memory.UsedKB) / float64(st.Memory.TotalKB) * 100
	}
	st.CPUPercent, st.Cores = parseCPUStat(cpuOut)
	st.Processes = parseTop(topOut)

	// 杂项用 ___DF / ___TH 两个占位符切开
	head, dfPart, thPart := splitSections(miscOut)
	if f := strings.Fields(head); len(f) >= 3 {
		st.Load1, _ = strconv.ParseFloat(f[0], 64)
		st.Load5, _ = strconv.ParseFloat(f[1], 64)
		st.Load15, _ = strconv.ParseFloat(f[2], 64)
	}
	// loadavg 后面跟 uptime：抓 head 里第一个带小数点的数（前面的 a/b、lastpid 都是整数或带斜杠）
	if f := strings.Fields(head); len(f) >= 4 {
		for _, tok := range f[3:] {
			if !strings.Contains(tok, ".") {
				continue
			}
			if sec, err := strconv.ParseFloat(tok, 64); err == nil {
				st.UptimeSec = int64(sec)
				st.Uptime = humanDuration(time.Duration(sec) * time.Second)
			}
			break
		}
	}
	st.Storage = parseDf(dfPart)
	st.Thermal, st.ThermalStatus = parseThermal(thPart)
	st.CollectedAt = time.Now().Format(time.RFC3339)
	return st, nil
}

// splitSections 把 loadavg / uptime / df / thermal 混在一起的一段输出裁开。
func splitSections(out string) (head, dfPart, thPart string) {
	parts := strings.SplitN(out, "___DF", 2)
	head = strings.Join(strings.Fields(parts[0]), " ")
	if len(parts) == 2 {
		rest := strings.SplitN(parts[1], "___TH", 2)
		dfPart = rest[0]
		if len(rest) == 2 {
			thPart = rest[1]
		}
	}
	// head 里是 /proc/loadavg 的三个数和 /proc/uptime 的第一个数
	return head, dfPart, thPart
}

// parseCPUStat 从两次 /proc/stat 采样算总体与每核占用率。
func parseCPUStat(out string) (float64, []float64) {
	groups := strings.Split(out, "---")
	if len(groups) != 2 {
		return 0, nil
	}
	first := sampleCPULines(groups[0])
	second := sampleCPULines(groups[1])
	total, _ := cpuUsage(first["cpu"], second["cpu"])
	var cores []float64
	for i := 0; ; i++ {
		key := "cpu" + strconv.Itoa(i)
		a, ok1 := first[key]
		b, ok2 := second[key]
		if !ok1 || !ok2 {
			break
		}
		pct, _ := cpuUsage(a, b)
		cores = append(cores, pct)
	}
	return total, cores
}

func sampleCPULines(out string) map[string][]float64 {
	res := map[string][]float64{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		nums := make([]float64, 0, len(f)-1)
		for _, x := range f[1:] {
			v, err := strconv.ParseFloat(x, 64)
			if err != nil {
				v = 0
			}
			nums = append(nums, v)
		}
		res[f[0]] = nums
	}
	return res
}

// cpuUsage 返回占用百分比与空闲比例。
func cpuUsage(a, b []float64) (float64, float64) {
	if len(a) != len(b) || len(a) < 5 {
		return 0, 0
	}
	var dTotal, dIdle float64
	for i := range a {
		dTotal += b[i] - a[i]
		if i == 3 || i == 4 { // idle + iowait 都算空闲
			dIdle += b[i] - a[i]
		}
	}
	if dTotal <= 0 {
		return 0, 0
	}
	return (1 - dIdle/dTotal) * 100, dIdle / dTotal * 100
}

// parseTop 解析 toybox top 的进程行。
// 列形如：PID USER PR NI VIRT RES SHR S [%CPU] %MEM TIME+ ARGS，其中状态字母和 %CPU 是两列，
// 所以从「连续两个小数 + 一个 mm:ss.cc」的位置定位 %CPU / %MEM / TIME+。
func parseTop(out string) []ProcStat {
	var list []ProcStat
	started := false
	isFloat := func(s string) bool {
		if s == "" {
			return false
		}
		_, err := strconv.ParseFloat(s, 64)
		return err == nil && strings.Contains(s, ".")
	}
	isTime := func(s string) bool { return strings.Contains(s, ":") && strings.Contains(s, ".") }
	for _, line := range strings.Split(out, "\n") {
		if !started {
			if strings.Contains(line, "%CPU") && strings.Contains(line, "PID") {
				started = true
			}
			continue
		}
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		cpu, mem, nameIdx := 0.0, 0.0, -1
		for i := 1; i+2 < len(f); i++ {
			if isFloat(f[i]) && isFloat(f[i+1]) && isTime(f[i+2]) {
				cpu, _ = strconv.ParseFloat(f[i], 64)
				mem, _ = strconv.ParseFloat(f[i+1], 64)
				nameIdx = i + 3
				break
			}
		}
		if nameIdx < 0 || nameIdx >= len(f) {
			continue
		}
		list = append(list, ProcStat{PID: pid, Name: truncate(strings.Join(f[nameIdx:], " "), 42), CPU: cpu, Mem: mem})
		if len(list) >= 8 {
			break
		}
	}
	return list
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// parseThermal 解析 thermalservice 的状态与温度列表，按温度从高到低排。
func parseThermal(out string) ([]ThermalZone, int) {
	status := 0
	if idx := strings.Index(out, "Thermal Status:"); idx >= 0 {
		field := strings.Fields(out[idx:])
		if len(field) >= 3 {
			status = parseInt(field[2])
		}
	}
	var list []ThermalZone
	seen := map[string]bool{}
	for _, m := range thermalRe.FindAllStringSubmatch(out, -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		name := strings.TrimSpace(m[3])
		if name == "" || seen[name] || v <= 0 || v > 120 {
			continue
		}
		seen[name] = true
		kind := "other"
		low := strings.ToLower(name)
		switch {
		case strings.Contains(low, "batt"):
			kind = "battery"
		case strings.Contains(low, "cpu") || strings.Contains(low, "gpu") || strings.Contains(low, "soc"):
			kind = "cpu"
		case strings.Contains(low, "skin") || strings.Contains(low, "disp") || strings.Contains(low, "usbc") || strings.Contains(low, "flash"):
			kind = "skin"
		}
		list = append(list, ThermalZone{Name: name, Value: v, Kind: kind})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Value > list[j].Value })
	if len(list) > 8 {
		list = list[:8]
	}
	return list, status
}
