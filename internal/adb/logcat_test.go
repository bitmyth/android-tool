package adb

import (
	"context"
	"strings"
	"testing"
)

func TestParseLogLine(t *testing.T) {
	cases := []struct {
		in    string
		ok    bool
		level string
		tag   string
		msg   string
	}{
		{
			in:    "01-01 21:19:56.598  3262  4602 D libsensor-boledalgo: brightness:362,R:304.7",
			ok:    true,
			level: "D",
			tag:   "libsensor-boledalgo",
			msg:   "brightness:362,R:304.7",
		},
		{
			in:    "01-01 21:19:55.547  2533  4675 D ExternalInterface: setUidState, uid = 10384 allow = false",
			ok:    true,
			level: "D",
			tag:   "ExternalInterface",
			msg:   "setUidState, uid = 10384 allow = false",
		},
		{
			in:    "01-01 21:19:50.560 29046 29046 I auditd  : type=1400 audit(0.0:4484115): avc:  denied  { read }",
			ok:    true,
			level: "I",
			tag:   "auditd",
			msg:   "type=1400 audit(0.0:4484115): avc:  denied  { read }",
		},
		{in: "--------- beginning of main", ok: false},
		{in: "", ok: false},
		{in: "logcat: Unknown -b buffer 'nope'.", ok: false},
	}
	for _, c := range cases {
		e, ok := ParseLogLine(c.in)
		if ok != c.ok {
			t.Fatalf("%q: ok=%v want %v", c.in, ok, c.ok)
		}
		if !ok {
			continue
		}
		if e.Level != c.level || e.Tag != c.tag || e.Msg != c.msg {
			t.Fatalf("%q: got level=%q tag=%q msg=%q", c.in, e.Level, e.Tag, e.Msg)
		}
	}
}

func TestParseLogLineFallback(t *testing.T) {
	// 不带时间戳的分节标记直接跳过
	if _, ok := ParseLogLine("--------- beginning of main"); ok {
		t.Fatal("分节标记不应被当成日志")
	}
	// 完全不符合 threadtime 的行保留原文，防止丢内容
	e, ok := ParseLogLine("some free-form kernel line")
	if !ok || e.Raw != "some free-form kernel line" || e.Msg != "some free-form kernel line" {
		t.Fatalf("兜底行处理不对：%+v", e)
	}
}

func TestLogFilterArgs(t *testing.T) {
	cases := []struct {
		f    LogFilter
		tail int
		want string
	}{
		{LogFilter{Buffer: "main", Level: "V"}, 500, "logcat -v threadtime -b main -d -t 500"},
		{LogFilter{Buffer: "crash", Level: "E"}, 0, "logcat -v threadtime -b crash -T 1 *:E"},
		{LogFilter{Buffer: "system", Level: "W", Tag: "ActivityManager"}, 100, "logcat -v threadtime -b system -d -t 100 -s ActivityManager:W"},
		// 非法输入要退回安全默认值
		{LogFilter{Buffer: "main; rm -rf /", Level: "X"}, 10, "logcat -v threadtime -b main -d -t 10"},
	}
	for _, c := range cases {
		got := strings.Join(c.f.args(c.tail), " ")
		if got != c.want {
			t.Fatalf("got %q want %q", got, c.want)
		}
	}
}

func TestLogBufferParse(t *testing.T) {
	out := `main: ring buffer is 2 MiB (1 MiB consumed, 10 MiB readable), max entry is 5120 B, max payload is 4068 B
system: ring buffer is 2 MiB (1 MiB consumed, 9 MiB readable), max entry is 5120 B, max payload is 4068 B
kernel: ring buffer is 2 MiB (0 B consumed, 0 B readable), max entry is 5120 B, max payload is 4068 B
`
	var list []LogBuffer
	for _, line := range strings.Split(out, "\n") {
		if m := logBufferRe.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			list = append(list, LogBuffer{Name: m[1], Size: strings.TrimSpace(m[2]), Used: strings.TrimSpace(m[3])})
		}
	}
	if len(list) != 3 {
		t.Fatalf("解析到 %d 个缓冲区", len(list))
	}
	if list[0].Name != "main" || list[0].Size != "2 MiB" || !strings.Contains(list[0].Used, "10 MiB readable") {
		t.Fatalf("main 解析不对：%+v", list[0])
	}
	if list[2].Name != "kernel" || !strings.Contains(list[2].Used, "0 B readable") {
		t.Fatalf("kernel 解析不对：%+v", list[2])
	}
}

func TestScanLogStream(t *testing.T) {
	in := "--------- beginning of main\n01-01 21:19:56.598  3262  4602 D tag: hello\n\n01-01 21:19:56.600  3262  4602 E tag: oops\n"
	var got []LogEntry
	if err := ScanLogStream(context.Background(), strings.NewReader(in), func(e LogEntry) { got = append(got, e) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Level != "E" || got[1].Msg != "oops" {
		t.Fatalf("scan 结果不对：%+v", got)
	}
}
