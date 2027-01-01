package adb

import (
	"bufio"
	"context"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// LogEntry 是 logcat threadtime 格式解析后的一条日志。
type LogEntry struct {
	Time  string `json:"time"`  // MM-DD HH:MM:SS.mmm
	PID   string `json:"pid"`   //
	TID   string `json:"tid"`   //
	Level string `json:"level"` // V/D/I/W/E/F/A/S
	Tag   string `json:"tag"`   //
	Msg   string `json:"msg"`   //
	Raw   string `json:"raw"`   // 解析失败时保留原始行
}

// LogBuffer 描述一个 logcat 环形缓冲区。
type LogBuffer struct {
	Name     string `json:"name"`
	Size     string `json:"size"`     // 例如 2 MiB
	Used     string `json:"used"`     // 例如 1 MiB consumed
	Readable string `json:"readable"` // 例如 10 MiB readable
}

// LogFilter 是一次 logcat 的过滤条件。
type LogFilter struct {
	Buffer string // main/system/crash/events/radio/kernel/all
	Level  string // 最低级别 V/D/I/W/E/F
	Tag    string // 标签（精确匹配，可选）
}

var (
	logLineRe   = regexp.MustCompile(`^(\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}\.\d+)\s+(\d+)\s+(\d+)\s+([VDIWEFAS])\s+([^:]*?)\s*:\s?(.*)$`)
	logBufferRe = regexp.MustCompile(`^(\w+): ring buffer is ([\d.]+\s*\w+) \(([^)]*)\), max entry`)
)

// logLevelOK 校验过滤级别，非法值退回 V（不过滤）。
func logLevelOK(l string) string {
	l = strings.ToUpper(strings.TrimSpace(l))
	switch l {
	case "V", "D", "I", "W", "E", "F":
		return l
	}
	return "V"
}

// logBufferOK 校验缓冲区名，防止把奇怪参数拼进命令行。
func logBufferOK(b string) string {
	b = strings.ToLower(strings.TrimSpace(b))
	switch b {
	case "main", "system", "crash", "events", "radio", "kernel", "all", "default", "security", "stats":
		return b
	}
	return "main"
}

// args 拼出 logcat 参数；tail 为 -d 快照条数，0 表示实时流。
func (f LogFilter) args(tail int) []string {
	buf := logBufferOK(f.Buffer)
	level := logLevelOK(f.Level)
	args := []string{"logcat", "-v", "threadtime", "-b", buf}
	if tail > 0 {
		args = append(args, "-d", "-t", strconv.Itoa(tail))
	} else {
		// 实时流只从当前时刻开始，否则会先把整个缓冲区（上万行）灌给前端
		args = append(args, "-T", "1")
	}
	// 指定 tag 时只保留该 tag，否则用 *:<level> 做全局最低级别过滤
	if tag := strings.TrimSpace(f.Tag); tag != "" {
		args = append(args, "-s", tag+":"+level)
	} else if level != "V" {
		args = append(args, "*:"+level)
	}
	return args
}

// ParseLogLine 解析一行 threadtime 日志；分节标记（--------- beginning of main）返回 false。
func ParseLogLine(line string) (LogEntry, bool) {
	line = strings.TrimRight(line, "\r")
	if line == "" || strings.HasPrefix(line, "---------") || strings.HasPrefix(line, "logcat:") {
		return LogEntry{}, false
	}
	m := logLineRe.FindStringSubmatch(line)
	if m == nil {
		return LogEntry{Msg: line, Raw: line}, true
	}
	return LogEntry{Time: m[1], PID: m[2], TID: m[3], Level: m[4], Tag: strings.TrimSpace(m[5]), Msg: m[6]}, true
}

// LogcatBuffers 读取 logcat -g，列出设备上实际存在的缓冲区。
func (a *ADB) LogcatBuffers(ctx context.Context) ([]LogBuffer, error) {
	out, err := a.Shell(ctx, "logcat -g")
	if err != nil {
		return nil, err
	}
	var list []LogBuffer
	for _, line := range strings.Split(out, "\n") {
		if m := logBufferRe.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			list = append(list, LogBuffer{Name: m[1], Size: strings.TrimSpace(m[2]), Used: strings.TrimSpace(m[3])})
		}
	}
	// 第二遍补 readable，格式为 "1 MiB consumed, 10 MiB readable"
	for i := range list {
		if parts := strings.Split(list[i].Used, ","); len(parts) == 2 {
			readable := strings.TrimSpace(parts[1])
			readable = strings.TrimSuffix(readable, " readable")
			list[i].Readable = readable
			list[i].Used = strings.TrimSuffix(strings.TrimSpace(parts[0]), " consumed")
		}
	}
	return list, nil
}

// LogcatBufferProbe 探测某个缓冲区能否读取（有的设备没有 events/radio 等缓冲区）。
func (a *ADB) LogcatBufferProbe(ctx context.Context, name string) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := a.Shell(ctx, "logcat -b "+logBufferOK(name)+" -d -t 1")
	if err != nil {
		return false
	}
	// 完全没有输出的缓冲区（如 kernel）也没法看，视为不可用
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(strings.TrimSpace(line), "---------") {
			return true
		}
	}
	return false
}

// LogcatSnapshot 取最近 tail 条日志，q 非空时按子串（忽略大小写）过滤。
func (a *ADB) LogcatSnapshot(ctx context.Context, f LogFilter, tail int, q string) ([]LogEntry, error) {
	if tail <= 0 || tail > 5000 {
		tail = 500
	}
	// -t 取的是过滤后的最后 N 条，关键词过滤会导致结果不满 N 条，所以多取一些
	fetch := tail
	if strings.TrimSpace(q) != "" {
		fetch = tail * 8
		if fetch > 20000 {
			fetch = 20000
		}
	}
	out, err := a.Shell(ctx, strings.Join(f.args(fetch), " "))
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	entries := make([]LogEntry, 0, tail)
	for _, line := range strings.Split(out, "\n") {
		e, ok := ParseLogLine(line)
		if !ok {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(e.Tag+" "+e.Msg), needle) {
			continue
		}
		entries = append(entries, e)
	}
	if len(entries) > tail {
		entries = entries[len(entries)-tail:]
	}
	return entries, nil
}

// LogcatStream 打开实时日志流（调用方负责 Close）。
func (a *ADB) LogcatStream(ctx context.Context, f LogFilter) (io.ReadCloser, error) {
	return a.ExecOut(ctx, strings.Join(f.args(0), " "))
}

// ClearLogs 清空指定缓冲区（-b all 会清掉全部）。
func (a *ADB) ClearLogs(ctx context.Context, buffer string) error {
	_, err := a.Shell(ctx, "logcat -b "+logBufferOK(buffer)+" -c")
	return err
}

// ScanLogStream 逐行读取日志流并回调解析结果，直到流结束或 ctx 取消。
func ScanLogStream(ctx context.Context, r io.Reader, onEntry func(LogEntry)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20) // 单行最大 1MB，避免长堆栈被截断
	for sc.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e, ok := ParseLogLine(sc.Text()); ok {
			onEntry(e)
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return ctx.Err()
}
