package adb

import (
	"strings"
	"testing"
)

// 真实设备上 `content query` 的输出：body 里带逗号、引号、换行都要能正确解析。
const smsFixture = `Row: 0 _id=7770, address=1069808355, date=1798777535647, type=1, read=0, body=【门头沟区】您已进入林区，严禁野外用火。
Row: 1 _id=7769, address=10001, date=1798770623696, type=1, read=1, body=尊敬的客户，您已成功充值50.00元，详情点击（http://a.189.cn/FnjNvu），感谢使用。
Row: 2 _id=7768, address=1068675090001068, date=1798769394481, type=2, read=0, body=第一行
第二行还在正文里
`

func TestParseContentRows(t *testing.T) {
	rows := ParseContentRows(smsFixture)
	if len(rows) != 3 {
		t.Fatalf("期望 3 行，实际 %d", len(rows))
	}
	if rows[0]["_id"] != "7770" {
		t.Errorf("第一行 _id 解析错误: %q", rows[0]["_id"])
	}
	if !strings.Contains(rows[0]["body"], "您已进入林区，严禁野外用火") {
		t.Errorf("body 解析错误: %q", rows[0]["body"])
	}
	if !strings.Contains(rows[1]["body"], "50.00") {
		t.Errorf("带逗号的 body 被截断: %q", rows[1]["body"])
	}
	if !strings.Contains(rows[2]["body"], "第二行还在正文里") {
		t.Errorf("多行 body 未合并: %q", rows[2]["body"])
	}
	if rows[2]["type"] != "2" {
		t.Errorf("多行 body 后面的字段解析错误: %v", rows[2])
	}
}

func TestParseContentRowsWithError(t *testing.T) {
	out := "Error while accessing provider:sms\njava.lang.SecurityException: Permission Denial"
	if rows := ParseContentRows(out); len(rows) != 0 {
		t.Fatalf("报错输出不应产生数据行，实际 %d 行", len(rows))
	}
}

func TestParseDF(t *testing.T) {
	out := `Filesystem       1K-blocks      Used Available Use% Mounted on
/dev/fuse        487371756 394900496  92340188  82% /storage/emulated
/dev/block/dm-54 487371756 394900496  92340188  82% /data/user/0
`
	list := parseDf(out)
	if len(list) != 2 {
		t.Fatalf("期望 2 个挂载点，实际 %d", len(list))
	}
	if list[0].Mount != "/storage/emulated" || list[0].TotalKB != 487371756 {
		t.Errorf("解析结果错误: %+v", list[0])
	}
	// 394900496 / 487371756 ≈ 81.02%，与 df 的向上取整（82%）略有差异
	if list[0].UsePercent != 81 {
		t.Errorf("使用率计算错误: %d", list[0].UsePercent)
	}
}

func TestParseProps(t *testing.T) {
	out := "[ro.product.model]: [24031PN0DC]\n[ro.build.version.release]: [16]\n"
	m := parseProps(out)
	if m["ro.product.model"] != "24031PN0DC" || m["ro.build.version.release"] != "16" {
		t.Fatalf("属性解析错误: %#v", m)
	}
}

func TestParseBattery(t *testing.T) {
	out := `Current Battery Service state:
  AC powered: false
  USB powered: true
  status: 2
  health: 2
  level: 81
  scale: 100
  voltage: 4168
  temperature: 269
`
	b := parseBattery(out)
	if b.Level != 81 || b.Status != 2 || b.StatusText != "充电中" || !b.USB || b.Temperature != 269 {
		t.Fatalf("电池解析错误: %+v", b)
	}
}

func TestShouldSkip(t *testing.T) {
	cases := map[string]bool{
		"/sdcard/DCIM/Camera/IMG_1.jpg":          false,
		"/sdcard/DCIM/.globalTrash/IMG_1.jpg":    true,
		"/sdcard/Android/data/com.x/cache/a.jpg": true,
		"/sdcard/Pictures/清凉谷/1.jpg":             false,
	}
	for p, want := range cases {
		if got := shouldSkip(p); got != want {
			t.Errorf("shouldSkip(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestParseLsLine(t *testing.T) {
	// 通过 ListDir 的输出解析逻辑验证：带空格的目录名也要完整保留
	entries := parseLsOutput(`total 339191
drwxrws---  3 u0_a234  media_rw      3452 2025-12-25 20:25 .7934039a
-rw-rw----  1 u0_a234  media_rw        36 2024-03-21 09:36 .DCIM_ID
drwxrws---  2 u0_a234  media_rw      3452 2024-02-04 21:04 My Photos 2024
`, "/sdcard")
	if len(entries) != 3 {
		t.Fatalf("期望 3 项（目录优先），实际 %d: %+v", len(entries), entries)
	}
	if entries[1].Name != "My Photos 2024" || !entries[1].Dir {
		t.Errorf("带空格的目录名解析错误: %+v", entries[1])
	}
	if entries[1].Path != "/sdcard/My Photos 2024" {
		t.Errorf("拼出的路径错误: %q", entries[1].Path)
	}
	if entries[2].Name != ".DCIM_ID" || entries[2].Dir || entries[2].Size != 36 {
		t.Errorf("文件解析错误: %+v", entries[2])
	}
}

func TestExportMessagesCSV(t *testing.T) {
	msgs := []Message{
		{Address: "10086", Date: 1798777535647, Type: 1, TypeText: "接收", Body: "含,逗号\n和换行"},
	}
	out := string(ExportMessagesCSV(msgs))
	if !strings.HasPrefix(out, "\xEF\xBB\xBF序号") {
		t.Errorf("CSV 缺少 BOM 或表头: %q", out[:20])
	}
	if !strings.Contains(out, `"含,逗号`) {
		t.Errorf("CSV 未转义逗号/换行: %q", out)
	}
}
