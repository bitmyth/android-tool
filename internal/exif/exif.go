// Package exif 解析 JPEG / PNG 中的 EXIF（TIFF 结构）信息，只依赖标准库。
// 目标是给「照片详情」提供尽可能完整的信息：拍摄参数、相机、时间、GPS 定位等。
package exif

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ErrNoExif 表示文件里没有可解析的 EXIF 数据。
var ErrNoExif = errors.New("没有找到 EXIF 信息")

// Tag 是一条已格式化的 EXIF 标签。
type Tag struct {
	Group string `json:"group"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// GPS 是解析出的定位信息。
type GPS struct {
	Latitude     float64
	Longitude    float64
	Altitude     float64
	HasAltitude  bool
	ImgDirection float64
	HasDirection bool
	Time         string // UTC 时间，形如 2026-01-01 10:00:00
}

// Result 是一条 EXIF 解析结果。
type Result struct {
	Tags        []Tag
	Width       int
	Height      int
	Orientation int
	GPS         *GPS
	values      map[uint16]string
	nums        map[uint16]float64
	all         map[uint16][]float64
}

// Parse 解析整份文件字节中的 EXIF。
func Parse(data []byte) (*Result, error) {
	tiff, err := extractTIFF(data)
	if err != nil {
		return nil, err
	}
	return parseTIFF(tiff)
}

// ---------- 容器解析 ----------

// extractTIFF 从 JPEG(APP1) 或 PNG(eXIf) 中取出 TIFF 数据段。
func extractTIFF(data []byte) ([]byte, error) {
	if len(data) > 4 && data[0] == 0xFF && data[1] == 0xD8 {
		return jpegExif(data)
	}
	if len(data) > 12 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' {
		return pngExif(data)
	}
	return nil, ErrNoExif
}

func jpegExif(data []byte) ([]byte, error) {
	i := 2
	for i+1 < len(data) {
		if data[i] != 0xFF {
			i++
			continue
		}
		marker := data[i+1]
		// 填充字节与无载荷标记
		if marker == 0xFF {
			i++
			continue
		}
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			i += 2
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // 图像数据开始，EXIF 不会再出现
			break
		}
		if i+4 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		if segLen < 2 || i+2+segLen > len(data) {
			break
		}
		seg := data[i+4 : i+2+segLen]
		if marker == 0xE1 && len(seg) >= 6 && string(seg[:6]) == "Exif\x00\x00" {
			return seg[6:], nil
		}
		i += 2 + segLen
	}
	return nil, ErrNoExif
}

func pngExif(data []byte) ([]byte, error) {
	i := 8 // 跳过 PNG 签名
	for i+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[i : i+4]))
		typ := string(data[i+4 : i+8])
		if length < 0 || i+12+length > len(data) {
			break
		}
		if typ == "eXIf" {
			return data[i+8 : i+8+length], nil
		}
		if typ == "IEND" {
			break
		}
		i += 12 + length
	}
	return nil, ErrNoExif
}

// ---------- TIFF / IFD 解析 ----------

const (
	groupIFD0 = iota
	groupExif
	groupGPS
)

type entry struct {
	id    uint16
	typ   uint16
	count uint32
	raw   []byte
}

func parseTIFF(t []byte) (*Result, error) {
	if len(t) < 8 {
		return nil, ErrNoExif
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return nil, ErrNoExif
	}
	if bo.Uint16(t[2:4]) != 42 {
		return nil, ErrNoExif
	}
	off := int(bo.Uint32(t[4:8]))
	if off <= 0 || off >= len(t) {
		return nil, ErrNoExif
	}

	res := &Result{values: map[uint16]string{}, nums: map[uint16]float64{}, all: map[uint16][]float64{}}

	ifd0, _, err := readIFD(t, off, bo)
	if err != nil {
		return nil, err
	}
	var exifOff, gpsOff int
	for _, e := range ifd0 {
		switch e.id {
		case 0x8769:
			exifOff = int(firstUint(e, bo))
		case 0x8825:
			gpsOff = int(firstUint(e, bo))
		}
		res.add(groupIFD0, e, bo)
	}
	if exifOff > 0 && exifOff < len(t) {
		if list, _, err := readIFD(t, exifOff, bo); err == nil {
			for _, e := range list {
				res.add(groupExif, e, bo)
			}
		}
	}
	if gpsOff > 0 && gpsOff < len(t) {
		if list, _, err := readIFD(t, gpsOff, bo); err == nil {
			for _, e := range list {
				res.add(groupGPS, e, bo)
			}
		}
	}

	res.finish()
	if len(res.Tags) == 0 {
		return nil, ErrNoExif
	}
	return res, nil
}

// readIFD 读取一个 IFD，返回条目与下一个 IFD 的偏移。
func readIFD(t []byte, off int, bo binary.ByteOrder) ([]entry, int, error) {
	if off < 0 || off+2 > len(t) {
		return nil, 0, ErrNoExif
	}
	n := int(bo.Uint16(t[off : off+2]))
	base := off + 2
	if n < 0 || base+n*12 > len(t) {
		return nil, 0, ErrNoExif
	}
	list := make([]entry, 0, n)
	for i := 0; i < n; i++ {
		p := base + i*12
		id := bo.Uint16(t[p : p+2])
		typ := bo.Uint16(t[p+2 : p+4])
		count := bo.Uint32(t[p+4 : p+8])
		size := typeSize(typ)
		if size == 0 || count == 0 {
			continue
		}
		total := int64(size) * int64(count)
		if total <= 0 || total > 1<<22 {
			continue
		}
		var raw []byte
		if total <= 4 {
			if p+8+int(total) > len(t) {
				continue
			}
			raw = t[p+8 : p+8+int(total)]
		} else {
			o := int(bo.Uint32(t[p+8 : p+12]))
			if o <= 0 || o+int(total) > len(t) {
				continue
			}
			raw = t[o : o+int(total)]
		}
		list = append(list, entry{id: id, typ: typ, count: count, raw: raw})
	}
	next := 0
	np := base + n*12
	if np+4 <= len(t) {
		next = int(bo.Uint32(t[np : np+4]))
	}
	return list, next, nil
}

func typeSize(typ uint16) int {
	switch typ {
	case 1, 2, 6, 7: // BYTE / ASCII / SBYTE / UNDEFINED
		return 1
	case 3, 8: // SHORT / SSHORT
		return 2
	case 4, 9, 11: // LONG / SLONG / FLOAT
		return 4
	case 5, 10, 12: // RATIONAL / SRATIONAL / DOUBLE
		return 8
	}
	return 0
}

// ---------- 值与标签 ----------

func (r *Result) add(group int, e entry, bo binary.ByteOrder) {
	// 子 IFD 指针不作为标签展示
	if e.id == 0x8769 || e.id == 0x8825 || e.id == 0xA005 {
		return
	}
	name, grp := tagName(group, e.id)
	val := r.formatEntry(e, bo)
	if e.id == 0x927C { // MakerNote
		val = fmt.Sprintf("厂商私有数据（%d 字节，未展开）", len(e.raw))
	}
	if val == "" {
		return
	}
	if _, dup := r.values[e.id]; dup {
		return
	}
	r.values[e.id] = val
	if vals := numbers(e, bo); len(vals) > 0 {
		r.all[e.id] = vals
		r.nums[e.id] = vals[0]
	}
	r.Tags = append(r.Tags, Tag{Group: grp, Name: name, Value: val})
}

func (r *Result) finish() {
	// 尺寸：优先 EXIF 像素尺寸，其次 IFD0 的图像尺寸
	if v, ok := r.nums[0xA002]; ok && v > 0 {
		r.Width = int(v)
	} else if v, ok := r.nums[0x0100]; ok && v > 0 {
		r.Width = int(v)
	}
	if v, ok := r.nums[0xA003]; ok && v > 0 {
		r.Height = int(v)
	} else if v, ok := r.nums[0x0101]; ok && v > 0 {
		r.Height = int(v)
	}
	if v, ok := r.nums[0x0112]; ok {
		r.Orientation = int(v)
	}
	r.finishGPS()
}

func (r *Result) finishGPS() {
	lat, latOK := dmsToDeg(r.all[0x0002])
	lng, lngOK := dmsToDeg(r.all[0x0004])
	if !latOK || !lngOK || (lat == 0 && lng == 0) {
		return
	}
	g := &GPS{Latitude: lat, Longitude: lng}
	if strings.Contains(strings.ToUpper(r.values[0x0001]), "S") {
		g.Latitude = -lat
	}
	if strings.Contains(strings.ToUpper(r.values[0x0003]), "W") {
		g.Longitude = -lng
	}
	if alt, ok := r.nums[0x0006]; ok {
		if r.nums[0x0005] == 1 {
			alt = -alt
		}
		g.Altitude, g.HasAltitude = alt, true
	}
	if dir, ok := r.nums[0x0011]; ok {
		g.ImgDirection, g.HasDirection = dir, true
	}
	date := strings.TrimSpace(strings.ReplaceAll(r.values[0x001D], ":", "-"))
	tm := strings.TrimSpace(strings.TrimSuffix(r.values[0x0007], " UTC"))
	if date != "" || tm != "" {
		g.Time = strings.TrimSpace(date + " " + tm + " UTC")
	}
	r.GPS = g
}

// formatEntry 把条目格式化为可读字符串。
func (r *Result) formatEntry(e entry, bo binary.ByteOrder) string {
	// 先尝试按标签特化：时间、方向、场景类型等即使是 ASCII/UNDEFINED 也要翻译
	if s, ok := r.special(e, bo); ok {
		return s
	}

	switch e.typ {
	case 7, 1, 6: // UNDEFINED / BYTE / SBYTE
		b := trimNul(e.raw)
		if len(b) >= 8 && string(b[:5]) == "ASCII" { // UserComment 等带字符集前缀
			b = trimNul(b[8:])
			return strings.TrimSpace(string(b))
		}
		if isPrintable(b) {
			return strings.TrimSpace(string(b))
		}
		if e.typ == 1 && e.count == 1 && len(e.raw) == 1 {
			return strconv.Itoa(int(e.raw[0]))
		}
		return hexBytes(b, 8)
	case 2: // ASCII
		return strings.TrimSpace(string(trimNul(e.raw)))
	}

	vals := numbers(e, bo)
	if len(vals) == 0 {
		return ""
	}
	parts := make([]string, 0, len(vals))
	for _, v := range vals {
		parts = append(parts, trimFloat(v))
	}
	return strings.Join(parts, "、")
}

// special 处理需要换算或翻译的常见标签。
func (r *Result) special(e entry, bo binary.ByteOrder) (string, bool) {
	// 时间类标签是 ASCII，先单独处理
	switch e.id {
	case 0x9003, 0x9004, 0x0132, 0x9010, 0x9011:
		if s, ok := exifDateTime(e); ok {
			return s, true
		}
	case 0x001D: // GPS 日期
		s := strings.TrimSpace(string(trimNul(e.raw)))
		if len(s) >= 10 {
			return strings.ReplaceAll(s[:10], ":", "-"), true
		}
	case 0x000C: // GPS 速度单位
		switch strings.ToUpper(strings.TrimSpace(string(trimNul(e.raw)))) {
		case "K":
			return "km/h", true
		case "M":
			return "mph", true
		case "N":
			return "节（knots）", true
		}
	}

	vals := numbers(e, bo)
	if len(vals) == 0 {
		return "", false
	}
	v := vals[0]
	switch e.id {
	case 0x0112: // Orientation
		table := map[int]string{0: "未定义（按正常显示）", 1: "正常（0°）", 2: "水平镜像", 3: "旋转 180°", 4: "垂直镜像",
			5: "顺时针 90° + 镜像", 6: "顺时针 90°", 7: "逆时针 90° + 镜像", 8: "逆时针 90°"}
		if s, ok := table[int(v)]; ok {
			return s, true
		}
	case 0x0128: // ResolutionUnit
		if s := map[int]string{1: "无单位", 2: "dpi（英寸）", 3: "dpcm（厘米）"}[int(v)]; s != "" {
			return s, true
		}
	case 0x829A: // ExposureTime
		if e.typ == 5 && len(e.raw) >= 8 {
			return exposureText(rational(e.raw, 0, bo, false)), true
		}
		return fmt.Sprintf("%s 秒", trimFloat(v)), true
	case 0x829D: // FNumber
		return "f/" + trimFloat(v), true
	case 0x920A: // FocalLength
		return trimFloat(v) + " mm", true
	case 0xA405: // FocalLengthIn35mmFilm
		return fmt.Sprintf("%d mm（35mm 等效）", int(v)), true
	case 0x8827: // ISO
		parts := make([]string, 0, len(vals))
		for _, x := range vals {
			parts = append(parts, strconv.Itoa(int(x)))
		}
		return "ISO " + strings.Join(parts, "、"), true
	case 0x9204: // ExposureBiasValue
		sign := "+"
		if v < 0 {
			sign = ""
		}
		return fmt.Sprintf("%s%s EV", sign, trimFloat(v)), true
	case 0x9202: // ApertureValue (APEX)
		return fmt.Sprintf("f/%.1f（APEX %s）", math.Pow(math.Sqrt2, v), trimFloat(v)), true
	case 0x9201: // ShutterSpeedValue (APEX)
		sec := math.Pow(2, -v)
		// 部分机型写入的 APEX 值不合理，此时只展示 APEX 原值
		if sec >= 1.0/16000 && sec <= 120 {
			return fmt.Sprintf("%s（APEX %s）", exposureText(sec), trimFloat(v)), true
		}
		return "APEX " + trimFloat(v), true
	case 0x9209: // Flash
		return flashText(int(v)), true
	case 0x9207: // MeteringMode
		if s := map[int]string{0: "未知", 1: "平均测光", 2: "中央重点测光", 3: "点测光", 4: "多点测光",
			5: "评价测光", 6: "局部测光", 255: "其他"}[int(v)]; s != "" {
			return s, true
		}
	case 0x8822: // ExposureProgram
		if s := map[int]string{0: "未定义", 1: "手动", 2: "程序自动", 3: "光圈优先", 4: "快门优先",
			5: "创意程序（景深优先）", 6: "运动模式", 7: "人像模式", 8: "风景模式"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA402: // ExposureMode
		if s := map[int]string{0: "自动曝光", 1: "手动曝光", 2: "自动包围曝光"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA403: // WhiteBalance
		if s := map[int]string{0: "自动", 1: "手动"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA001: // ColorSpace
		if int(v) == 1 {
			return "sRGB", true
		}
		if int(v) == 0xFFFF {
			return "未校准", true
		}
	case 0xA217: // SensingMethod
		if s := map[int]string{1: "未定义", 2: "单色区域", 3: "彩色区域", 4: "彩色滤色阵列",
			5: "线性", 6: "对数", 7: "三色三线", 8: "彩色序列区域"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA401: // CustomRendered
		if s := map[int]string{0: "正常处理", 1: "自定义处理"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA300: // FileSource
		if s := map[int]string{1: "胶片扫描仪", 2: "反射式扫描仪", 3: "数码相机"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA301: // SceneType
		if s := map[int]string{1: "直接拍摄的图像"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA407: // GainControl
		if s := map[int]string{0: "无", 1: "低增益提升", 2: "高增益提升",
			3: "低增益降低", 4: "高增益降低"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA406: // SceneCaptureType
		if s := map[int]string{0: "标准", 1: "风景", 2: "人像", 3: "夜景"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA408:
		if s := map[int]string{0: "标准", 1: "柔和", 2: "强烈"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA409:
		if s := map[int]string{0: "标准", 1: "低饱和", 2: "高饱和"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA40A:
		if s := map[int]string{0: "标准", 1: "柔和", 2: "强烈"}[int(v)]; s != "" {
			return s, true
		}
	case 0xA40C:
		if s := map[int]string{0: "未知", 1: "微距", 2: "近景", 3: "远景"}[int(v)]; s != "" {
			return s, true
		}
	case 0x9208: // LightSource
		if s := map[int]string{0: "未知", 1: "日光", 2: "荧光灯", 3: "钨丝灯", 4: "闪光灯",
			9: "晴天", 10: "阴天", 11: "阴影", 17: "标准光源 A", 18: "标准光源 B", 19: "标准光源 C",
			20: "D55", 21: "D65", 22: "D75", 23: "D50", 24: "ISO 影室灯"}[int(v)]; s != "" {
			return s, true
		}
	case 0x0002, 0x0004: // GPS 纬度 / 经度
		return dms(vals), true
	case 0x0006: // GPS 海拔
		ref := ""
		if strings.TrimSpace(r.values[0x0005]) == "1" {
			ref = "海平面以下 "
		}
		return fmt.Sprintf("%s%s m", ref, trimFloat(v)), true
	case 0x0011: // GPS 拍摄方向
		return fmt.Sprintf("%s°", trimFloat(v)), true
	case 0x0005: // 海拔方向
		if int(v) == 1 {
			return "海平面以下", true
		}
		return "海平面以上", true
	case 0x000B: // DOP
		return trimFloat(v), true
	case 0x0007: // GPS 时间戳
		if len(vals) == 3 {
			return fmt.Sprintf("%02d:%02d:%02d UTC", int(vals[0]), int(vals[1]), int(vals[2])), true
		}
	}
	return "", false
}

func exifDateTime(e entry) (string, bool) {
	s := strings.TrimSpace(string(trimNul(e.raw)))
	if len(s) < 19 {
		return "", false
	}
	// 2026:01:01 10:00:00 -> 2026-01-01 10:00:00
	return strings.ReplaceAll(s[:10], ":", "-") + s[10:], true
}

func exposureText(sec float64) string {
	if sec <= 0 || math.IsNaN(sec) || math.IsInf(sec, 0) {
		return ""
	}
	if sec >= 1 {
		return trimFloat(sec) + " 秒"
	}
	return fmt.Sprintf("1/%d 秒", int(math.Round(1/sec)))
}

func flashText(v int) string {
	fired := v&1 == 1
	parts := []string{}
	if fired {
		parts = append(parts, "触发")
	} else {
		parts = append(parts, "未触发")
	}
	switch (v >> 3) & 3 {
	case 1:
		parts = append(parts, "强制闪光")
	case 2:
		parts = append(parts, "强制不闪光")
	case 3:
		parts = append(parts, "自动")
	}
	if (v>>5)&1 == 1 {
		parts = append(parts, "无闪光功能")
	}
	if (v>>6)&1 == 1 {
		parts = append(parts, "红眼消除")
	}
	return strings.Join(parts, "，")
}

func dms(vals []float64) string {
	if len(vals) != 3 {
		return ""
	}
	d, m, s := vals[0], vals[1], vals[2]
	dec := d + m/60 + s/3600
	return fmt.Sprintf("%d°%d′%.1f″（%.6f）", int(d), int(m), s, dec)
}

// dmsToDeg 把度分秒或十进制度换算成小数度。
func dmsToDeg(vals []float64) (float64, bool) {
	switch len(vals) {
	case 1:
		return vals[0], true
	case 2:
		return vals[0] + vals[1]/60, true
	case 3:
		return vals[0] + vals[1]/60 + vals[2]/3600, true
	}
	return 0, false
}

// numbers 把数值型条目转成 float 列表。
func numbers(e entry, bo binary.ByteOrder) []float64 {
	switch e.typ {
	case 1, 6: // BYTE / SBYTE
		out := make([]float64, 0, len(e.raw))
		for _, b := range e.raw {
			if e.typ == 1 {
				out = append(out, float64(b))
			} else {
				out = append(out, float64(int8(b)))
			}
		}
		return out
	case 7: // UNDEFINED：单字节时按数值处理
		if len(e.raw) == 1 {
			return []float64{float64(e.raw[0])}
		}
		return nil
	case 3, 8:
		out := make([]float64, 0, len(e.raw)/2)
		for i := 0; i+2 <= len(e.raw); i += 2 {
			if e.typ == 3 {
				out = append(out, float64(bo.Uint16(e.raw[i:i+2])))
			} else {
				out = append(out, float64(int16(bo.Uint16(e.raw[i:i+2]))))
			}
		}
		return out
	case 4, 9:
		out := make([]float64, 0, len(e.raw)/4)
		for i := 0; i+4 <= len(e.raw); i += 4 {
			if e.typ == 4 {
				out = append(out, float64(bo.Uint32(e.raw[i:i+4])))
			} else {
				out = append(out, float64(int32(bo.Uint32(e.raw[i:i+4]))))
			}
		}
		return out
	case 5, 10:
		out := make([]float64, 0, len(e.raw)/8)
		for i := 0; i+8 <= len(e.raw); i += 8 {
			out = append(out, rational(e.raw[i:i+8], 0, bo, e.typ == 10))
		}
		return out
	case 11:
		out := make([]float64, 0, len(e.raw)/4)
		for i := 0; i+4 <= len(e.raw); i += 4 {
			out = append(out, float64(math.Float32frombits(bo.Uint32(e.raw[i:i+4]))))
		}
		return out
	case 12:
		out := make([]float64, 0, len(e.raw)/8)
		for i := 0; i+8 <= len(e.raw); i += 8 {
			out = append(out, math.Float64frombits(bo.Uint64(e.raw[i:i+8])))
		}
		return out
	}
	return nil
}

func rational(raw []byte, off int, bo binary.ByteOrder, signed bool) float64 {
	num := float64(bo.Uint32(raw[off : off+4]))
	den := float64(bo.Uint32(raw[off+4 : off+8]))
	if signed {
		num = float64(int32(bo.Uint32(raw[off : off+4])))
		den = float64(int32(bo.Uint32(raw[off+4 : off+8])))
	}
	if den == 0 {
		return 0
	}
	return num / den
}

func firstUint(e entry, bo binary.ByteOrder) uint32 {
	if len(e.raw) >= 4 {
		return bo.Uint32(e.raw[:4])
	}
	if len(e.raw) >= 2 {
		return uint32(bo.Uint16(e.raw[:2]))
	}
	return 0
}

func trimFloat(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	if math.Abs(v-math.Round(v)) < 1e-9 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func trimNul(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == 0 || b[len(b)-1] == ' ') {
		b = b[:len(b)-1]
	}
	return b
}

func isPrintable(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	good := 0
	for _, c := range b {
		if c == 0 {
			return false
		}
		if c >= 0x20 || c >= 0x80 {
			good++
		}
	}
	return good*100/len(b) >= 95
}

func hexBytes(b []byte, limit int) string {
	n := len(b)
	if n > limit {
		b = b[:limit]
	}
	parts := make([]string, 0, len(b))
	for _, c := range b {
		parts = append(parts, fmt.Sprintf("%02X", c))
	}
	s := strings.Join(parts, " ")
	if n > limit {
		s += fmt.Sprintf(" …（共 %d 字节）", n)
	}
	return s
}
