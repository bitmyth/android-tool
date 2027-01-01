package adb

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Message 是一条短信。
type Message struct {
	ID       int64  `json:"id"`
	Address  string `json:"address"`
	Person   string `json:"person,omitempty"`
	Date     int64  `json:"date"` // 毫秒时间戳
	Type     int    `json:"type"` // 1 接收 2 发送 3 草稿 4 发件箱 5 发送失败 6 队列
	TypeText string `json:"typeText"`
	Read     bool   `json:"read"`
	Body     string `json:"body"`
}

// Thread 是按号码聚合的会话摘要。
type Thread struct {
	Address  string `json:"address"`
	Count    int    `json:"count"`
	LastDate int64  `json:"lastDate"`
	LastBody string `json:"lastBody"`
	Unread   int    `json:"unread"`
}

var (
	// 匹配 content query 输出中的 "key=" 边界
	rowKeyRe    = regexp.MustCompile(`(?:^|,\s)([A-Za-z_][A-Za-z0-9_]*)=`)
	rowPrefixRe = regexp.MustCompile(`^Row:\s+\d+\s?`)
)

// ParseContentRows 解析 `adb shell content query` 的输出。
// 输出形如: Row: 0 _id=1, address=10086, body=你好, 世界
// body 字段放在投影末尾，因此值里的逗号不会破坏解析。
func ParseContentRows(out string) []map[string]string {
	var rows []map[string]string
	var cur map[string]string
	var curBodyKey string

	flush := func() {
		if cur != nil {
			rows = append(rows, cur)
			cur = nil
		}
	}

	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "Row: ") {
			flush()
			cur = map[string]string{}
			line = rowPrefixRe.ReplaceAllString(line, "")
		} else if cur == nil {
			// 首行没有 Row 前缀，可能是报错信息
			continue
		} else if curBodyKey != "" {
			// 上一行是 body 的多行续行
			cur[curBodyKey] += "\n" + line
			continue
		}

		matches := rowKeyRe.FindAllStringSubmatchIndex(line, -1)
		lastKey := ""
		for i, m := range matches {
			key := line[m[2]:m[3]]
			valStart := m[1]
			valEnd := len(line)
			if i+1 < len(matches) {
				valEnd = matches[i+1][0]
			}
			val := strings.TrimRight(strings.TrimRight(line[valStart:valEnd], ","), " ")
			val = strings.TrimLeft(val, " ")
			cur[key] = val
			lastKey = key
		}
		curBodyKey = ""
		if lastKey == "body" || lastKey == "subject" {
			curBodyKey = lastKey
		}
	}
	flush()
	return rows
}

// ListMessages 读取短信，box 取值 all/inbox/sent/draft。
func (a *ADB) ListMessages(ctx context.Context, box string) ([]Message, error) {
	where := ""
	switch strings.ToLower(box) {
	case "inbox":
		where = ` --where "type=1"`
	case "sent":
		where = ` --where "type=2"`
	case "draft":
		where = ` --where "type=3"`
	}
	cmd := `content query --uri content://sms --projection _id,address,person,date,type,read,body` +
		` --sort "date DESC"` + where
	out, err := a.Shell(ctx, cmd)
	if err != nil && len(ParseContentRows(out)) == 0 {
		return nil, fmt.Errorf("读取短信失败（部分系统需要 root 或授权）: %w", err)
	}

	var msgs []Message
	for _, row := range ParseContentRows(out) {
		m := Message{
			Address: row["address"],
			Person:  row["person"],
			Body:    row["body"],
			Read:    row["read"] == "1",
		}
		m.ID, _ = strconv.ParseInt(row["_id"], 10, 64)
		m.Date, _ = strconv.ParseInt(row["date"], 10, 64)
		m.Type, _ = strconv.Atoi(row["type"])
		m.TypeText = smsTypeText(m.Type)
		if p := m.Person; p == "NULL" || p == "null" || p == "0" || p == "<null>" {
			m.Person = ""
		}
		if m.Address == "" || m.Address == "null" || m.Address == "NULL" {
			if m.Person != "" && m.Person != "null" && m.Person != "0" {
				m.Address = "联系人 " + m.Person
			} else {
				m.Address = "未知号码"
			}
		}
		msgs = append(msgs, m)
	}
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].Date > msgs[j].Date })
	return msgs, nil
}

func smsTypeText(t int) string {
	switch t {
	case 1:
		return "接收"
	case 2:
		return "发送"
	case 3:
		return "草稿"
	case 4:
		return "发件箱"
	case 5:
		return "发送失败"
	case 6:
		return "队列中"
	}
	return "其他"
}

// GroupThreads 按号码聚合短信。
func GroupThreads(msgs []Message) []Thread {
	index := map[string]*Thread{}
	for _, m := range msgs {
		addr := m.Address
		if addr == "" {
			addr = "未知号码"
		}
		t, ok := index[addr]
		if !ok {
			t = &Thread{Address: addr, LastDate: m.Date, LastBody: m.Body}
			index[addr] = t
		}
		t.Count++
		if m.Date > t.LastDate {
			t.LastDate = m.Date
			t.LastBody = m.Body
		}
		if !m.Read && m.Type == 1 {
			t.Unread++
		}
	}
	list := make([]Thread, 0, len(index))
	for _, t := range index {
		list = append(list, *t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].LastDate > list[j].LastDate })
	return list
}

// Verify 检查 SMS provider 是否可读，返回条数。
func (a *ADB) SMSCount(ctx context.Context) (int, error) {
	out, err := a.Shell(ctx, `content query --uri content://sms --projection _id`)
	rows := ParseContentRows(out)
	if len(rows) == 0 && err != nil {
		return 0, err
	}
	return len(rows), nil
}

// ExportMessagesCSV 生成 CSV（带 UTF-8 BOM，Excel 可直接打开）。
func ExportMessagesCSV(msgs []Message) []byte {
	var b strings.Builder
	b.WriteString("\xEF\xBB\xBF")
	b.WriteString("序号,号码,联系人,时间,类型,已读,内容\n")
	for i, m := range msgs {
		b.WriteString(strconv.Itoa(i + 1))
		b.WriteString(",")
		b.WriteString(csvField(m.Address))
		b.WriteString(",")
		b.WriteString(csvField(m.Person))
		b.WriteString(",")
		b.WriteString(csvField(time.UnixMilli(m.Date).Format("2006-01-02 15:04:05")))
		b.WriteString(",")
		b.WriteString(m.TypeText)
		b.WriteString(",")
		if m.Read {
			b.WriteString("是")
		} else {
			b.WriteString("否")
		}
		b.WriteString(",")
		b.WriteString(csvField(m.Body))
		b.WriteString("\n")
	}
	return []byte(b.String())
}

func csvField(s string) string {
	if strings.ContainsAny(s, ",\"\n\r") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// ErrNoSMSProvider 表示设备上没有可读的短信数据库。
var ErrNoSMSProvider = errors.New("短信数据库不可访问")

// MessageDetail 读取单条短信的全部字段（含 provider 里的每一项列）。
func (a *ADB) MessageDetail(ctx context.Context, id int64) (map[string]string, error) {
	out, err := a.Shell(ctx, fmt.Sprintf(`content query --uri content://sms/%d`, id))
	rows := ParseContentRows(out)
	if len(rows) == 0 {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("短信 %d 不存在（可能已被删除）", id)
	}
	return rows[0], nil
}

// DeleteResult 是批量删除短信的结果。
type DeleteResult struct {
	Removed []int64          `json:"removed"`
	Failed  map[int64]string `json:"failed"`
}

// 短信写入需要 WRITE_SMS（签名级权限），普通 shell 删不掉，只有 root 才行。
const errSMSNoPermission = "系统不允许 adb 删除短信（WRITE_SMS 是系统级权限，需要 root 或在手机上手动删除）"

// DeleteMessages 逐条删除短信，并在删除后回查确认，避免"命令成功但没删掉"的假象。
// 无 root 时先走 shell，再尝试 su；两者都删不掉就明确报告原因。
func (a *ADB) DeleteMessages(ctx context.Context, ids []int64) DeleteResult {
	res := DeleteResult{Removed: []int64{}, Failed: map[int64]string{}}
	rootTried := false
	hasRoot := false

	gone := func(id int64) bool {
		out, _ := a.Shell(ctx, fmt.Sprintf("content query --uri content://sms/%d", id))
		return !strings.Contains(out, "Row:")
	}

	for _, id := range ids {
		if id <= 0 {
			continue
		}
		// 先确认这条还在，避免"命令成功但本来就不存在"被当成删除成功
		if gone(id) {
			res.Failed[id] = "记录不存在或已被删除"
			continue
		}
		if _, err := a.Shell(ctx, fmt.Sprintf("content delete --uri content://sms/%d", id)); err != nil && !gone(id) {
			// 命令报错且记录还在，后面再试 root
		}
		if gone(id) {
			res.Removed = append(res.Removed, id)
			continue
		}
		// shell 删不掉，尝试 root
		if !rootTried {
			rootTried = true
			if out, err := a.Shell(ctx, "su -c id"); err == nil && strings.Contains(out, "uid=0") {
				hasRoot = true
			}
		}
		if hasRoot {
			if _, err := a.Shell(ctx, fmt.Sprintf("su -c 'content delete --uri content://sms/%d'", id)); err == nil && gone(id) {
				res.Removed = append(res.Removed, id)
				continue
			}
		}
		res.Failed[id] = errSMSNoPermission
	}
	return res
}
