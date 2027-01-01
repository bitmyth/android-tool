package adb

import "testing"

// 换设备后必须清掉上一台手机的照片缓存，否则列表会串。
func TestMediaStoreReset(t *testing.T) {
	m := &MediaStore{items: []MediaItem{{Path: "/sdcard/DCIM/a.jpg"}}}
	before := m.gen
	m.Reset()
	if got := m.Cached(); len(got) != 0 {
		t.Fatalf("Reset 后仍有缓存：%v", got)
	}
	if m.gen != before+1 {
		t.Fatalf("Reset 应让 gen 自增，got %d want %d", m.gen, before+1)
	}
}
