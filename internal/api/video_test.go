package api

import "testing"

func TestParseRange(t *testing.T) {
	const size = 1000
	cases := []struct {
		hdr        string
		start, end int64
		ok         bool
	}{
		{"bytes=0-99", 0, 99, true},
		{"bytes=500-", 500, 999, true},
		{"bytes=900-2000", 900, 999, true}, // 超出长度要夹到末尾
		{"bytes=0-0", 0, 0, true},
		{"bytes=-100", 0, 0, false}, // 后缀范围不处理，回退整段
		{"", 0, 0, false},
		{"bytes=abc-10", 0, 0, false},
		{"bytes=800-100", 0, 0, false}, // start > end
	}
	for _, c := range cases {
		start, end, ok := parseRange(c.hdr, size)
		if ok != c.ok || (ok && (start != c.start || end != c.end)) {
			t.Fatalf("parseRange(%q) = (%d,%d,%v)，期望 (%d,%d,%v)", c.hdr, start, end, ok, c.start, c.end, c.ok)
		}
	}
	if _, _, ok := parseRange("bytes=0-99", 0); ok {
		t.Fatalf("长度未知时不应返回 206")
	}
}
