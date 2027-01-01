package api

import "testing"

func TestFormatField(t *testing.T) {
	cases := []struct{ kind, in, want string }{
		{"time", "1798800827755", "2027-01-01 18:53:47"},
		{"bool", "1", "是"},
		{"bool", "0", "否"},
		{"smstype", "1", "接收（1）"},
		{"calltype", "3", "未接（3）"},
		{"duration", "0", "未接通"},
		{"duration", "48", "48 秒"},
		{"duration", "125", "2 分 5 秒"},
		{"text", "NULL", ""},
		{"text", "10086", "10086"},
	}
	for _, c := range cases {
		if got := formatField(c.kind, c.in); got != c.want {
			t.Fatalf("formatField(%s,%q)=%q want %q", c.kind, c.in, got, c.want)
		}
	}
}

func TestHumanDuration(t *testing.T) {
	if got := humanDuration(22750); got != "6 小时 19 分" {
		t.Fatalf("humanDuration(22750)=%q", got)
	}
}

func TestBuildFieldsSplitsKnownAndExtra(t *testing.T) {
	raw := map[string]string{
		"_id":        "1893",
		"address":    "10086",
		"type":       "1",
		"date":       "1798800827755",
		"body":       "hello",
		"person":     "NULL",
		"sync_state": "2",
	}
	known, extra := buildFields(raw, smsFieldSpecs)
	// 已知字段只保留有值的：_id/address/date/type/body；person 是 NULL 被丢掉
	if len(known) != 5 {
		t.Fatalf("known=%d %v", len(known), known)
	}
	for _, f := range known {
		if f.Value == "" {
			t.Fatalf("空值字段不应出现: %+v", f)
		}
		if f.Key == "person" {
			t.Fatalf("NULL 字段不应出现: %+v", f)
		}
	}
	if len(extra) != 1 || extra[0].Key != "sync_state" || extra[0].Label != "sync_state" {
		t.Fatalf("extra=%v", extra)
	}
}
