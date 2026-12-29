# StudyBoard · Exam Review Workspace

[简体中文](README.md) · [English](README.en.md)

StudyBoard reads review material and schedules from an Obsidian Vault. Study records stay in Markdown and YAML; the service scans on demand and keeps no database. Layout, theme and settings live only in the current browser. Home, planner, explorer, reading and upload all work without AI.

## First run

1. Unpack the archive into a writable folder. Double-click `StudyBoard.exe`; it creates a `StudyVault` folder next to itself and opens the browser. An existing folder of the same name is read as-is — templates are never written back into it.
2. Open `StudyVault` in Obsidian via "Open folder as vault". Open material on the home page, finish the exercises before expanding the answers, and follow the links inside an answer back to the knowledge point; mastery can also be tapped directly in the web UI.
3. Build your course structure yourself: `Templates/` contains course, chapter, concept, exam and plan templates. Copy them into the `课程/` directory and fill them in.
4. Copy `Templates/考试.md` into the course directory, rename it to `期末考试.md`, and fill in the announced `date`, e.g. `2027-01-08T09:00`. Optionally restrict statistics with `scope: ["一维随机变量", "参数估计"]`; an empty list covers the whole course.
5. Keep the program window open. Stop with Ctrl+C. Starting again reads the same vault. When upgrading, keep the existing StudyVault and back it up regularly.

**Existing vault**　Drop a folder onto the program icon, or run:

```powershell
.\StudyBoard.exe -vault "D:\Notes\ExistingVault"
.\StudyBoard.exe -vault "D:\Notes\NewVault" -port 7646
```

With `-vault`, open the URL shown in the console (default [local workspace](http://127.0.0.1:7645)).

## Using the workspace

- Drag desktop tabs to a panel edge to split, onto the tab bar to merge. The explorer and Agent panels keep fixed widths (320/390 px by default, adjustable in Settings); content panels share the remaining space, and drag-splits never squeeze the explorer. The toolbar offers side-by-side reading and a layout reset. Below 720 px width the UI becomes a single-pane mobile layout.
- The explorer is a real nested tree: chapter folders drop their numeric prefixes for display, `_index`/`_course` render as their titles; the course tree starts expanded, while working directories (`Inbox/DDL/规划/Templates`) collapse into a section at the bottom. Concept-note icons are tinted by mastery (red = not learned, amber = acquainted, violet = understood, green = mastered/skilled); hover shows the level. Search by file or path; matching branches expand automatically.
- The planner page opens with a full-month calendar: deadlines colored by state (overdue red, today ringed, exams with their own badge). Click a day to filter the timeline below to it. Home and planner rows open the source note. The page refreshes itself in the background at the configured interval (1 minute by default; returning to the tab refreshes immediately) — no manual refresh anywhere.
- The reading pane has an edit button in the breadcrumb: the editor changes the whole Markdown file, Ctrl+S or "Save" writes it back. If the file changed in Obsidian or elsewhere, saving is refused with a prompt to reopen — other people's edits are never overwritten. Concept notes show a 0–4 mastery stepper in the note header; a click stores and statistics update at once.
- Uploaded, dropped, photographed or pasted files land in `Inbox/YYYY-MM-DD/`. Each upload request is capped at 64 MiB; duplicate names get numeric suffixes. Removing an attachment from a conversation never deletes the original. Uploads never trigger the model.
- The gear in the toolbar opens Settings: theme (system/light/dark), background refresh interval, explorer width, calendar week start, editor font size. Settings and layout live in the current browser.

## Vault protocol

`_course.md` defines a course, `_index.md` a chapter. Child notes inherit course and chapter, or set `course` and `chapter` in frontmatter. Use a unique `name` per course. Concepts (`type: concept`) carry `mastery` 0–4; empty means unassessed. Mastered counts as 3 or 4; the denominator includes unassessed concepts. Plan progress follows checked tasks. Boards never write progress, overdue marks or countdowns back.

- `type: plan`, `daily`, `deadline` and `assignment` notes contribute tasks. Any other note can opt in with `#todo`; `#local` keeps a task out of the boards. Examples live in the vault's 使用指南.
- Date fields: exam `date`, deadline `due`, presentation `present_at`. Date-only means all day; deadlines with a time are measured to the minute. Completion is `status: done`.
- `type: resource` marks reference sheets and self-tests. Templates and Inbox are excluded from statistics by default but remain readable.
- Map new types onto existing views in `protocol.config.yaml` at the Vault root:

```yaml
types:
  lab: {view: deadline, date_field: report_at, collect_tasks: true}
```

## Interactive quizzes

Add a fenced block to a Markdown note. Use 2–8 plain-text options and a one-based `answer`. An optional `next` field can point to the next note by its full Vault-relative path including `.md`.

```quiz
{
  "question": "3 × 4 = ?",
  "options": ["7", "12", "16"],
  "answer": 2,
  "explanation": "4 + 4 + 4 = 12"
}
```

Submit to reveal the explanation, retry or open the next note. The browser remembers results per Vault, note path and source line. Moving the block or changing the question, choices or answer resets the displayed score. Attempts leave mastery unchanged. Answers remain visible in the Markdown source.
## Video courses

Open 视频, select a course and paste a full Bilibili video URL or BV ID. Only the BV ID is sent to Bilibili to request public part metadata. Expand short URLs in a browser first. If lookup fails, enter one title per line, optionally prefixed with a number such as `P3 Probability`. A nonempty manual list takes precedence.

Review the local title matches, adjust the course, chapter or concept targets, and use + to assign multiple notes. Unassigned parts are skipped. Open links on Bilibili and mark them watched manually. Reimporting the same BV in the same course replaces its entries after confirmation and preserves matches and progress by cid, or by part number for manual lists.

Include the hidden Vault file `.studyboard-videos.json` in backups. An optional two-column Markdown table in the course's `视频匹配词.md` can associate unique note titles or Vault-relative paths with comma-separated keywords.

## Agent

Click Agent in the toolbar to talk with the study assistant: explanations, problem solving and step checking share one entry, grounded in Vault material with cited sources. Use @ to search chapter folders, notes or files — type `@条件概率#定义` or `@讲义.pdf#2` and pick a match; up to 12 references per turn. Referencing a file inside a course binds the conversation to that course automatically.

Sessions are separate per role and course directory. Refreshing clears the visible transcript. Use New chat to reset the selected session.

| Flag | Behavior |
| --- | --- |
| `-agent herdr` | Default. Requires `hc` on PATH plus at least one declared backend CLI (default `pi`, declared by the `command:` field of the role templates). |
| `-agent off` | Disable model requests; material, upload and mastery editing remain. |
| `-agent-write` | Additionally enable the ingest/curator maintenance roles. All roles run with the full toolset by default (file writes, shell), and may modify vault content. |

All roles are hc templates and all processes run under hc. Pi uses RPC, the templates below use JSONL, and other commands use hc run/send. Verify answers and citations and back up before enabling writes.

### Codex and DeepSeek Harness

Copy `hc-templates/study-codex.md` or `hc-templates/study-dsh.md` to the hc template directory (`~/.config/herdr-core/templates/` or `%APPDATA%\herdr-core\templates\` on Windows). Refresh and select the role. Make sure hc can find `sh` (Git Bash on Windows) and the CLI on PATH. Configure authentication and a model in that environment first. DSH headless settings can differ from the desktop app.

Keep the example command and argument order. For Codex installations requiring daemon-free execution, use `codex --no-daemon exec --sandbox read-only --json`. Both adapters are read-only. Each turn runs under hc with input and JSONL output in a temporary directory removed after the turn. A crash may leave temporary files behind. Session IDs live in memory and reset on server restart.

## Mobile access

Loopback only by default. For a trusted LAN, prepare an HTTPS certificate matching the machine's private IPv4 and trusted by the phone; keep the key outside the Vault. Example:

```powershell
.\StudyBoard.exe -vault ".\StudyVault" -listen <LAN-IP> -cert "<cert-dir>\cert.pem" -key "<cert-dir>\key.pem"
```

Open the HTTPS address shown in the console on the phone.

## Building from source

Requires Go 1.25+, Node.js 24 and npm. From the project root:

```powershell
npm --prefix web ci
npm --prefix web run build
go test ./...
go build -trimpath -ldflags="-s -w" -o StudyBoard.exe ./cmd/studyboard
```

The Go side stays `gofmt`/`go vet`/`go test` clean. The frontend, PDF support files, vault templates and role templates are embedded into the Go binary; deployment needs neither Node.js nor Go.

## Privacy

Build output `assets/web/dist/`, personal study material and runtime data stay out of version control via `.gitignore`; `vault-template/` ships only generic templates plus one removable neutral sample course; agent role prompts live in `hc-templates/`.
