import { createRoot } from "react-dom/client";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import {
  DockviewReact,
  themeLight,
  themeDark,
  type DockviewApi,
  type IDockviewPanelProps,
} from "dockview-react";
import {
  LibraryBig,
  House,
  CalendarDays,
  MessagesSquare,
  Search,
  Files,
  Upload,
  Camera,
  RotateCcw,
  Columns2,
  Cog,
  FolderOpen,
  NotebookPen,
  FileText,
  ImageIcon,
  Paperclip,
  ChevronRight,
  Monitor,
  Moon,
  Sun,
  X,
  Timer,
} from "lucide-react";
import { Reader, base, kind } from "./Reader";
import { VideoButton, VideoProvider } from "./Videos";
import "dockview-react/dist/styles/dockview.css";
import "./style.css";
import { Agent, useChat, uploadFile } from "./Agent";

import { Schedule, Metadata, MASTERY, type Summary, type Settings } from "./Schedule";
import { Countdown } from "./Countdown";
const small = matchMedia("(max-width: 720px)");
const scheme = matchMedia("(prefers-color-scheme: dark)");
type Theme = "auto" | "light" | "dark";
const themeOrder: Theme[] = ["auto", "light", "dark"];

function loadTheme(): Theme {
  try {
    const t = localStorage.getItem("sb.theme");
    if (t === "light" || t === "dark") return t;
  } catch {}
  return "auto";
}
function paintTheme(t: Theme) {
  document.documentElement.dataset.theme =
    t === "auto" ? (scheme.matches ? "dark" : "light") : t;
}
paintTheme(loadTheme());

const settingDefaults: Settings = {
  refreshMs: 60000,
  explorerWidth: 320,
  weekStart: 1,
  editorFont: 14,
};
function loadSettings(): Settings {
  try {
    return { ...settingDefaults, ...JSON.parse(localStorage.getItem("sb.settings") || "{}") };
  } catch {
    return settingDefaults;
  }
}

type Index = { id: string; files: string[]; overview: Summary };
type Board = Index & {
  open: (path: string, anchor?: string) => void;
  recent: string[];
  go: (p: "home" | "planner") => void;
  chat: ReturnType<typeof useChat>;
  upload: () => void;
  refresh: () => void;
  settings: Settings;
  patch: (p: Partial<Settings>) => void;
};
const Vault = createContext<Board>(null!);
const types = {
  note: NotebookPen,
  pdf: FileText,
  image: ImageIcon,
  other: Paperclip,
};

const WORK_DIRS = new Set([
  "Inbox",
  "Templates",
  "DDL",
  "规划",
  "00-Inbox",
  "99-Templates",
  "模板",
  "99-模板",
]);
const pretty = (seg: string) => seg.replace(/^\d{1,2}-/, "");
const natural = (a: string, b: string) =>
  a.localeCompare(b, "zh-Hans-CN", { numeric: true });
const isMeta = (p: string) => /^_(index|course)\.md$/.test(base(p));

type TreeNode = {
  seg: string;
  path: string;
  dirs: Map<string, TreeNode>;
  files: string[];
};

function buildTree(paths: string[]): TreeNode {
  const root: TreeNode = { seg: "", path: "", dirs: new Map(), files: [] };
  for (const p of paths) {
    const parts = p.split("/");
    let node = root;
    for (let i = 0; i < parts.length - 1; i++) {
      const path = parts.slice(0, i + 1).join("/");
      let child = node.dirs.get(parts[i]);
      if (!child) {
        child = { seg: parts[i], path, dirs: new Map(), files: [] };
        node.dirs.set(parts[i], child);
      }
      node = child;
    }
    node.files.push(p);
  }
  return root;
}

// Open a details section on first render, then leave it to the user.
function openOnce(el: HTMLDetailsElement | null) {
  if (el && !el.dataset.init) {
    el.open = true;
    el.dataset.init = "1";
  }
}

function FileRow({
  path,
  depth,
  openFile,
  overview,
}: {
  path: string;
  depth: number;
  openFile: (p: string) => void;
  overview: Summary;
}) {
  const Icon = types[kind(path)];
  const m = overview.notes[path]?.mastery;
  const label = base(path).replace(/\.md$/i, "");
  return (
    <button
      className={"file " + kind(path) + (m != null ? " m" + m : "")}
      style={{ paddingLeft: 19 + depth * 14 }}
      title={path + (m != null ? " · 掌握 " + MASTERY[m] : "")}
      onClick={() => openFile(path)}
    >
      <Icon />
      <span>{label}</span>
    </button>
  );
}

function DirNode({
  node,
  depth,
  openFile,
  overview,
  forceOpen,
}: {
  node: TreeNode;
  depth: number;
  openFile: (p: string) => void;
  overview: Summary;
  forceOpen: boolean;
}) {
  const dirs = Array.from(node.dirs.values()).sort((a, b) =>
    natural(a.seg, b.seg),
  );
  const files = node.files.filter((f) => !isMeta(f));
  const index =
    node.files.find((f) => base(f) === "_index.md") ??
    node.files.find((f) => base(f) === "_course.md");
  const label = index
    ? pretty(overview.notes[index]?.title ?? pretty(node.seg))
    : pretty(node.seg);
  return (
    <details
      className="tdir"
      open={forceOpen || undefined}
      ref={forceOpen ? undefined : openOnce}
    >
      <summary title={node.path} style={{ paddingLeft: depth * 14 }}>
        <ChevronRight />
        <FolderOpen />
        {label}
      </summary>
      {/* Own files sit directly under the label; folders follow. */}
      {files.map((f) => (
        <FileRow key={f} path={f} depth={depth + 1} openFile={openFile} overview={overview} />
      ))}
      {dirs.map((d) => (
        <DirNode
          key={d.path}
          node={d}
          depth={depth + 1}
          openFile={openFile}
          overview={overview}
          forceOpen={forceOpen}
        />
      ))}
    </details>
  );
}

function Explorer() {
  const { files, open: openFile, overview } = useContext(Vault);
  const [query, set] = useState("");
  const [deferredQuery, setDeferredQuery] = useState("");
  const courses = Object.values(overview.notes)
    .filter((n) => n.view === "course")
    .map((n) => ({
      dir: n.path.slice(0, n.path.lastIndexOf("/")),
      title: n.title || pretty(n.path.split("/").slice(-2, -1)[0]),
    }))
    .sort((a, b) => natural(a.title, b.title));
  // pinned course: the tree shows only that course; the choice survives reloads
  const [course, setCourse] = useState(() => {
    try {
      return localStorage.getItem("sb.explorer.course") ?? "";
    } catch {
      return "";
    }
  });
  function pickCourse(dir: string) {
    setCourse(dir);
    try {
      localStorage.setItem("sb.explorer.course", dir);
    } catch {}
  }
  useEffect(() => {
    const timer = setTimeout(() => setDeferredQuery(query), 200);
    return () => clearTimeout(timer);
  }, [query]);
  const search = !!deferredQuery;
  const scoped =
    !!course &&
    !search &&
    files.some((f) => f.startsWith(course + "/"));
  const results = deferredQuery
    ? files.filter((p) => p.toLowerCase().includes(deferredQuery.toLowerCase()))
    : scoped
      ? files.filter((p) => p.startsWith(course + "/"))
      : files;
  const content: string[] = [];
  const work: string[] = [];
  const loose: string[] = [];
  for (const p of results) {
    const slash = p.indexOf("/");
    if (slash < 0) loose.push(p);
    else if (WORK_DIRS.has(p.slice(0, slash))) work.push(p);
    else content.push(p);
  }
  const tree = buildTree(content);
  return (
    <div className="explorer">
      <div className="row">
        <strong>文件库</strong>
        <small>{search || scoped ? results.length : files.length}</small>
        <i />
      </div>
      <div className="coursebar">
        <button
          className={scoped || search ? "" : "active"}
          title="显示全部内容"
          onClick={() => pickCourse("")}
        >
          全部
        </button>
        {courses.map((c) => (
          <button
            key={c.dir}
            className={course === c.dir && !search ? "active" : ""}
            title={"固定到 " + c.title}
            onClick={() => pickCourse(course === c.dir ? "" : c.dir)}
          >
            {c.title}
          </button>
        ))}
      </div>
      <label className="search">
        <Search />
        <input
          aria-label="搜索文件"
          placeholder="搜索文件或章节"
          value={query}
          onChange={(e) => set(e.target.value)}
        />
      </label>
      <div className="list">
        {!results.length && (
          <p>{query ? "没有匹配的文件" : "上传一份笔记或课件开始学习。"}</p>
        )}
        {content.length > 0 && (
          <>
            {tree.files
              .filter((f) => !isMeta(f))
              .sort((a, b) => natural(base(a), base(b)))
              .map((f) => (
                <FileRow key={f} path={f} depth={0} openFile={openFile} overview={overview} />
              ))}
            {Array.from(tree.dirs.values()).map((d) => (
              <DirNode
                key={d.path}
                node={d}
                depth={0}
                openFile={openFile}
                overview={overview}
                forceOpen={search || !!scoped}
              />
            ))}
          </>
        )}
        {loose.length > 0 && (
          <details
            className="tdir"
            open={search || undefined}
            ref={search ? undefined : openOnce}
          >
            <summary title="/">
              <ChevronRight />
              <FolderOpen />
              根目录文件
            </summary>
            {[...loose]
              .sort((a, b) => natural(base(a), base(b)))
              .map((f) => (
                <FileRow key={f} path={f} depth={1} openFile={openFile} overview={overview} />
              ))}
          </details>
        )}
        {work.length > 0 && (
          <details
            className="tdir"
            open={search || undefined}
            ref={search ? undefined : openOnce}
          >
            <summary title="工作目录">
              <ChevronRight />
              <FolderOpen />
              工作目录
              <small>{work.length}</small>
            </summary>
            <DirNode
              node={buildTree(work)}
              depth={1}
              openFile={openFile}
              overview={overview}
              forceOpen={search}
            />
          </details>
        )}
      </div>
    </div>
  );
}

function Viewer({ params }: { params: { path: string; anchor?: string } }) {
  const { id, files, open, overview, refresh, settings } = useContext(Vault);
  return (
    <Reader
      vault={id}
      meta={
        <Metadata path={params.path} overview={overview} open={open} refresh={refresh} />
      }
      anchor={params.anchor}
      path={params.path}
      files={files}
      open={open}
      refresh={refresh}
      editorFont={settings.editorFont}
    />
  );
}

function Start() {
  const { files, open, upload } = useContext(Vault);
  return (
    <div className="start">
      <div className="cover">
        <LibraryBig />
      </div>
      <h1>{files.length ? "选择一份资料，开始阅读" : "从第一份资料开始"}</h1>
      <p>笔记、课件和题目图片都可以在这里打开。</p>
      {files.length ? (
        <button className="action" onClick={() => open(files[0])}>
          打开 {base(files[0])}
        </button>
      ) : (
        <button className="action" onClick={upload}>
          上传文件
        </button>
      )}
    </div>
  );
}

function AgentPanel() {
  const v = useContext(Vault);
  return <Agent {...v} />;
}
function Home() {
  return <Schedule {...useContext(Vault)} page="home" />;
}
function Planner() {
  return <Schedule {...useContext(Vault)} page="planner" />;
}
function CountdownPanel() {
  const v = useContext(Vault);
  return v ? <Countdown {...v} /> : null;
}
const components = {
  home: Home,
  planner: Planner,
  countdown: CountdownPanel,
  agent: AgentPanel,
  explorer: Explorer,
  viewer: (p: IDockviewPanelProps) => (
    <Viewer params={{ path: p.params.path, anchor: p.params.anchor }} />
  ),
  start: Start,
};
function draw(api: DockviewApi, files: string[], useHome: boolean) {
  api.clear();
  api.addPanel({
    id: "files",
    title: "目录",
    component: "explorer",
    initialWidth: 320,
  });
  if (useHome)
    api.addPanel({
      id: "home",
      title: "首页",
      component: "home",
      position: { referencePanel: "files", direction: "right" },
    });
  else {
    const path = files.find((x) => kind(x) === "note") ?? files[0];
    api.addPanel({
      id: path ? "doc:" + path : "start",
      title: path ? base(path) : "阅读",
      component: path ? "viewer" : "start",
      params: { path },
      position: { referencePanel: "files", direction: "right" },
    });
  }
  api.getPanel("files")?.api.setSize({ width: 320 });
}

function App() {
  const [vault, set] = useState<Index>();
  const [mobile, resize] = useState(small.matches);
  const [current, show] = useState("");
  const [anchor, locate] = useState("");
  const [inChat, chooseChat] = useState(false);
  const [page, navigate] = useState<"home" | "planner" | "countdown" | null>(null);
  const [recent, remember] = useState<string[]>([]);
  const [theme, setTheme] = useState<Theme>(loadTheme);
  const [dark, setDark] = useState(scheme.matches);
  const [cfg, setCfg] = useState<Settings>(loadSettings);
  const [cfgOpen, showCfg] = useState(false);
  const [, tick] = useState(0);
  const patch = useCallback(function patch(p: Partial<Settings>) {
    setCfg((c) => {
      const n = { ...c, ...p };
      try {
        localStorage.setItem("sb.settings", JSON.stringify(n));
      } catch {}
      return n;
    });
  }, []);
  const started = useRef(false);
  const lastScan = useRef("");
  const chat = useChat();
  const go = useCallback(function go(to: "home" | "planner" | "countdown") {
    chooseChat(false);
    navigate(to);
    show("");
    const a = api.current;
    if (!a) return;
    if (a.hasMaximizedGroup()) a.exitMaximizedGroup();
    const tab = a.getPanel(to);
    if (tab) {
      tab.api.setActive();
      return;
    }
    const ref = a.panels.find((p) => p.id !== "files" && p.id !== "agent");
    a.addPanel({
      id: to,
      title: to === "home" ? "首页" : to === "planner" ? "规划" : "倒计时",
      component: to,
      position: ref
        ? { referencePanel: ref.id, direction: "within" }
        : a.getPanel("files")
          ? { referencePanel: "files", direction: "right" }
          : undefined,
    });
  }, []);
  function hasBoard(s: Summary) {
    return (
      !!s.events.length ||
      Object.values(s.notes).some(
        (n) => n.view === "course" || n.view === "plan" || n.view === "exam",
      )
    );
  }

  const chatPane = useCallback(function chatPane() {
    const a = api.current;
    navigate(null);
    chooseChat(true);
    if (!a) return;
    if (a.hasMaximizedGroup()) a.exitMaximizedGroup();
    const old = a.getPanel("agent");
    if (old) {
      old.api.setActive();
      return;
    }
    a.addPanel({
      id: "agent",
      title: "Agent",
      component: "agent",
      initialWidth: 390,
      position: a.activePanel
        ? { referencePanel: a.activePanel.id, direction: "right" }
        : undefined,
    });
    a.getPanel("agent")?.api.setSize({ width: 390 });
  }, []);
  const [msg, notice] = useState("");
  const [busy, loading] = useState(false);
  const api = useRef<DockviewApi | undefined>(undefined);
  // Sticky widths for the edge panels: sash drags update them, structural
  // changes (drag splits) snap them back.
  const edge = useRef({ files: cfg.explorerWidth, agent: 390 });
  // Widths we set ourselves, so background layout events never memorize them.
  const lastSet = useRef({ files: 0, agent: 0 });
  useEffect(() => {
    edge.current.files = cfg.explorerWidth;
    const id = requestAnimationFrame(() => {
      pinEdges(api.current);
      tick((t) => t + 1);
    });
    return () => cancelAnimationFrame(id);
  }, [cfg.explorerWidth]);
  function rememberEdges(a: DockviewApi) {
    const f = a.getPanel("files");
    if (f && f.api.width !== lastSet.current.files)
      edge.current.files = Math.min(520, Math.max(220, f.api.width));
    const g = a.getPanel("agent");
    if (g && g.api.width !== lastSet.current.agent)
      edge.current.agent = Math.min(560, Math.max(280, g.api.width));
  }
  function pinEdges(a: DockviewApi | undefined) {
    const f = a?.getPanel("files");
    if (f) {
      f.api.setSize({ width: edge.current.files });
      lastSet.current.files = edge.current.files;
    }
    const g = a?.getPanel("agent");
    if (g) {
      g.api.setSize({ width: edge.current.agent });
      lastSet.current.agent = edge.current.agent;
    }
  }
  const input = useRef<HTMLInputElement>(null),
    camera = useRef<HTMLInputElement>(null);
  const key = "studyboard.layout.1." + vault?.id;
  const refresh = useCallback(async () => {
    try {
      const r = await fetch("/api/files");
      if (!r.ok) throw Error();
      const v: Index = await r.json();
      if (!started.current) {
        started.current = true;
        if (small.matches && hasBoard(v.overview)) navigate("home");
        try {
          const recent = JSON.parse(
            localStorage.getItem("sb.read." + v.id) || "[]",
          );
          if (Array.isArray(recent))
            remember(recent.filter((f) => v.files.includes(f)));
        } catch {}
      }
      const fp = JSON.stringify(v);
      if (fp !== lastScan.current) {
        lastScan.current = fp;
        if (!started.current) {
          started.current = true;
          if (small.matches && hasBoard(v.overview)) navigate("home");
          try {
            const recent = JSON.parse(
              localStorage.getItem("sb.read." + v.id) || "[]",
            );
            if (Array.isArray(recent))
              remember(recent.filter((f) => v.files.includes(f)));
          } catch {}
        }
        set(v);
      }
      return v;
    } catch {
      notice("无法读取文件库，请检查服务后刷新。");
    }
  }, []);
  useEffect(() => {
    paintTheme(theme);
    const flip = () => {
      setDark(scheme.matches);
      paintTheme(theme);
    };
    scheme.addEventListener("change", flip);
    return () => scheme.removeEventListener("change", flip);
  }, [theme]);
  function rotateTheme() {
    const next = themeOrder[(themeOrder.indexOf(theme) + 1) % themeOrder.length];
    setTheme(next);
    try {
      localStorage.setItem("sb.theme", next);
    } catch {}
  }
  useEffect(() => {
    refresh();
    const timer = window.setInterval(() => {
      if (document.hidden) return; // skip the full refresh in background tabs
      if (!document.hidden) refresh();
    }, cfg.refreshMs);
    const focus = () => {
      if (!document.hidden) refresh();
    };
    document.addEventListener("visibilitychange", focus);
    const change = () => {
      const active = api.current?.activePanel;
      if (active) {
        navigate(
          active.id === "home" ||
          active.id === "planner" ||
          active.id === "countdown"
            ? (active.id as "home" | "planner" | "countdown")
            : null,
        );
        chooseChat(active.id === "agent");
        locate(active.params?.anchor || "");
        show(active.params?.path || "");
      }
      api.current = undefined;
      resize(small.matches);
    };
    small.addEventListener("change", change);
    return () => {
      small.removeEventListener("change", change);
      clearInterval(timer);
      document.removeEventListener("visibilitychange", focus);
    };
  }, [cfg.refreshMs]);
  const open = useCallback(function open(path: string, anchor = "") {
    chooseChat(false);
    navigate(null);
    const reads = [path, ...recent.filter((f) => f !== path)].slice(0, 8);
    remember(reads);
    try {
      localStorage.setItem("sb.read." + vault?.id, JSON.stringify(reads));
    } catch {}
    locate(anchor);
    show(path);
    const a = api.current;
    if (!a) return;
    if (a.hasMaximizedGroup()) a.exitMaximizedGroup();
    const id = "doc:" + path;
    const old = a.getPanel(id);
    if (old) {
      old.api.updateParameters({ path, anchor });
      old.api.setActive();
      return;
    }
    const ref = a.panels.find((p) => p.id !== "files" && p.id !== "agent");
    a.addPanel({
      id,
      title: base(path),
      component: "viewer",
      params: { path, anchor },
      position: ref
        ? { referencePanel: ref.id, direction: "within" }
        : a.getPanel("files")
          ? { referencePanel: "files", direction: "right" }
          : undefined,
    });
    a.getPanel("start")?.api.close();
  }, [recent, vault?.id]);

  function explorer() {
    navigate(null);
    chooseChat(false);
    const a = api.current;
    if (!a) {
      show("");
      return;
    }
    const old = a.getPanel("files");
    if (old) old.api.setActive();
    else
      a.addPanel({
        id: "files",
        title: "目录",
        component: "explorer",
        position: a.activePanel
          ? { referencePanel: a.activePanel.id, direction: "left" }
          : undefined,
        initialWidth: 320,
      });
  }
  async function upload(list: FileList | null) {
    const files = Array.from(list ?? []);
    if (!files.length || busy) return;
    loading(true);
    let first = "";
    try {
      for (const f of files) {
        const path = await uploadFile(f);
        first ||= path;
      }
      notice("已保存 " + files.length + " 份文件到 Inbox");
    } catch (e) {
      notice(String(e));
    } finally {
      await refresh();
      loading(false);
      if (first) open(first);
    }
  }
  const uploadRef = useRef(upload);
  uploadRef.current = upload;
  useEffect(() => {
    const paste = (e: ClipboardEvent) => {
      if (e.clipboardData?.files.length) {
        e.preventDefault();
        uploadRef.current(e.clipboardData.files);
      }
    };
    document.addEventListener("paste", paste);
    return () => document.removeEventListener("paste", paste);
  }, []);
  // 上下文对象的 useMemo 必须在任何提前返回之前调用（React hooks 规则）。
  const vaultValue = useMemo(
    () => ({
      ...vault,
      recent,
      go,
      chat,
      open,
      upload: () => input.current?.click(),
      refresh,
      settings: cfg,
      patch,
    }),
    [vault, recent, go, chat, open, cfg, patch, refresh],
  ) as Board;
  if (!vault) return <div className="start">{msg || "正在读取文件库…"}</div>;
  return (
    <VideoProvider key={vault.id} notes={vault.overview.notes} files={vault.files}>
    <Vault.Provider value={vaultValue}>
      <header>
        <b>
          <LibraryBig />
        </b>
        <strong>StudyBoard</strong>
        <em>学习工作区</em>
        <nav>
          <button title="首页" onClick={() => go("home")}>
            <House />
            <span>首页</span>
          </button>
          <button title="规划" onClick={() => go("planner")}>
            <CalendarDays />
            <span>规划</span>
          </button>
          <button title="考试倒计时" onClick={() => go("countdown")}>
            <Timer />
            <span>倒计时</span>
          </button>
        </nav>
        <i />
        <VideoButton current={current} open={open} />
        <button title="Agent" onClick={chatPane}>
          <MessagesSquare />
          Agent
        </button>
        <button title="打开目录" onClick={explorer}>
          <Files />
          <span>目录</span>
        </button>
        <button
          title="上传资料"
          onClick={() => input.current?.click()}
          disabled={busy}
        >
          <Upload />
          <span>{busy ? "上传中" : "上传"}</span>
        </button>
        <button
          title={
            theme === "auto"
              ? "主题：跟随系统，点击切换浅色"
              : theme === "light"
                ? "主题：浅色，点击切换深色"
                : "主题：深色，点击恢复跟随系统"
          }
          onClick={rotateTheme}
        >
          {theme === "auto" ? <Monitor /> : theme === "light" ? <Sun /> : <Moon />}
        </button>
        <button title="设置" onClick={() => showCfg(!cfgOpen)}>
          <Cog />
        </button>
        {mobile ? (
          <button title="拍照" onClick={() => camera.current?.click()}>
            <Camera />
          </button>
        ) : (
          <>
            <button
              title="向右拆分当前文档"
              onClick={() => {
                const a = api.current,
                  p = a?.activePanel;
                if (!a || !p || !p.params?.path) {
                  notice("请先选中一份打开的资料");
                  return;
                }
                a.addPanel({
                  id: crypto.randomUUID(),
                  title: p.title,
                  component: "viewer",
                  params: { path: p.params.path },
                  position: { referencePanel: p.id, direction: "right" },
                });
              }}
            >
              <Columns2 />
            </button>
            <button
              title="重置布局"
              onClick={() =>
                api.current &&
                draw(api.current, vault.files, hasBoard(vault.overview))
              }
            >
              <RotateCcw />
            </button>
          </>
        )}
      </header>
      <input
        ref={input}
        type="file"
        hidden
        multiple
        onChange={(e) => {
          upload(e.target.files);
          e.target.value = "";
        }}
      />
      <input
        ref={camera}
        type="file"
        hidden
        capture="environment"
        accept="image/*"
        onChange={(e) => {
          upload(e.target.files);
          e.target.value = "";
        }}
      />
      <main
        onDragOver={(e) => {
          if (e.dataTransfer.types.includes("Files")) e.preventDefault();
        }}
        onDrop={(e) => {
          if (e.dataTransfer.files.length) {
            e.preventDefault();
            upload(e.dataTransfer.files);
          }
        }}
      >
        {mobile ? (
          inChat ? (
            <AgentPanel />
          ) : page === "home" ? (
            <Home />
          ) : page === "planner" ? (
            <Planner />
          ) : page === "countdown" ? (
            <CountdownPanel />
          ) : current ? (
            <Viewer key={current} params={{ path: current, anchor }} />
          ) : (
            <Explorer />
          )
        ) : (
          <DockviewReact
            theme={dark ? themeDark : themeLight}
            disableFloatingGroups
            components={components}
            watermarkComponent={Start}
            onReady={({ api: a }) => {
              let quiet = Date.now() + 800;
              api.current = a;
              try {
                const saved = localStorage.getItem(key);
                if (saved) a.fromJSON(JSON.parse(saved));
              } catch {
                a.clear();
              }
              if (!a.panels.length)
                draw(a, vault.files, hasBoard(vault.overview));
              if (inChat) chatPane();
              else if (page) go(page);
              else if (current) open(current, anchor);
              else if (a.activePanel?.params?.path)
                show(a.activePanel.params.path);
              pinEdges(a);

              a.onDidAddGroup(() => {
                quiet = Date.now() + 600;
                pinEdges(a);
              });
              a.onDidAddPanel(() => pinEdges(a));
              a.onDidLayoutChange(() => {
                if (a !== api.current) return;
                if (Date.now() > quiet) rememberEdges(a);
                try {
                  localStorage.setItem(key, JSON.stringify(a.toJSON()));
                } catch {}
              });
            }}
          />
        )}
      </main>
      {cfgOpen && (
        <div className="cfg">
          <label>主题</label>
          <div className="cfgrow">
            {themeOrder.map((t) => (
              <button
                key={t}
                className={theme === t ? "on" : ""}
                onClick={() => {
                  setTheme(t);
                  try {
                    localStorage.setItem("sb.theme", t);
                  } catch {}
                }}
              >
                {t === "auto" ? "跟随系统" : t === "light" ? "浅色" : "深色"}
              </button>
            ))}
          </div>
          <label>自动刷新</label>
          <select
            value={cfg.refreshMs}
            onChange={(e) => patch({ refreshMs: Number(e.target.value) })}
          >
            <option value={30000}>30 秒</option>
            <option value={60000}>1 分钟</option>
            <option value={300000}>5 分钟</option>
          </select>
          <label>目录宽度</label>
          <select
            value={cfg.explorerWidth}
            onChange={(e) => patch({ explorerWidth: Number(e.target.value) })}
          >
            {[280, 320, 360, 400].map((w) => (
              <option key={w} value={w}>
                {w} 像素
              </option>
            ))}
          </select>
          <label>周起始</label>
          <select
            value={cfg.weekStart}
            onChange={(e) =>
              patch({ weekStart: Number(e.target.value) as 0 | 1 })
            }
          >
            <option value={1}>周一</option>
            <option value={0}>周日</option>
          </select>
          <label>编辑字号</label>
          <select
            value={cfg.editorFont}
            onChange={(e) => patch({ editorFont: Number(e.target.value) })}
          >
            {[12, 13, 14].map((f) => (
              <option key={f} value={f}>
                {f} 像素
              </option>
            ))}
          </select>
        </div>
      )}
      {msg && (
        <button className="toast" onClick={() => notice("")}>
          {msg}
          <X />
        </button>
      )}
    </Vault.Provider>
    </VideoProvider>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
