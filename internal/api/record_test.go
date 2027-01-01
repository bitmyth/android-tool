package api

import (
	"strings"
	"testing"
	"time"
)

func TestRecorderScript(t *testing.T) {
	r := &recorder{}
	r.start("abc", 1080, 2400)
	r.add("input tap 540 1200")
	r.mu.Lock()
	r.lastAt = time.Now().Add(-1500 * time.Millisecond) // 伪造 1.5 秒间隔
	r.mu.Unlock()
	r.add("input keyevent KEYCODE_BACK")
	r.stop()

	text := r.script()
	want := []string{
		"#!/bin/sh",
		"# 设备: abc",
		"# 分辨率: 1080x2400",
		"adb shell input tap 540 1200",
		"sleep 1.5",
		"adb shell input keyevent KEYCODE_BACK",
	}
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Fatalf("脚本缺少 %q:\n%s", w, text)
		}
	}
	if r.snapshot(0).Steps != 2 {
		t.Fatalf("操作数应为 2，实际 %d", r.snapshot(0).Steps)
	}
}

func TestRecorderInactiveIgnores(t *testing.T) {
	r := &recorder{}
	r.add("input tap 1 2")
	if len(r.snapshot(0).Lines) != 0 {
		t.Fatal("未开始录制时不应记录")
	}
}

func TestRecorderSnapshotSince(t *testing.T) {
	r := &recorder{}
	r.start("s", 0, 0)
	r.add("input tap 1 1")
	r.add("input tap 2 2")
	st := r.snapshot(1)
	if st.Total != 2 || len(st.Lines) != 1 || st.Lines[0] != "input tap 2 2" {
		t.Fatalf("增量快照不对: %+v", st)
	}
}

func TestNormalizeStep(t *testing.T) {
	cases := []struct {
		line string
		kind string
		want string
	}{
		{"", "skip", ""},
		{"# 注释", "skip", ""},
		{"#!/bin/sh", "skip", ""},
		{"adb shell input tap 540 1200", "cmd", "input tap 540 1200"},
		{"input swipe 1 2 3 4 300", "cmd", "input swipe 1 2 3 4 300"},
		{"input text 'hello%sworld'", "cmd", "input text 'hello%sworld'"},
		{"adb -s abc input keyevent KEYCODE_HOME", "cmd", "input keyevent KEYCODE_HOME"},
		{"input tap 1 2; rm -rf /", "skip", ""},
		{"input tap 1 2 | sh", "skip", ""},
		{"rm -rf /", "skip", ""},
		{"sh -c 'id'", "skip", ""},
	}
	for _, c := range cases {
		kind, val, _ := normalizeStep(c.line)
		if kind != c.kind || val != c.want {
			t.Fatalf("%q → kind=%s val=%q，期望 kind=%s val=%q", c.line, kind, val, c.kind, c.want)
		}
	}
	kind, _, arg := normalizeStep("sleep 1.4")
	if kind != "sleep" || arg != 1.4 {
		t.Fatalf("sleep 行解析错误: kind=%s arg=%v", kind, arg)
	}
}

func TestSanitizeScriptName(t *testing.T) {
	cases := map[string]string{
		"我的脚本":          "record",
		"record-2027":   "record-2027",
		"../../etc/pwd": ".._.._etc_pwd",
		"a.sh":          "a",
		"":              "record",
	}
	for in, want := range cases {
		if got := sanitizeScriptName(in); got != want {
			t.Fatalf("sanitizeScriptName(%q)=%q want %q", in, got, want)
		}
	}
}
