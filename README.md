# StudyBoard · 期末复习工作区

[简体中文](README.md) · [English](README.en.md)

StudyBoard 从 Obsidian Vault 读取复习资料和日程。学习记录保留在 Markdown 和 YAML 中，服务按需扫描，不另建数据库。布局、主题与设置只保存在当前浏览器。首页、规划、目录、阅读和上传都可在没有 AI 的情况下使用。

## 第一次使用

1. 把压缩包解压到自己可写的文件夹，把包内的 `vault-template/` 内容复制为 `StudyVault/`（或从 release 附带的模板库文件夹复制）。双击 `StudyBoard.exe` 指向该目录即可打开浏览器。
2. 用 Obsidian 的「打开本地仓库」选中 `StudyVault`。先在网页首页打开资料，做完题再展开答案，点答案中的链接回到对应知识点；掌握度也可以直接在网页上点选。
3. 课程结构自行搭建：`Templates/` 内有课程、章节、知识点、考试、计划等模板，复制到 `课程/` 目录按需填写。
4. 把 `Templates/考试.md` 复制到课程目录，重命名为「期末考试.md」，填入老师公布的 `date`，例如 `2027-01-08T09:00`。按需填写 `scope: ["一维随机变量", "参数估计"]`，空列表统计全课。
5. 保持程序窗口打开。停止时按 Ctrl+C。再次双击会读取同一份资料。更换程序版本时请保留原来的 StudyVault 并定期备份。

**已有 Vault**　可把文件夹直接拖到程序图标上，或在命令行运行以下命令。使用 `-vault` 时在浏览器打开窗口中显示的网址，默认是 [本地工作区](http://127.0.0.1:7645)。

```powershell
.\StudyBoard.exe -vault "D:\Notes\现有库"
.\StudyBoard.exe -vault "D:\Notes\新复习库" -port 7646
```

## 使用工作区

- 拖动桌面标签到面板边缘拆分，到标签栏合并。目录与 Agent 面板宽度固定（默认 320/390 像素，可在设置中调整默认值），内容面板瓜分剩余空间，拖拽分屏不会挤压目录。工具栏支持并排阅读与重置布局。宽度不超过 720 像素时改用单窗格。
- 目录是一棵真实嵌套树：章节目录显示时去掉数字前缀，`_index`/`_course` 显示为其标题；课程树默认展开，`Inbox/DDL/规划/Templates` 等工作目录归拢到底部折叠区。概念笔记的图标按掌握度着色（红=未学，琥珀=初识，紫蓝=理解，绿=掌握/熟练），悬停可看档位。支持按文件和路径搜索，命中分支自动展开。
- 规划页顶部是整月日历：到期按状态着色（逾期红、今天描边、考试专属徽标），点某天可让下方时间线只看那天。首页和规划里的条目点击即打开源笔记；页面显示时按设置中的间隔自动刷新（默认 1 分钟，切回页面立即刷新），无需手动操作。
- 阅读页面包屑有编辑按钮：进入编辑器修改整篇 Markdown，Ctrl+S 或「保存」写回；文件在 Obsidian 等处被改动时会拒绝保存并提示重新打开，不会覆盖他人修改。知识点笔记的页头有 0–4 掌握度步进器，点击即存，统计即时更新。
- 上传、拖入、拍照或粘贴的文件进入 `Inbox/YYYY-MM-DD/`。单次上传请求上限 64 MiB，同名自动编号。移除对话中的附件不会删除原件。上传不触发模型。
- 顶栏齿轮打开设置面板：主题（跟随系统/浅色/深色）、自动刷新间隔、目录宽度、日历周起始、编辑字号。设置与布局保存在当前浏览器。

## 库协议

`_course.md` 定义课程，`_index.md` 定义章节。子笔记可继承课程、章节，或在 frontmatter 中写 `course` 与 `chapter`。每门课建议使用唯一的 name。知识点 `type: concept` 的 `mastery` 取 0 至 4，留空为未评估；已掌握数按 3 或 4 统计，分母包括未评估的知识点。计划进度按勾选任务数计算。看板不回写进度、逾期标记和倒计时。

- `type: plan`、`daily`、`deadline`、`assignment` 收录任务。其他笔记可用 `#todo` 加入规划，`#local` 只留在原文。任务示例见库内「使用指南」。
- 日期字段包括考试的 `date`、截止事项的 `due`、展示的 `present_at`。只填年月日表示全天，带时间的截止事项按具体时刻计算。完成时写 `status: done`。
- `type: resource` 可标记速查表、自测等资料。模板、Inbox 等目录默认不参与统计，仍然可以打开。
- 在 Vault 根目录的 `protocol.config.yaml` 中把新类型映射到已有视图。以下示例让实验报告使用自定义截止字段。新增一种全新的界面仍需修改代码。

```yaml
types:
  lab: {view: deadline, date_field: report_at, collect_tasks: true}
```

## 交互自测

在 Markdown 笔记中插入以下代码块。每题提供 2 到 8 个纯文本选项，`answer` 从 1 开始。可选字段 `next` 填写下一篇笔记相对 Vault 根目录的完整路径（含 `.md`），提交后即可跳转。

```quiz
{
  "question": "3 × 4 = ?",
  "options": ["7", "12", "16"],
  "answer": 2,
  "explanation": "4 + 4 + 4 = 12"
}
```

选择后点击「提交答案」查看解析，点击「再做一次」可重试。记录保存在当前浏览器，按资料库、笔记路径和题目所在行区分。移动题目或修改题干、选项、答案会重置显示的记录。不会自动修改掌握度。答案保存在笔记原文中，适合自测。
## 视频课程

点击「视频」，选择课程并粘贴 B 站多 P 视频长链接或 BV 号。点击「解析分 P」会向 B 站请求公开目录，仅发送 BV 号。短链接请先在浏览器打开。目录接口不可用时，可展开手动输入区，每行填一个标题，也可用 `P3 条件概率` 指定编号。手动输入非空时优先使用它。

核对推荐位置，用下拉框改选课程、章节或知识点，点加号可再关联一个位置。未关联的分 P 将跳过。导入后可在对应笔记、课程导航或「视频」里跳转到原站，手动标记看完。可导入多个 BV。重新导入同一课程的同一 BV 时，优先按 cid 复用关联和观看标记，手动目录按分 P 编号匹配。保存调整会替换该视频在本课的记录。

关联与观看标记保存在 Vault 根目录的 `.studyboard-videos.json`，备份时请包含隐藏文件。匹配在本机进行。可在课程目录添加 `视频匹配词.md`，使用两列 Markdown 表格，左列为笔记标题或 Vault 相对路径，右列为逗号分隔的关键词。同一标题对应多篇笔记时请填写路径。

## Agent

点击工具栏的 Agent 与复习助手对话：讲解概念、解题、检查步骤都在同一个入口，优先依据 Vault 资料并标注出处。用 @ 搜索章节目录、笔记或文件，输入 `@条件概率#定义` 或 `@讲义.pdf#2` 再选匹配项；一次最多引用 12 项，引用课程内文件会自动把对话绑定到该课程。可在输入框粘贴题目截图或用相机按钮选择图片。

会话按角色和课程目录隔离。刷新页面会清空界面对话，点击「新对话」可重置当前会话。

| 启动参数 | 运行方式 |
| --- | --- |
| `-agent herdr` | 默认。需要 PATH 中可用的 hc，以及 `~/.config/herdr-core/templates/`（Windows 为 `%APPDATA%\herdr-core\templates\`）里安装的角色模板；仓库 `hc-templates/` 提供参考副本。 |
| `-agent off` | 关闭模型请求，保留资料、上传与掌握度编辑功能。 |
| `-agent-write` | 额外开放「资料整理」「复习维护」两个维护角色。所有角色默认以全部工具运行（可读写文件、执行命令），可能修改 Vault 内容。 |

角色由 hc 模板定义，所有进程均由 hc 托管。Pi 使用专属 RPC，下面的模板使用结构化 JSONL，其他模板沿用 hc run/send。请核对答案和引用，开启写入前先备份。

### Codex 和 DeepSeek Harness

将 `hc-templates/study-codex.md` 或 `hc-templates/study-dsh.md` 复制到上述模板目录，刷新后选择对应角色。确保 hc 的 PATH 中有 `sh`（Windows 可用 Git Bash）和对应 CLI。先在同一环境配置登录或模型。DSH 的 headless 配置可能与桌面版不同。

保持示例中的 `command:` 参数及顺序。需要禁用 Codex 后台服务时可改用 `codex --no-daemon exec --sandbox read-only --json`。两种适配器仅支持只读模式，每轮通过 hc 启动 CLI，使用系统临时目录传递输入和 JSONL 输出，正常结束后删除。服务异常退出可能留下临时文件。仅在内存中保留续聊 ID，服务重启后开始新会话。

## 手机访问

默认仅限本机。若要从同一可信局域网访问，需准备与电脑私网 IPv4 匹配、且手机已信任的 HTTPS 证书，私钥和证书放在 Vault 外。以下为示例，替换成实际地址与路径。

```powershell
.\StudyBoard.exe -vault ".\StudyVault" -listen <局域网IP> -cert "<证书目录>\cert.pem" -key "<证书目录>\key.pem"
```

在手机浏览器打开终端显示的 HTTPS 地址。

## 源码构建

需要 Go 1.25 或更新版本、Node.js 24 和 npm。在项目根目录运行以下命令。

```powershell
npm --prefix web ci
npm --prefix web run build
go test ./...
go build -trimpath -ldflags="-s -w" -o StudyBoard.exe ./cmd/studyboard
```

Go 侧保持 `gofmt`、`go vet`、`go test` 全绿。前端、PDF 支持文件、Vault 模板与角色模板都嵌入 Go 程序，部署无需 Node.js 或 Go。

## 隐私

构建产物 `assets/web/dist/`、个人学习资料与运行时数据通过 `.gitignore` 排除在版本库之外；`vault-template` 只包含通用模板与一个可删除的中性示例课程。

## 常驻部署（可选）

开发机上是 systemd 用户服务托管：`deploy/studyboard.service` 复制到
`~/.config/systemd/user/` 后执行 `systemctl --user daemon-reload &&
systemctl --user enable --now studyboard.service`；更新版本 = 覆盖二进制后
`systemctl --user restart studyboard`。外网入口由 `tailscale serve` 转发。
