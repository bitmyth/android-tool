package adb

import (
	"context"
	"testing"
)

func TestLooksLikeImage(t *testing.T) {
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	png := []byte{0x89, 'P', 'N', 'G', 0x0D}
	cases := []struct {
		name string
		in   []byte
		want bool
	}{
		{"jpeg", jpeg, true},
		{"png", png, true},
		{"错误输出", []byte("Error while accessing provider:media"), false},
		{"空", nil, false},
		{"太短", []byte{0xFF, 0xD8}, false},
	}
	for _, c := range cases {
		if got := looksLikeImage(c.in); got != c.want {
			t.Fatalf("%s: looksLikeImage() = %v，期望 %v", c.name, got, c.want)
		}
	}
}

func TestVideoThumbRejectsInvalidID(t *testing.T) {
	a := &ADB{}
	if _, err := a.VideoThumb(context.Background(), "", 0); err == nil {
		t.Fatal("id<=0 应当直接报错，不该去调 adb")
	}
	if _, err := a.VideoThumb(context.Background(), "", -3); err == nil {
		t.Fatal("负 id 应当直接报错")
	}
}
