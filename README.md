# Android 工具箱

[English](README.en.md) · **简体中文**

一个用 Go + 原生前端写的本地小工具：通过 `adb` 把 Android 手机里的东西**采集、浏览、拉取、推送、安装**，全部在浏览器里完成。

前端代码（`web/static`）与 Go 代码完全分离，通过 Go 1.16+ 的 `embed` 在编译时打进二进制，最终产物是**单文件、零依赖**（只需系统里有 `adb`）。

![Android 工具箱界面：设备概览页](demo.jpg)

*概览页实拍：连接 Xiaomi 14 Ultra（Android 16），型号、电池、存储、内存、屏幕、运行时长与系统属性一览*

## 功能

| 模块 | 能力 |
| --- | --- |
| 概览 | 设备型号、Android 版本、全部系统属性、电池（电量/温度/电压/充电状态）、存储占用、内存、屏幕分辨率与密度、运行时长、CPU 核心；一键截屏抓取手机当前画面；底部「增量同步」面板按文件修改时间只拉上次之后新拍的照片和视频，显示同步点、待同步数量，可重置同步点 |
| 短信 | 读取全部短信（收件箱/已发送/全部），按号码与内容搜索，点击任意一条看详情（provider 全部字段：会话 ID、时间、发送时间、类型、已读、短信中心、卡槽等 + 其他原始列），单条删除（无 root 的机器系统会拒绝 WRITE_SMS 写入，界面会明确提示原因；root 设备自动走 `su` 删除），导出 CSV（Excel 可直接打开，带 BOM）或 JSON |
| 通话 | 读出全部通话记录（后缀 `call_log/calls` 全量解析），按类型（全部/呼入/呼出/未接）与号码、联系人、归属地搜索，汇总统计（呼入/呼出/未接条数与累计通话时长），点击任意一条看详情（类型、时长、归属地、SIM、运营商账户等字段） |
| 照片 | 扫描 DCIM、Pictures、Screenshots、Download 下的全部图片，服务端生成并缓存缩略图，按相册筛选、大图预览（自适应窗口，支持滚轮/双指缩放与拖拽移动；切上一张/下一张时立即转圈提示加载进度、预取相邻图片、读不出可重试）、照片详情（尺寸/文件属性 + 完整 EXIF + GPS 拍摄地点与地图跳转）、鼠标拖拽框选、列表滚到底部自动加载下一页、单张或批量删除（和拉取一样弹进度框，逐个显示正在删哪一张、已删几张、可随时停止）、批量拉取到电脑（保持原有目录结构）、选中后页面底部弹出悬浮操作栏（已选 N 张 · 下载到电脑 · 删除 · 取消） |
| 视频 | 读手机媒体库列出全部视频（路径/时长/分辨率/大小/所在目录来自 MediaStore，媒体库不可用时回退按目录扫文件），按目录筛选与汇总（数量、总大小、总时长）、列表滚到底部自动加载下一页、点卡片在浏览器里直接流式播放（支持拖动进度条，服务端按 Range 用 `tail -c` 从手机按段取数据，不必先拉整个文件）、播放器里显示完整元信息、单条或全部拉取到电脑（保持原有目录结构）、每张卡片显示真实视频封面（取手机媒体库缩略图，浏览器懒加载、失败退回渐变占位；播放器起播前也用封面占位，不再黑屏）、鼠标拖拽框选/勾选/全选本页、选中后底部弹出操作栏（已选 N 个 · 下载到电脑 · 删除 · 取消）、批量删除（有媒体库 id 时走 MediaStore 的 delete，行和文件一起消失；否则退回 rm；和拉取一样弹进度框，逐个显示进度、可随时停止）、Shift 加选与 Esc 撤销框选、浏览器播不了的格式（HEVC/MKV 等）给出降级提示与下载入口 |
| 文件 | 浏览手机存储、面包屑导航、下载（浏览器直下）、上传/拖拽推送、新建目录、删除、批量拉取到电脑 |
| 应用 | 第三方/系统/全部应用列表、应用详情（版本名/版本号/minSdk/targetSdk/ABI/Split/签名方案/安装来源/UID/安装与更新时间/APK 路径与大小/dataDir/运行状态/权限授予情况）、一键启动或强制停止应用、导出单个 APK、卸载、安装本地 APK（实时安装日志）、勾选多个应用批量提取 APK（含 split APK，NDJSON 进度流） |
| 日志 | 手机底层 logcat：主日志 / 系统 / 崩溃 / 事件 / 通信 / 全部六种缓冲区（内核缓冲需 root，不可用时按钮置灰）、按级别过滤（含调试到仅致命）、按标签过滤、关键词本地过滤、实时流式刷新 + 暂停/继续、自动滚动、点击单行展开长消息、保存为 .log、清空设备缓冲区 |
| 屏幕 | 实时投屏：把手机画面持续显示在网页里（先截一帧立即出图，再切到 `screenrecord` H.264 + 本机 ffmpeg 转 JPEG 的实时流；本机没有 ffmpeg 时自动降级为 `screencap` 轮询），可选模式/宽度/帧率、实时帧率统计、一键全屏放大、截图保存；可直接用鼠标键盘操作手机——点击=触摸、拖拽=滑动、滚轮=上下滑、右键=返回、中键=桌面、键盘=按键与 ASCII 文本输入；右侧「操作录制」面板把每个操作实时翻译成 `adb shell` 脚本（自动补 `sleep` 还原操作节奏），可保存到 `data/recordings/`、下载为 `.sh`、一键重放已存脚本；录屏按钮和「开始投屏」放在同一排——开始录屏 / 停止录屏 / 下载 MP4（用手机 `screenrecord` 录 mp4，最长 180 秒，停止后自动拉回电脑），下方「最近录像」列出最近 6 段可直接下载 |
| 性能 | 实时性能面板：CPU 总占用与逐核占用（两次 `/proc/stat` 差分）、内存占用与可用量、负载 1/5/15、运行时长、系统热状态与 8 路温度传感器、电池电量/温度/电压/充电状态、占用最高的进程（top 8 的 %CPU/%MEM）；可开自动刷新（2 秒） |
| 存储 | 目录体积分析：按目录逐层统计每个子项大小并按占比画条，面包屑与行点击逐级下钻，服务端缓存 60 秒（可强制重扫）。只允许 `/sdcard`、`/storage` 下的路径 |
| 通知 | 通知中心：读出通知栏里的全部通知（应用、标题、正文、渠道、时间、是否常驻/分组），按关键词过滤，可只看常驻通知，支持自动刷新（5 秒），左侧导航带条数角标 |
| 流量 | 网络与流量：每张网卡（WiFi / 移动 / VPN）的上下行累计、总量统计，按 UID 汇总每个应用的上下行与占比，可按合计/下行/上行排序（自开机累计） |
| 一键采集 | 把系统信息、全部短信（JSON+CSV）、照片清单、应用清单、文件树、汇总报告一次性归档到本地目录 |
| 设备 | 多设备切换、无线调试连接（`adb connect`）、断开、发送 Home/Back/Power 等按键 |

## 快速开始

```bash
# 依赖：Go 1.22+、Android platform-tools（adb）
go build -o bin/android-tool .
./bin/android-tool
```

默认监听 `127.0.0.1:8765` 并自动打开浏览器；数据目录 `./data`（缓存、导出、拉取的文件都在这里）。

常用参数：

```bash
./bin/android-tool -addr 127.0.0.1:8765   # 监听地址（默认只监听本机，注意安全）
./bin/android-tool -adb /path/to/adb      # 指定 adb 路径
./bin/android-tool -data ./data           # 数据目录
./bin/android-tool -open=false            # 不自动开浏览器
```

手机侧准备：设置 → 开发者选项 → 打开 **USB 调试**，连接后在手机弹窗里点「允许」。无线调试可以先用数据线执行 `adb tcpip 5555`，再在页面右上角「无线连接」填 `手机IP:5555`。

## 目录结构

```
.
├── main.go                  # 启动入口：参数、数据目录、优雅退出
├── internal/
│   ├── adb/
│   │   ├── client.go        # adb 命令封装、设备发现、push/pull、限流
│   │   ├── info.go          # 系统属性 / 电池 / 存储 / 内存 / 截屏
│   │   ├── sms.go           # content query 解析、短信聚合、CSV 导出
│   │   ├── media.go         # 相册扫描与索引缓存
│   │   ├── video.go         # 视频索引缓存、媒体库查询与目录扫描兜底
│   │   ├── video_thumb.go   # 视频封面（MediaProvider 缩略图通道）
│   │   ├── fs.go            # 目录浏览、文件树、增删
│   │   ├── apps.go          # 应用列表、安装、卸载
│   │   ├── apps_detail.go   # 应用详情解析、启动、停止
│   │   ├── logcat.go        # logcat 输出解析、实时流扫描、缓冲区枚举
│   │   ├── stats.go         # 实时性能：CPU/内存/负载/温度/电池/top（5 路并发）
│   │   ├── du.go            # 目录体积：逐子项 du + ls -ld 判断目录
│   │   ├── apk.go           # APK 路径查询与文件名规整（含 split）
│   │   ├── notif.go         # 通知栏解析（grep 过滤后再传，避免 5 万行全文）
│   │   ├── netstat.go       # 网卡与 per-UID 流量（BPF map 解析）
│   │   ├── screenrecord.go  # 屏幕录制（熄屏自动点亮、SIGINT 落盘）
│   │   └── input.go         # 屏幕尺寸缓存、归一化坐标换算、input 命令封装
│   ├── api/                 # HTTP 接口层（server.go 路由 / handlers.go 业务）
│   │   ├── screen.go        # 实时投屏（MJPEG 推流、screenrecord+ffmpeg 转码、轮询兜底）
│   │   ├── logcat.go        # logcat 实时日志流、快照、缓冲区枚举与清空
│   │   ├── input.go         # 投屏页操作手机：点击/滑动/滚轮/按键/组合键/文本（归一化坐标）
│   │   ├── record.go        # 操作录制：脚本生成、保存、列表、重放（命令白名单校验）
│   │   ├── stats.go / storage.go / notifications.go / netusage.go
│   │   │                    # 性能面板、目录体积、通知中心、流量账本
│   │   ├── apkextract.go    # 批量提取 APK（NDJSON 进度流）
│   │   ├── screenrec.go     # 屏幕录制 start/state/stop/列表/下载
│   │   └── sync.go          # 增量同步：同步点持久化、只拉新增、重置
│   └── thumb/               # 纯标准库缩略图生成 + 磁盘缓存
├── web/
│   ├── embed.go             # //go:embed all:static
│   └── static/              # 前端：index.html + style.css + app.js（零构建）
├── demo.jpg                 # 界面截图（README 用）
└── data/                    # 运行时生成：cache/ export/ pulls/ recordings/ tmp/
```

## 接口一览

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/state` | adb 状态、设备列表、当前设备、数据目录 |
| POST | `/api/device/select` | 选择设备 `{serial}` |
| POST | `/api/device/connect` `/disconnect` | 无线调试连接/断开 `{address}` |
| POST | `/api/device/key` | 发送按键 `{key: HOME\|BACK\|POWER...}` 或组合键 `{keys: ["CTRL","A"]}`（1–4 个键码/别名） |
| POST | `/api/device/tap` | 点击 `{nx, ny, fw, fh}`，坐标是 0–1 归一化值，`fw/fh` 是画布帧像素尺寸 |
| POST | `/api/device/swipe` | 滑动 `{nx1, ny1, nx2, ny2, fw, fh, duration}`，`duration` 毫秒（夹 30–5000） |
| POST | `/api/device/scroll` | 滚轮 `{nx, ny, fw, fh, delta, distance}`，以 `(nx,ny)` 为中心上下各滑 `distance/2` 屏高，`delta>0` 向下 |
| POST | `/api/device/text` | 输入文本 `{text}`（仅 ASCII；中文/表情请用手机输入法） |
| POST | `/api/record/start` `/stop` `/reset` | 开始 / 停止 / 清空操作录制 |
| GET | `/api/record/state` | 录制状态与脚本增量行 `?since=N`（前端 600ms 轮询） |
| GET | `/api/record/script` | 导出脚本 `?download=1`，或读取已存脚本 `?file=name&download=1` |
| POST | `/api/record/save` | 保存脚本 `{name}` → `data/recordings/<name>.sh` |
| GET | `/api/record/files` | 已保存脚本列表（步数 / 时长 / 修改时间） |
| POST | `/api/record/delete` | 删除脚本 `{name}` |
| POST | `/api/record/replay` | 重放 `{file}` / `{lines[]}` / 空对象（重放当前录制），NDJSON 进度流 |
| GET | `/api/device/info` | 系统信息 |
| GET | `/api/device/screenshot` | 截屏（PNG） |
| GET | `/api/sms/list` | 短信分页 `?box=all\|inbox\|sent&q=&offset=&limit=` |
| GET | `/api/sms/threads` | 按号码聚合的会话 |
| GET | `/api/sms/export` | 导出 `?format=csv\|json` |
| GET | `/api/sms/detail` | 短信详情 `?id=`（字段已按中文名整理，另附未收录的原始列） |
| POST | `/api/sms/delete` | 删除短信 `{ids[]}` → `{removed[],failed[]}`，删除后回查确认，无写入权限时返回原因 |
| GET | `/api/calls/list` | 通话记录 `?filter=all\|incoming\|outgoing\|missed&q=&offset=&limit=&refresh=1`（含汇总统计） |
| GET | `/api/calls/detail` | 通话详情 `?id=` |
| GET | `/api/media/photos` | 照片列表 `?bucket=&offset=&limit=&refresh=1` |
| GET | `/api/media/thumb` | 缩略图 `?path=&w=&v=`（服务端缓存） |
| GET | `/api/media/raw` | 原图 `?path=&download=1` |
| POST | `/api/media/pull` | 批量拉取 `{paths[]\|all,bucket,dest}` → NDJSON 进度流 |
| GET | `/api/media/info` | 照片详情 `?path=`（文件属性、尺寸、全部 EXIF 标签、GPS 定位与地图链接） |
| GET | `/api/media/videos` | 视频列表 `?bucket=&offset=&limit=&refresh=1` |
| GET | `/api/media/video/cover` | 视频封面 `?id=&path=&w=`，取手机媒体库缩略图，缺失时用本机 ffmpeg 抽帧兜底 |
| GET | `/api/media/video/stream` | 视频流 `?path=` 或 `?id=`，支持 `Range`（拖动进度条只取所需片段） |
| POST | `/api/media/video/pull` | 批量拉取视频 `{paths[]\|all,bucket,dest}` → NDJSON 进度流 |
| POST | `/api/media/video/delete` | 批量删除视频 `{paths[]}` → `{removed[],failed[]}`（只允许删视频目录下的文件）；加 `?stream=1` 返回 NDJSON 进度流 |
| POST | `/api/media/delete` | 删除照片 `{paths[]}` → `{removed[],failed[]}`，仅允许照片目录下的图片；加 `?stream=1` 返回 NDJSON 进度流 |
| GET | `/api/fs/list` | 目录内容 `?path=/sdcard` |
| GET | `/api/fs/download` | 下载文件 `?path=` |
| POST | `/api/fs/upload` | 上传推送（multipart：`path` + `files`） |
| POST | `/api/fs/mkdir` `/remove` `/pull` | 建目录 / 删除 / 拉取到电脑 |
| GET | `/api/apps` | 应用列表 `?filter=third\|system\|all&q=` |
| POST | `/api/apps/install` | 安装 APK（multipart `apk`）→ NDJSON 实时日志 |
| POST | `/api/apps/uninstall` | 卸载 `{package, keepData}` |
| GET | `/api/apps/detail` | 应用详情 `?package=`（dumpsys package 解析出的分组信息） |
| POST | `/api/apps/launch` | 启动应用 `{package}`（am start 拉起 LAUNCHER，失败回退 monkey） |
| POST | `/api/apps/stop` | 强制停止应用 `{package}` |
| GET | `/api/device/screen/meta` | 投屏能力探测（本机 ffmpeg 路径、是否支持流畅模式、两种模式说明） |
| GET | `/api/device/screen/stream` | 实时屏幕流 `?mode=auto\|smooth\|quality&w=&q=&fps=`，MJPEG（`multipart/x-mixed-replace`，每帧带 `Content-Length`） |
| GET | `/api/device/screen/frame` | 单帧 JPEG `?w=&q=&download=1` |
| GET | `/api/logs/buffers` | 日志缓冲区列表（名称、标签、容量、是否可用） |
| GET | `/api/logs/snapshot` | 日志快照 `?buffer=main&level=I&tag=&q=&lines=500` |
| GET | `/api/logs/stream` | 实时日志流 `?buffer=&level=&tag=&q=` → NDJSON，一行一条 |
| POST | `/api/logs/clear` | 清空设备缓冲区 `{buffer}` |
| GET | `/api/stats` | 实时性能：CPU、逐核占用、内存、负载、热状态与温度、电池、top 进程 |
| GET | `/api/storage/du` | 目录体积 `?path=/sdcard&force=1`（默认缓存 60 秒） |
| GET | `/api/notifications` | 通知列表 `?q=`（附 total / allCount / packages / collectedAt） |
| GET | `/api/net/usage` | 网卡累计流量与 per-UID 流量（`ifaces[] / apps[] / wifiRx.. mobileTx`） |
| POST | `/api/apps/apks` | 批量提取 APK `{packages[]}` → NDJSON 进度流（含 split） |
| POST | `/api/device/screen/record/start` | 开始屏幕录制 `{limit,bitrate}`（屏幕熄灭时会先点亮） |
| GET | `/api/device/screen/record/state` | 录制状态与已录时长 `elapsedMs` |
| POST | `/api/device/screen/record/stop` | 停止录制（SIGINT 落 moov）并把 mp4 拉回 `data/records/` |
| GET | `/api/screen/records` | 已录文件列表 |
| GET | `/api/screen/record/file` | 下载/预览录像 `?name=` |
| GET | `/api/sync/state` | 增量同步点、待同步数量、媒体库总数 |
| POST | `/api/sync/run` | 增量同步 `{photos,videos}` → NDJSON 进度流（只拉 mtime 晚于同步点的文件） |
| POST | `/api/sync/reset` | 清空同步点（下次按全量处理） |
| POST | `/api/collect` | 一键采集 `{includePhotos}` → NDJSON 进度流 |
| POST | `/api/system/reveal` | 在访达/资源管理器中打开导出目录 |

长耗时操作（拉取、删除、安装、采集）用 **NDJSON 流式响应**推进度，前端逐行读取；关掉弹窗即 `fetch` 中断，服务端收到 context 取消会立即终止对应的 `adb` 进程。

## 关于短信权限

这里走的是 `adb shell content query --uri content://sms`（读系统短信数据库的 ContentProvider）：

- 大多数可调试的设备/ROM（含 MIUI、ColorOS 等）直接可读，本项目已在 Xiaomi 14 Ultra / Android 16 上实测读到全部 1600+ 条短信；
- 少数系统会返回 `SecurityException: Permission Denial ... requires android.permission.READ_SMS`，此时需要 `adb root` 或改用有权限的辅助 App；
- 页面会把这个错误原样显示出来，不会静默失败。

## 常见问题

**页面提示「未检测到设备」**：先 `adb devices` 确认状态是 `device`；`unauthorized` 说明手机上还没点「允许」；`offline` 试试重新插拔或 `adb kill-server`。

**插上手机但列表里是两台**：无线调试与 USB 同时连着一台手机时会这样（序列号形如 `xxx (2)._adb-tls-connect._tcp`），程序会自动挑无空格的那个，也可以在下拉里手动选。

**缩略图加载慢**：缩略图是把原图拉到本地再缩放，无线调试（几十 MB/s 以下）会比 USB 慢很多；生成过的缩略图会缓存到 `data/cache/thumbs`，第二次打开是毫秒级。

**占用空间**：`data/` 里 `pulls/`、`export/`、`cache/thumbs/` 会随使用增长，可直接删除，程序会自动重建。

## 开发

```bash
make build      # 编译到 bin/android-tool（前端已内嵌）
make run        # 编译并运行
make cross      # 交叉编译 macOS(arm64/amd64)、Windows、Linux 单文件
go test ./...   # 解析逻辑单测（短信行解析、df、getprop、ls、CSV 转义等）
```

## 安全提示

默认只监听 `127.0.0.1`，因为这套接口等同于「对手机的完全控制权」。除非你清楚风险，否则不要改成 `0.0.0.0` 暴露到局域网。
