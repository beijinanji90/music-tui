# music-tui

> 终端里的本地音乐播放器：Go + Bubble Tea 写界面，mpv 当播放引擎，支持中文拼音搜索、增量曲库缓存与真实内嵌封面。

当前进度：**M1 可用**（曲库扫描、增量缓存、搜索/排序、真实封面、完整播放控制）。

![正在播放页](docs/screenshots/now-playing.png)

## 功能

- **本地曲库**：递归扫描目录，读取歌名、歌手、专辑、专辑歌手、流派、年份、曲目号、碟号；缺失字段回落到文件名（`歌手 - 标题`，并自动去掉 `01 - ` 这类前缀）。
- **扫描即有时长**：MP3、FLAC、M4A/M4B、WAV、OGG/OGA、Opus、AIFF/AIF 在扫描阶段直接读容器头得到时长；`.aac` 首次播放后由 mpv 回填。
- **增量缓存**：二次启动只重新解析新增或变动的文件；首次扫描并发解析并显示进度，缓存损坏会自动重建。
- **中文搜索**：歌名 / 歌手 / 专辑，支持中文原文、全拼、首字母和多关键词（空格分隔，需全部命中）；结果按相关度排序。
- **拼音排序**：`o` 一键切换目录 / 歌名 / 歌手 / 专辑 / 年份（新→旧）/ 时长六种顺序；中文按拼音排序，切换时保持光标所在歌曲不变。
- **真实封面**：正在播放页异步读取内嵌封面，以 24×24 半块字符马赛克展示。TrueColor 终端输出 24 位色；256 色终端做最近色量化；16 色终端回退到按曲名生成的装饰封面。缩略图写入磁盘缓存。
- **完整播放控制**：播放/暂停、切歌、±5 秒快进快退、音量、随机、列表循环/单曲循环；mpv 事件驱动自动切歌，连续加载失败时自动停止并提示。
- **终端友好**：每一帧都精确铺满终端宽高，窗口缩放不花屏；56×12 以上可用。

## 截图

| 主界面（曲库 + 队列） | 拼音首字母搜索 |
| --- | --- |
| ![主界面](docs/screenshots/main.png) | ![搜索](docs/screenshots/search.png) |

早期交互原型见 [`docs/ui-mockup.html`](docs/ui-mockup.html)：单文件 HTML，浏览器打开即可用键盘体验交互与配色（静态假数据，不参与真实播放）。

## 安装与运行

**环境要求**

- macOS（目前只在 macOS / arm64 上验证过；Linux 理论上可行，但未测试）
- Go 1.27 或更新（`go.mod` 要求 1.27.5）
- [mpv](https://mpv.io/)（`brew install mpv`）

```sh
git clone https://github.com/beijinanji90/music-tui.git
cd music-tui
brew install mpv
go build -o bin/music-tui .
./bin/music-tui -dir ~/Music
```

mpv 的查找顺序：`-mpv` 指定路径 → `PATH` 中的 `mpv` → 二进制旁边的 `third_party/mpv.app/Contents/MacOS/mpv`（可选，自行放置；仓库不附带）。

想先看效果可以直接用仓库自带的测试曲：

```sh
./bin/music-tui -dir testdata
```

`testdata/` 里的 4 首音频全部由脚本生成（ffmpeg 正弦波，标签为虚构，封面由脚本绘制），可以放心试听。

### 命令行参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-dir` | `~/Music` | 音乐目录，递归扫描 |
| `-sort` | `path` | 初始排序：`path` / `title` / `artist` / `album` / `year` / `duration` |
| `-cache` | `~/Library/Caches/music-tui` | 索引和封面缩略图缓存目录；设为空字符串 `""` 可关闭磁盘缓存 |
| `-refresh` | `false` | 忽略已有索引，重新解析全部文件 |
| `-mpv` | `mpv` | 指定 mpv 可执行文件路径 |

首次扫描大目录时终端会显示 `解析标签与时长 x/y`，完成后写入缓存；之后再打开同一目录不会重复解析未变的文件。

## 按键

| 按键 | 作用 |
| --- | --- |
| `↑` `↓` / `j` `k` | 在当前面板上下移动 |
| `Enter` | 曲库：从选中曲目开始播放，并把当前可见列表设为队列；队列：跳到选中曲目 |
| `Space` | 暂停 / 继续；空闲时从当前选中项开始播放 |
| `Tab` | 在「音乐库」和「播放队列」之间切换焦点 |
| `/` | 搜索（实时过滤）；`Enter` 确认并关闭输入，`Esc` 清空并关闭 |
| `o` | 切换排序方式（目录 → 歌名 → 歌手 → 专辑 → 年份 → 时长） |
| `n` / `p` | 下一首 / 上一首（当前曲目播放超过 3 秒时，`p` 先回到开头） |
| `←` `→` | 快退 / 快进 5 秒 |
| `+` / `-` | 音量 +5% / -5% |
| `s` | 随机播放开关（重排队列并保持当前曲目） |
| `r` | 循环模式：关 → 列表循环 → 单曲循环 |
| `i` / `Esc` | 进入 / 退出「正在播放」页 |
| `q` / `Ctrl+C` | 退出 |

## 搜索与排序

按 `/` 后直接输入即可，匹配 `歌名 + 歌手 + 专辑`：

- 中文原文：`夜曲`
- 全拼：`yequ` → 夜曲
- 首字母：`yq` → 夜曲，`csgs` → 歌手“测试歌手”的歌曲
- 多关键词：`lizhi xiatian` → 歌手“李志”且歌名含“夏天”；每个词可以命中不同字段
- 排序相关度：歌名精确命中 > 歌名前缀 > 歌名包含 > 歌手 > 专辑，同分保持当前曲库顺序

按 `o` 切换曲库排序，页头右侧会显示当前模式（如“按歌手”）；也可以用 `-sort artist` 指定启动时的顺序。

## 缓存

```
~/Library/Caches/music-tui/
├── index-<根目录哈希>.json   # 曲库索引：标签、时长、拼音键、文件大小/mtime
└── covers/<哈希>.png         # 24×24 封面缩略图
```

- 命中条件：相对路径相同，且文件大小与 mtime 都未变化；新增/改动过的文件才会重新读取。
- 索引采用「临时文件 + 原子重命名」写入；不同音乐目录各自独立缓存。
- 删除该目录或加 `-refresh` 即可全量重建；`-cache ""` 则不读写磁盘缓存。

## 架构与目录

```
music-tui/
├── main.go                     # 参数解析、扫描、启动 mpv、进入 Bubble Tea
├── internal/
│   ├── mpv/client.go           # mpv 子进程 + Unix socket 上的 JSON IPC
│   ├── library/
│   │   ├── library.go          # Track 模型与目录遍历
│   │   ├── tags.go             # 标签解析（dhowden/tag + WAV RIFF INFO/ID3）
│   │   ├── vorbis.go           # FLAC/Ogg 原始 Vorbis 注释（补齐 1/4 这类曲目号）
│   │   ├── duration.go         # 各格式容器头的时长探测
│   │   ├── cache.go            # 增量索引缓存与并发扫描
│   │   ├── search.go           # 拼音键、搜索打分、6 种排序
│   │   └── art.go              # 内嵌封面提取与 24×24 缩略图缓存
│   └── ui/
│       ├── model.go            # Bubble Tea Model / Update 与状态
│       ├── view.go             # 全屏渲染（列表、队列、正在播放、状态栏）
│       ├── cover.go            # 24×24 半块字符封面与 256 色量化
│       ├── styles.go / util.go # 配色与宽度/滚动工具
│       └── *_test.go           # 布局不变量与模型测试
├── testdata/                   # 4 首演示/冒烟测试曲（合成音频）
├── internal/library/testdata/  # 7 种格式的标签/时长夹具
├── docs/                       # 截图与静态交互原型
├── go.mod / go.sum
└── README.md
```

数据流：

```
键盘 / 200ms tick / mpv 事件 / 封面加载完成
        │
        ▼
  Bubble Tea Model.Update ──tea.Cmd──▶ mpv.Client ──JSON IPC──▶ mpv 子进程
        │
        ▼
     View() 全屏渲染
```

- mpv 启动参数：`--idle=yes --no-video --no-terminal --no-config --input-default-bindings=no --input-ipc-server=$TMPDIR/music-tui-<pid>.sock`。
- 每条 IPC 命令带 `request_id`，响应按 id 配对；`end-file` / `file-loaded` 等事件进入 channel，由 `Update` 统一消费。
- 队列目前由 Go 模型持有，每次切歌执行一次 `loadfile ... replace`；因此还没有 gapless，这部分会在 M2 下沉给 mpv playlist。

## 开发与测试

```sh
go test ./...
go test -race ./...
go vet ./...
```

- **internal/library**：标签与时长（7 种格式夹具）、增量缓存（新增/修改/删除/强制刷新/损坏恢复）、损坏音频回落、拼音搜索与排序、封面缓存。
- **internal/ui**：5 种终端尺寸 × 多种界面状态的行列宽度不变量；搜索、排序保持光标、下一首提示、真实封面异步加载、TrueColor / 256 色 / 16 色路径。
- **internal/mpv**：用真实 mpv（`--ao=null`）验证 load、pause、seek、自然播完、音量、坏文件；找不到 mpv 时自动跳过。

测试媒体全部由脚本生成（ffmpeg 正弦波 + PIL 绘制的封面），不含版权音乐或个人数据。

## 已知限制与路线图

**当前限制**

- 没有 gapless 无缝播放；队列、随机、循环逻辑都在 Go 模型里。
- 不保存退出时的队列、播放位置和排序方式（排序可用 `-sort` 指定）。
- 没有歌词、歌单/收藏、多实例或远程控制。
- 封面只支持字符马赛克，尚未接 kitty / sixel / iTerm2 图形协议；WAV 不提取内嵌封面。
- 仅在 macOS arm64 上验证，未做 Windows 支持。

**M2 计划**

- 把队列下沉给 mpv playlist：实现 gapless 无缝播放，并简化随机/循环逻辑。
- 持久化播放位置与上次队列，启动可续播。
- 继续打磨大曲库启动体验与错误提示。

**更远**

- 歌词（LRC/内嵌）、收藏与歌单、封面图形协议、Linux 验证。

## 技术栈与致谢

- [Bubble Tea](https://github.com/charmbracelet/bubbletea) / [Lip Gloss](https://github.com/charmbracelet/lipgloss) — TUI 状态机与样式
- [mpv](https://mpv.io/) — 解码与音频输出
- [dhowden/tag](https://github.com/dhowden/tag) — 音频标签读取
- [mozillazg/go-pinyin](https://github.com/mozillazg/go-pinyin) — 拼音与首字母
- [go-runewidth](https://github.com/mattn/go-runewidth) — 东亚宽字符宽度
- [golang.org/x/image](https://pkg.go.dev/golang.org/x/image) — 封面缩放

## License

[MIT](LICENSE) © 2026 music-tui contributors
