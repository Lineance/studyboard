import { memo, useCallback, useDeferredValue, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowUp,
  AtSign,
  BookOpen,
  Camera,
  Paperclip,
  Plus,
  X,
} from "lucide-react";
import { base, RichText } from "./Reader";
import type { Summary } from "./Schedule";
import "./agent.css";

type Turn = { question: string; files: string[]; reply?: string };
export async function uploadFile(file: File): Promise<string> {
  const form = new FormData();
  form.append("file", file);
  const res = await fetch("/api/files/upload", { method: "POST", body: form });
  if (!res.ok) throw Error(file.name + " · " + (await res.text()));
  return (await res.json()).path;
}

// Extract checkbox todos from a reply so they can be written back verbatim.
function writeItems(text: string) {
  const out: { text: string; planned?: string }[] = [];
  for (const m of text.matchAll(/^\s*[-*]\s+\[( |x|X)\]\s+(.+)$/gm)) {
    let line = m[2].trim();
    const d = line.match(/\s⏳\s*(\d{4}-\d{2}-\d{2})\s*$/);
    let planned: string | undefined;
    if (d) {
      planned = d[1];
      line = line.slice(0, d.index).trim();
    }
    if (line) out.push({ text: line, planned });
  }
  return out;
}

type ChatRole = { name: string; description: string; read_only: boolean };

// Kept above the layout so detaching a tab or switching to the reader does not lose a turn.
function stored(key: string, fallback: string): string {
  try {
    const v = localStorage.getItem(key);
    if (v) return v;
  } catch {}
  return fallback;
}
function remember(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {}
}
export function useChat() {
  const [editable, enable] = useState(false);
  // persist the last role and course scope: each course keeps its own session
  const [role, select] = useState(() => stored("sb.chat.role", "study"));
  const [roles, setRoles] = useState<ChatRole[]>([
    { name: "study", description: "学习问答", read_only: false },
    { name: "solver", description: "解题", read_only: false },
  ]);
  const [turns, history] = useState<Turn[]>([]);
  const [scope, setScope] = useState(() => stored("sb.chat.scope", ""));
  const [refs, attach] = useState<string[]>([]);
  const [busy, status] = useState("");
  const [error, fail] = useState("");
  const [problem, setProblem] = useState("");
  useEffect(() => {
    fetch("/api/agents")
      .then((r) => r.json())
      .then((d) => {
        setProblem(d.problem);
        enable(!!d.write);
        if (d.roles?.length) {
          setRoles(d.roles);
          if (!d.roles.some((x: ChatRole) => x.name === role)) select(d.roles[0].name);
        }
        // a stored scope only survives inside the vault; fall back to the whole vault when gone
        if (scope && !d.courses?.some((k: { dir: string }) => k.dir === scope)) setScope("");
      })
      .catch(() => setProblem("无法连接工作区。"));
  }, []);
  // the persistent per-course session lives in the server pi process; fetch its history on load/scope change
  const busyRef = useRef(false);
  useEffect(() => {
    busyRef.current = !!busy;
  }, [busy]);
  useEffect(() => {
    const dir = scope || ".";
    fetch("/api/agents/history?dir=" + encodeURIComponent(dir))
      .then((r) => (r.ok ? r.json() : Promise.reject(Error(String(r.status)))))
      .then((d) => {
        if (busyRef.current) return;
        const turns: Turn[] = (d.turns || []).map(
          (t: { question: string; reply?: string }) => ({
            question: t.question,
            files: [],
            reply: t.reply,
          }),
        );
        history(turns);
      })
      .catch(() => {});
  }, [scope]);
  // latest-ref: stable callbacks read current state through it so identities never change
  const latest = useRef({ turns, refs, role, scope, busy, problem });
  latest.current = { turns, refs, role, scope, busy, problem };
  const reset = useCallback(() => {
    if (latest.current.busy) return;
    history([]);
    attach([]);
    fail("");
    fetch("/api/agents/new", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ role: latest.current.role, dir: latest.current.scope || "." }),
    }).catch(() => {});
  }, []);
  const chooseRole = useCallback((name: string) => {
    select(name);
    remember("sb.chat.role", name);
  }, []);
  const chooseScope = useCallback((dir: string) => {
    setScope(dir);
    remember("sb.chat.scope", dir);
  }, []);
  const addFiles = useCallback(async (files: FileList | null, refresh: () => void) => {
    if (!files?.length || latest.current.busy) return;
    const baseRefs = latest.current.refs;
    const batch = Array.from(files);
    if (baseRefs.length + batch.length > 12) {
      fail("每次最多 12 个文件。");
      return;
    }
    status("正在上传…");
    fail("");
    try {
      for (const file of batch) {
        const path = await uploadFile(file);
        attach((prev) => [...prev, path]);
      }
    } catch (e) {
      fail(String(e));
    } finally {
      refresh();
      status("");
    }
  }, []);
  const send = useCallback(async (refresh: () => void, text = ""): Promise<boolean> => {
    const { turns, refs, role, scope, busy, problem } = latest.current;
    if (busy || problem || (!text.trim() && !refs.length)) return false;
    const question = text.trim() || "请讲解这份资料。";
    const turn = { question, files: refs };
    history([...turns, turn]);
    status("正在思考…");
    attach([]);
    fail("");
    try {
      const r = await fetch("/api/agents/message", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ role, dir: scope || ".", message: question, files: refs }),
      });
      if (!r.ok) throw Error(await r.text());
      const data = await r.json();
      history([...turns, { ...turn, reply: data.text }]);
      if (role === "ingest" || role === "curator") refresh();
      return true;
    } catch (e) {
      history(turns);
      attach(refs);
      fail(e instanceof Error ? e.message : String(e));
      return false;
    } finally {
      status("");
    }
  }, []);
  const stop = useCallback(async () => {
    const { busy, role, scope } = latest.current;
    if (!busy) return;
    try {
      await fetch("/api/agents/stop", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ role, dir: scope || "." }),
      });
    } catch {}
  }, []);
  return useMemo(
    () => ({
      role,
      roles,
      editable,
      select: chooseRole,
      turns,
      refs,
      attach,
      busy,
      error,
      problem,
      scope,
      setScope: chooseScope,
      reset,
      addFiles,
      send,
      stop,
    }),
    [role, roles, editable, turns, refs, busy, error, problem, scope],
  );
}
const refName = (f: string) =>
  f.endsWith("/") ? base(f.slice(0, -1)) + "/" : base(f);

// rendering dozens of KaTeX replies at once stalls the main thread; start as plain text, upgrade near the viewport
const LazyReply = memo(function LazyReply({
  text,
  files,
  open,
}: {
  text: string;
  files: string[];
  open: (p: string, a?: string) => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [rich, setRich] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (!("IntersectionObserver" in window)) {
      setRich(true);
      return;
    }
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries)
          if (e.isIntersecting) {
            setRich(true);
            io.disconnect();
          }
      },
      { rootMargin: "300px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, []);
  return (
    <article ref={ref}>
      {rich ? (
        <RichText text={text} files={files} open={open} />
      ) : (
        <div className="plainreply">
          {text.slice(0, 300)}
          {text.length > 300 ? " …" : ""}
        </div>
      )}
    </article>
  );
});

const TurnView = memo(function TurnView({
  idx,
  turn,
  files,
  open,
  saved,
  saveErr,
  onWrite,
}: {
  idx: number;
  turn: Turn;
  files: string[];
  open: (p: string, a?: string) => void;
  saved: boolean;
  saveErr: string;
  onWrite: (items: { text: string; planned?: string }[]) => void;
}) {
  const items = turn.reply ? writeItems(turn.reply) : [];
  const visit = (f: string) => {
    if (files.includes(f)) open(f);
    else {
      const [p, ...r] = f.split("#");
      open(p, r.join("#"));
    }
  };
  return (
    <div>
      <div className="question">
        {turn.files.map((f) => (
          <button key={f} onClick={() => visit(f)}>
            <Paperclip />
            {refName(f)}
          </button>
        ))}
        {turn.question}
      </div>
      {turn.reply && (
        <>
          <LazyReply text={turn.reply} files={files} open={open} />
          {items.length > 0 && (
            <div className="taskwrite">
              {saved ? (
                <span className="done">已写入复习计划 ✓</span>
              ) : (
                <button onClick={() => onWrite(items)}>
                  写 {items.length} 项到复习计划
                </button>
              )}
              {saveErr && <span className="err">{saveErr}</span>}
            </div>
          )}
        </>
      )}
    </div>
  );
});

type Props = {
  chat: ReturnType<typeof useChat>;
  files: string[];
  overview: Summary;
  refresh: () => void;
  open: (path: string, anchor?: string) => void;
};
export function Agent({ chat: c, files, overview, refresh, open }: Props) {
  const [saved, setSaved] = useState<number[]>([]);
  const [saveErr, setSaveErr] = useState("");
  // the draft is textarea-local state; hoisting it would re-render the whole workspace per keystroke
  const [draft, setDraft] = useState("");
  const fire = () => {
    const text = draft;
    if (!text.trim() && !c.refs.length) return;
    setDraft("");
    c.send(refresh, text).then((ok) => {
      if (!ok) setDraft(text);
    });
  };
  useEffect(() => {
    setSaved([]);
    setSaveErr("");
  }, [c.scope, c.role]);
  const planTarget =
    c.scope && files.includes(c.scope + "/复习计划.md")
      ? c.scope + "/复习计划.md"
      : files.includes("复习计划.md")
        ? "复习计划.md"
        : c.scope
          ? c.scope + "/复习计划.md"
          : "复习计划.md";
  const writeTasks = useCallback(
    async (n: number, items: { text: string; planned?: string }[]) => {
    try {
      const r = await fetch("/api/tasks", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path: planTarget, items }),
      });
      if (!r.ok) throw new Error(await r.text());
      setSaveErr("");
      setSaved((s) => [...s, n]);
      refresh();
    } catch (e) {
      setSaveErr(e instanceof Error ? e.message : String(e));
    }
  }, [planTarget, refresh, setSaved, setSaveErr]);
  const list = useRef<HTMLDivElement>(null);
  const upload = useRef<HTMLInputElement>(null),
    camera = useRef<HTMLInputElement>(null),
    input = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    const el = list.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [c.turns, c.busy, c.error]);
  const mention = draft.match(/(?:^|\s)@([^@\n]*)$/);
  const [search, ...anchors] = (mention?.[1] ?? "").split("#");
  const dirs = mention
    ? Array.from(
        new Set(
          files.map((f) => f.slice(0, f.lastIndexOf("/") + 1)).filter(Boolean),
        ),
      )
    : [];
  const results = mention
    ? [...dirs, ...files]
        .filter(
          (f) =>
            f.toLowerCase().includes(search.toLowerCase()) &&
            (!anchors.length || /\.(pdf|md)$/i.test(f)),
        )
        .map((f) => {
          const a = anchors.join("#").trim();
          return !a
            ? f
            : f +
                "#" +
                (/\.pdf$/i.test(f) && /^\d+$/.test(a) ? "page=" : "") +
                a;
        })
        .filter((f) => !c.refs.includes(f))
        .slice(0, 8)
    : [];
  function visit(f: string) {
    if (f.endsWith("/")) {
      const idx =
        files.find((p) => p === f + "_index.md" || p === f + "_course.md") ??
        files.find((p) => p.startsWith(f));
      if (idx) open(idx);
      return;
    }
    if (files.includes(f)) {
      open(f);
      return;
    }
    const [path, ...a] = f.split("#");
    open(path, a.join("#"));
  }
  const courses = Object.values(overview.notes)
    .filter((n) => n.view === "course")
    .map((n) => ({ dir: n.path.replace(/\/_course\.md$/i, ""), title: n.title }));
  function choose(path: string) {
    if (c.refs.length >= 12) return;
    c.attach([...c.refs, path]);
    if (!c.scope) {
      const hit = courses.find((k) => path.startsWith(k.dir + "/"));
      if (hit) c.setScope(hit.dir);
    }
    setDraft(draft.slice(0, draft.lastIndexOf("@")));
    input.current?.focus();
  }
  const editing = c.role === "ingest" || c.role === "curator";
  const controlsDisabled = !!c.busy;
  return (
    <section
      className="agent"
      onDragOver={(e) => e.preventDefault()}
      onDrop={(e) => {
        e.preventDefault();
        e.stopPropagation();
        c.addFiles(e.dataTransfer.files, refresh);
      }}
    >
      <div className="rolebar">
        <select
          aria-label="课程范围"
          disabled={controlsDisabled}
          value={c.scope}
          onChange={(e) => c.setScope(e.target.value)}
        >
          <option value="">整个 Vault</option>
          {courses.map((k) => (
            <option key={k.dir} value={k.dir}>
              {k.title}
            </option>
          ))}
        </select>
        <select
          aria-label="选择角色"
          disabled={controlsDisabled}
          value={c.role}
          onChange={(e) => c.select(e.target.value)}
        >
          {c.roles
            .map((r) => (
              <option key={r.name} value={r.name}>
                {r.description || r.name}
                {!r.read_only ? " · 可写" : ""}
              </option>
            ))}
        </select>
        <i />
        {c.turns.length > 0 && (
          <span
            className="live"
            title="会话由 hc 终端托管，StudyBoard 重启后自动重连"
          >
            已延续
          </span>
        )}
        <button
          title="新建对话"
          disabled={controlsDisabled}
          onClick={() => {
            c.reset();
            setDraft("");
          }}>
          <Plus />
          新对话
        </button>
      </div>
      <div className="turns" ref={list}>
        {c.turns.length === 0 && (
          <div className="intro">
            <div className="cover">
              <BookOpen />
            </div>
            <h2>{editing ? "想更新哪些资料？" : "想弄懂哪个知识点？"}</h2>
            <p>
              {editing
                ? "此角色可以修改 Vault。请说明希望整理的资料和修改范围。"
                : "输入 @ 选择章节、笔记或课件，加 #标题 或 #页码 定位；贴题目、截图也能解。"}
            </p>
          </div>
        )}
        {c.turns.map((turn, n) => (
          <TurnView
            key={n}
            idx={n}
            turn={turn}
            files={files}
            open={open}
            saved={saved.includes(n)}
            saveErr={saveErr}
            onWrite={(items) => writeTasks(n, items)}
          />
        ))}
        {c.busy && <p role="status">{c.busy}</p>}
      </div>
      {(c.problem || c.error) && (
        <div className="issue" role="alert">
          {c.problem || c.error}
        </div>
      )}
      <div className="composer">
        {mention && (
          <div className="matches">
            {results.length ? (
              results.map((f) => (
                <button key={f} onClick={() => choose(f)}>
                  {f}
                </button>
              ))
            ) : (
              <p>无匹配文件</p>
            )}
          </div>
        )}
        {c.refs.map((f) => (
          <button
            disabled={controlsDisabled}
            key={f}
            className="chip"
            title={f}
            onClick={() => c.attach(c.refs.filter((x) => x !== f))}
          >
            <Paperclip />
            {refName(f)}
            <X />
          </button>
        ))}
        <textarea
          ref={input}
          rows={2}
          disabled={controlsDisabled}
          placeholder="输入问题，@ 引用资料…"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onPaste={(e) => {
            if (e.clipboardData.files.length) {
              e.preventDefault();
              e.stopPropagation();
              c.addFiles(e.clipboardData.files, refresh);
            }
          }}
          onKeyDown={(e) => {
            if (
              e.key === "Enter" &&
              !e.shiftKey &&
              !e.nativeEvent.isComposing
            ) {
              e.preventDefault();
              if (mention && results.length) choose(results[0]);
              else fire();
            }
          }}
        />
        <input
          type="file"
          ref={upload}
          hidden
          multiple
          onChange={(e) => {
            c.addFiles(e.target.files, refresh);
            e.target.value = "";
          }}
        />
        <input
          type="file"
          ref={camera}
          hidden
          capture="environment"
          accept="image/*"
          onChange={(e) => {
            c.addFiles(e.target.files, refresh);
            e.target.value = "";
          }}
        />
        <div className="row">
          <button
            disabled={controlsDisabled}
            title="添加附件"
            onClick={() => upload.current?.click()}
          >
            <Paperclip />
          </button>
          <button
            disabled={controlsDisabled}
            title="拍摄题目"
            onClick={() => camera.current?.click()}
          >
            <Camera />
          </button>
          <button
            disabled={controlsDisabled}
            title="引用资料"
            onClick={() => {
              setDraft(draft + (draft ? " @" : "@"));
              input.current?.focus();
            }}
          >
            <AtSign />
          </button>
          <i />
          {c.busy && (
            <button
              className="action"
              title="停止"
              onClick={() => c.stop()}
            >
              <X />
            </button>
          )}
          <button
            className="action"
            title="发送"
            disabled={controlsDisabled || !!c.problem || (!draft.trim() && !c.refs.length)}
            onClick={fire}
          >
            <ArrowUp />
          </button>
        </div>
      </div>
    </section>
  );
}
