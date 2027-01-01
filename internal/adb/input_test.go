package adb

import "testing"

func TestParseWMSize(t *testing.T) {
	cases := []struct {
		out      string
		wantW    int
		wantH    int
		nameNote string
	}{
		{"Physical size: 1440x3200\nOverride size: 1080x2400\n", 1080, 2400, "优先 Override"},
		{"Physical size: 1440x3200\n", 1440, 3200, "没有 Override 用 Physical"},
		{"Physical size: 1080x2400\nOverride size: 1080x2400\n", 1080, 2400, "两者相同"},
		{"", 0, 0, "空输出"},
		{"Physical size: unknown\n", 0, 0, "异常输出"},
	}
	for _, c := range cases {
		w, h := parseWMSize(c.out)
		if w != c.wantW || h != c.wantH {
			t.Fatalf("%s: got %dx%d want %dx%d", c.nameNote, w, h, c.wantW, c.wantH)
		}
	}
}

func TestIsASCII(t *testing.T) {
	if !IsASCII("hello world 123 !@#") {
		t.Fatal("ASCII 被判成非 ASCII")
	}
	for _, s := range []string{"你好", "emoji😀", "tab\there"} {
		if IsASCII(s) {
			t.Fatalf("%q 不该被判为 ASCII", s)
		}
	}
}

func TestClampUnit(t *testing.T) {
	cases := map[float64]float64{-1: 0, 0: 0, 0.5: 0.5, 1: 1, 2: 1}
	for in, want := range cases {
		if got := clampUnit(in); got != want {
			t.Fatalf("clampUnit(%v)=%v want %v", in, got, want)
		}
	}
}
