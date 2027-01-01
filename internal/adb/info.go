package adb

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// KV 是保持顺序的属性键值对，方便前端直接渲染。
type KV struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Battery 是电池状态。
type Battery struct {
	Level       int    `json:"level"`
	Scale       int    `json:"scale"`
	Status      int    `json:"status"`
	StatusText  string `json:"statusText"`
	Health      int    `json:"health"`
	HealthText  string `json:"healthText"`
	Temperature int    `json:"temperature"` // 0.1 摄氏度
	Voltage     int    `json:"voltage"`     // mV
	AC          bool   `json:"ac"`
	USB         bool   `json:"usb"`
	Wireless    bool   `json:"wireless"`
}

// Storage 是一个挂载点容量。
type Storage struct {
	Mount      string `json:"mount"`
	TotalKB    int64  `json:"totalKb"`
	UsedKB     int64  `json:"usedKb"`
	AvailKB    int64  `json:"availKb"`
	UsePercent int    `json:"usePercent"`
}

// Memory 是内存占用（KB）。
type Memory struct {
	TotalKB     int64 `json:"totalKb"`
	AvailableKB int64 `json:"availableKb"`
	FreeKB      int64 `json:"freeKb"`
	UsedKB      int64 `json:"usedKb"`
}

// Screen 是屏幕参数。
type Screen struct {
	Size       string `json:"size"`
	Override   string `json:"override,omitempty"`
	Density    string `json:"density"`
	Resolution string `json:"resolution"`
}

// Info 汇总一台设备的系统信息。
type Info struct {
	Serial      string            `json:"serial"`
	Online      bool              `json:"online"`
	Props       []KV              `json:"props"`
	PropMap     map[string]string `json:"propMap"`
	Battery     Battery           `json:"battery"`
	Storage     []Storage         `json:"storage"`
	Memory      Memory            `json:"memory"`
	Screen      Screen            `json:"screen"`
	Uptime      string            `json:"uptime"`
	UptimeSec   int64             `json:"uptimeSec"`
	CPU         string            `json:"cpu"`
	CPUCores    int               `json:"cpuCores"`
	AndroidID   string            `json:"androidId"`
	SmsCount    int               `json:"smsCount"`
	PhotoCount  int               `json:"photoCount"`
	CollectedAt string            `json:"collectedAt"`
}

// 希望优先展示的系统属性，按重要性排序。
var priorityProps = []string{
	"ro.product.brand",
	"ro.product.marketname",
	"ro.product.model",
	"ro.product.manufacturer",
	"ro.product.device",
	"ro.product.name",
	"ro.build.version.release",
	"ro.build.version.sdk",
	"ro.build.version.incremental",
	"ro.build.version.security_patch",
	"ro.build.display.id",
	"ro.build.type",
	"ro.build.tags",
	"ro.build.date",
	"ro.build.fingerprint",
	"ro.miui.ui.version.name",
	"ro.build.version.emui",
	"ro.serialno",
	"ro.product.cpu.abi",
	"ro.product.cpu.abilist",
	"ro.board.platform",
	"ro.hardware",
	"persist.sys.timezone",
	"ro.product.locale",
	"gsm.sim.operator.alpha",
	"gsm.operator.alpha",
}

// SystemInfo 采集设备系统信息。
func (a *ADB) SystemInfo(ctx context.Context) (*Info, error) {
	a.mu.RLock()
	serial := a.serial
	a.mu.RUnlock()
	if serial == "" {
		s, err := a.resolve(ctx)
		if err != nil {
			return nil, err
		}
		serial = s
	}

	info := &Info{Serial: serial, CollectedAt: time.Now().Format(time.RFC3339)}
	info.Online = true

	// 属性表
	if out, err := a.Shell(ctx, "getprop"); err == nil {
		info.PropMap = parseProps(out)
	}
	if info.PropMap == nil {
		info.PropMap = map[string]string{}
	}
	for _, k := range priorityProps {
		if v, ok := info.PropMap[k]; ok && v != "" {
			info.Props = append(info.Props, KV{Key: k, Value: v})
		}
	}

	// 电池
	if out, err := a.Shell(ctx, "dumpsys battery"); err == nil {
		info.Battery = parseBattery(out)
	}

	// 存储
	if out, err := a.Shell(ctx, "df -k /data /storage/emulated/0 2>/dev/null"); err == nil {
		info.Storage = parseDf(out)
	}
	if len(info.Storage) == 0 {
		if out, err := a.Shell(ctx, "df -k"); err == nil {
			info.Storage = parseDf(out)
		}
	}

	// 内存
	if out, err := a.Shell(ctx, "cat /proc/meminfo"); err == nil {
		info.Memory = parseMeminfo(out)
		info.Memory.UsedKB = info.Memory.TotalKB - info.Memory.AvailableKB
	}

	// 屏幕
	if out, err := a.Shell(ctx, "wm size"); err == nil {
		lines := strings.Split(strings.TrimSpace(out), "\n")
		for i, line := range lines {
			line = strings.TrimSpace(line)
			v := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "Physical size:"), "Override size:"))
			if i == 0 {
				info.Screen.Size = v
			} else if len(line) > 0 {
				info.Screen.Override = v
			}
		}
		info.Screen.Resolution = info.Screen.Size
		if info.Screen.Override != "" {
			info.Screen.Resolution = info.Screen.Override
		}
	}
	if out, err := a.Shell(ctx, "wm density"); err == nil {
		d := strings.TrimSpace(firstLine(out))
		info.Screen.Density = strings.TrimSpace(strings.TrimPrefix(d, "Physical density:"))
	}

	// 运行时长
	if out, err := a.Shell(ctx, "cat /proc/uptime"); err == nil {
		fields := strings.Fields(out)
		if len(fields) > 0 {
			if sec, err := strconv.ParseFloat(fields[0], 64); err == nil {
				info.UptimeSec = int64(sec)
				info.Uptime = humanDuration(time.Duration(sec) * time.Second)
			}
		}
	}

	// CPU
	if out, err := a.Shell(ctx, "cat /proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "processor") {
				info.CPUCores++
			}
			if info.CPU == "" {
				for _, key := range []string{"Hardware", "model name", "Processor"} {
					if strings.HasPrefix(line, key) {
						info.CPU = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, key), ":"))
					}
				}
			}
		}
	}
	if info.CPU == "" {
		info.CPU = info.PropMap["ro.board.platform"]
	}

	// Android ID
	if out, err := a.Shell(ctx, "settings get secure android_id"); err == nil {
		info.AndroidID = strings.TrimSpace(firstLine(out))
	}

	return info, nil
}

func parseBattery(out string) Battery {
	b := Battery{Scale: 100}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "level":
			b.Level = parseInt(v)
		case "scale":
			b.Scale = parseInt(v)
		case "status":
			b.Status = parseInt(v)
		case "health":
			b.Health = parseInt(v)
		case "temperature":
			b.Temperature = parseInt(v)
		case "voltage":
			b.Voltage = parseInt(v)
		case "AC powered":
			b.AC = v == "true"
		case "USB powered":
			b.USB = v == "true"
		case "Wireless powered":
			b.Wireless = v == "true"
		}
	}
	switch b.Status {
	case 1:
		b.StatusText = "未知"
	case 2:
		b.StatusText = "充电中"
	case 3:
		b.StatusText = "放电中"
	case 4:
		b.StatusText = "未充电"
	case 5:
		b.StatusText = "已充满"
	}
	switch b.Health {
	case 1:
		b.HealthText = "未知"
	case 2:
		b.HealthText = "良好"
	case 3:
		b.HealthText = "过热"
	case 4:
		b.HealthText = "损坏"
	case 5:
		b.HealthText = "过压"
	case 6:
		b.HealthText = "未指定故障"
	case 7:
		b.HealthText = "过冷"
	}
	return b
}

func parseDf(out string) []Storage {
	var list []Storage
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 || fields[0] == "Filesystem" {
			continue
		}
		mount := fields[len(fields)-1]
		total, _ := strconv.ParseInt(fields[1], 10, 64)
		used, _ := strconv.ParseInt(fields[2], 10, 64)
		avail, _ := strconv.ParseInt(fields[3], 10, 64)
		if total <= 0 || seen[mount] {
			continue
		}
		seen[mount] = true
		list = append(list, Storage{
			Mount:      mount,
			TotalKB:    total,
			UsedKB:     used,
			AvailKB:    avail,
			UsePercent: int(float64(used) / float64(total) * 100),
		})
	}
	return list
}

func parseMeminfo(out string) Memory {
	var m Memory
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		v, _ := strconv.ParseInt(fields[1], 10, 64)
		switch key {
		case "MemTotal":
			m.TotalKB = v
		case "MemFree":
			m.FreeKB = v
		case "MemAvailable":
			m.AvailableKB = v
		}
	}
	if m.AvailableKB == 0 {
		m.AvailableKB = m.FreeKB
	}
	return m
}

func humanDuration(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%d 天 %d 小时", days, hours)
	}
	if hours > 0 {
		return fmt.Sprintf("%d 小时 %d 分", hours, mins)
	}
	return fmt.Sprintf("%d 分钟", mins)
}

// Screenshot 抓取当前屏幕截图（PNG 字节流）。
func (a *ADB) Screenshot(ctx context.Context) ([]byte, error) {
	rc, err := a.ExecOut(ctx, "screencap -p")
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	buf := make([]byte, 0, 1<<20)
	tmp := make([]byte, 1<<16)
	for {
		n, err := rc.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			if n == 0 {
				break
			}
		}
	}
	if len(buf) < 8 {
		return nil, fmt.Errorf("截屏数据为空")
	}
	return buf, nil
}
