import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { Check, CirclePlay, ExternalLink, Plus, Video, X } from "lucide-react";
import type { Note, Summary } from "./Schedule";
import { keywords, manualParts, parseBV, suggest, watchURL, type Link, type Part } from "./videoMatch";
import "./videos.css";
import { createPortal } from "react-dom";

type Catalog = { revision: string; links: Link[] };
type VideoState = {
  files: string[];
  links: Link[];
  busy: boolean;
  error: string;
  save: (links: Link[]) => Promise<boolean>;
  reload: () => void;
  notes: Summary["notes"];
  ready: boolean;
};
const Context = createContext<VideoState>(null!);

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const r = await fetch("/api/videos" + url, init);
  if (!r.ok) throw Error(await r.text());
  return r.json();
}

export function VideoProvider({ notes, files, children }: { notes: Summary["notes"]; files: string[]; children: ReactNode }) {
  const [catalog, set] = useState<Catalog>({ revision: "", links: [] });
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  async function reload() {
    wait(true);
    try {
      set(await request<Catalog>(""));
      fail("");
    } catch (e) { fail(String(e)); }
    finally { wait(false); }
  }
  useEffect(() => { reload(); }, []);
  async function save(links: Link[]) {
    if (busy || !catalog.revision) return false;
    wait(true);
    try {
      const { revision } = await request<{ revision: string }>("", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ links, revision: catalog.revision }),
      });
      set({ revision, links });
      fail("");
      return true;
    } catch (e) { fail(String(e)); return false; }
    finally { wait(false); }
  }
  return <Context.Provider value={{ notes, files, links: catalog.links, ready: !!catalog.revision, busy, error, save, reload }}>
    {children}
  </Context.Provider>;
}

function duration(p: Part) {
  return p.duration ? Math.floor(p.duration / 60) + ":" + String(p.duration % 60).padStart(2, "0") : "";
}

function Clip({ video }: { video: Link }) {
  const { busy, links, save } = useContext(Context);
  return <div className="vid-clip">
    <a href={watchURL(video.bv, video.page)} target="_blank" rel="noreferrer">
      <CirclePlay /><span>P{video.page} · {video.part}</span><time>{duration(video)}</time><ExternalLink />
    </a>
    <button disabled={busy} aria-pressed={video.watched}
      onClick={() => save(links.map(v => v === video ? { ...v, watched: !v.watched } : v))}>
      {video.watched && <Check />} {video.watched ? "已看完" : "标为看完"}
    </button>
  </div>;
}

function Problem() {
  const { busy, error, reload } = useContext(Context);
  return error ? <div className="vid-error" role="alert">{error}
    <button disabled={busy} onClick={reload}>重新加载</button></div> : null;
}

export function VideosForNote({ path }: { path: string }) {
  const { notes, links } = useContext(Context);
  const note = notes[path];
  if (!note) return null;
  const catalog = note.view === "course" || path.endsWith("/课程导航.md");
  const items = links.filter(v => v.targets.includes(path) ||
    (catalog && (v.course === path || path === v.course.slice(0, v.course.lastIndexOf("/") + 1) + "课程导航.md")) ||
    (note.view === "chapter" && v.targets.some(t => notes[t]?.chapter === note.title &&
      notes[t]?.course === note.course)) ||
    (note.view === "concept" && v.targets.some(t => notes[t]?.view === "chapter" &&
      notes[t]?.title === note.chapter && notes[t]?.course === note.course)));
  if (!items.length) return null;
  const chapters = new Map<string, Link[]>();
  if (catalog) {
    for (const v of items) {
      const labels = v.targets.map(p => {
        const n = notes[p];
        return n?.view === "chapter" ? n.title : n?.view === "concept" ? n.chapter : undefined;
      });
      for (const name of new Set(labels)) {
        const key = name || "综合视频";
        if (!chapters.has(key)) chapters.set(key, []);
        chapters.get(key)!.push(v);
      }
    }
  }
  return <details className="vid-attached" open={items.length <= 3}>
    <summary>视频讲解 · 已看 {items.filter(v => v.watched).length} / {items.length}</summary>
    <Problem />
    {catalog ? [...chapters].sort(([a],[b]) => a.localeCompare(b, "zh-CN", { numeric:true })).map(([name, group]) =>
      <details key={name}><summary>{name} · {group.length} 个视频</summary>
        {group.map(v => <Clip key={v.bv + ":" + v.page} video={v} />)}
      </details>) : items.map(v => <Clip key={v.bv + ":" + v.page} video={v} />)}
  </details>;
}

function TargetPicker({ targets, options, change }: {
  targets: string[]; options: Note[]; change: (paths: string[]) => void;
}) {
  return <div className="vid-targets">
    {(targets.length ? targets : [""]).map((p, index) => (
      <div key={index}>
        <select aria-label="关联位置" value={p} onChange={e => {
          const next = [...targets];
          next[index] = e.target.value;
          change(next.filter(Boolean));
        }}>
          <option value="">不导入此项</option>
          {p && !options.some(n => n.path === p) && <option value={p}>原笔记已移动</option>}
          {options.map(n => <option key={n.path} value={n.path} disabled={targets.includes(n.path) && p !== n.path}>
            {n.view === "course" ? "整门课 · " : n.view === "chapter" ? "章节 · " : ""}{n.title}
          </option>)}
        </select>
        {p && index === targets.length - 1 && <button title="再关联一个位置" onClick={() => change([...targets, ""])}><Plus /></button>}
      </div>
    ))}
  </div>;
}

type Row = Part & { targets: string[]; watched: boolean };

function VideoManager({ current, close, open }: {
  current: string; close: () => void; open: (path: string) => void;
}) {
  const { notes, files, links, save, ready, busy } = useContext(Context);
  const courses = Object.values(notes).filter(n => n.view === "course");
  const [course, select] = useState(() => courses.find(c => current.startsWith(c.path.slice(0, c.path.lastIndexOf("/") + 1)))?.path || courses[0]?.path || "");
  const [input, type] = useState("");
  const [manual, paste] = useState("");
  const [rows, preview] = useState<Row[]>([]);
  const [problem, report] = useState("");
  const [pending, wait] = useState(false);
  const [search, find] = useState("");
  const [onlyMissing, filter] = useState(false);
  const [message, notify] = useState("");
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);
  const bv = parseBV(input);
  const clips = links.filter(v => v.course === course);
  const root = course.slice(0, course.lastIndexOf("/") + 1);
  const topics = Object.values(notes).filter(n => n.path.startsWith(root) &&
    (n.view === "chapter" || n.view === "concept"))
    .sort((a,b) => a.path.localeCompare(b.path, "zh-CN", { numeric: true }));
  const options = notes[course] ? [notes[course], ...topics] : [];
  const selected = rows.filter(r => r.targets.some(Boolean));
  const missing = rows.length - selected.length;
  const noResults = editing
    ? !rows.some(r => (!onlyMissing || !r.targets.some(Boolean)) && matches(r, search, notes))
    : clips.length > 0 && !clips.some(v => matches(v, search, notes));
  const previous = clips.filter(v => v.bv === bv);
  function reset() {
    preview([]); report(""); find(""); filter(false); notify("");
  }
  const keywordFile = root + "视频匹配词.md";
  function showParts(parts: Part[], id: string, rules: ReturnType<typeof keywords> = []) {
    const existing = clips.filter(v => v.bv === id);
    preview(parts.map(p => {
      const old = existing.find(v => v.cid && p.cid ? v.cid === p.cid : v.page === p.page);
      return { ...p, targets: old?.targets ?? suggest(p.part, topics, rules), watched: old?.watched ?? false };
    }));
  }
  async function lookup() {
    reset();
    if (!bv) { report("请粘贴包含 BV 号的 B 站视频长链接或 BV 号。短链接请先在浏览器中打开。"); return; }
    wait(true);
    try {
      let rules: ReturnType<typeof keywords> = [];
      if (files.includes(keywordFile)) {
        const res = await fetch("/api/files/content?path=" + encodeURIComponent(keywordFile));
        if (!res.ok) throw Error("无法读取视频匹配词");
        rules = keywords(await res.text(), topics);
      }
      showParts(manual.trim() ? manualParts(manual) :
        await request<Part[]>("/parts?bvid=" + bv), bv, rules);
    } catch (e) { report(String(e)); }
    finally { wait(false); }
  }
  async function commit() {
    if (!bv || !notes[course]) return;
    const imported = selected.map(r => ({ ...r, bv, course, targets: r.targets.filter(Boolean) }));
    if (await save([...links.filter(v => v.course !== course || v.bv !== bv), ...imported])) {
      reset(); type(""); paste("");
      notify(imported.length ? "已保存 " + imported.length + " 个分 P，打开对应笔记即可观看。" : "已移除该视频的关联。");
    }
  }

  const editing = rows.length > 0;
  return <dialog className="vid-dialog" ref={dialog} aria-label="视频课程"
    onCancel={e => { e.preventDefault(); if (!busy) close(); }}>
    <div className="vid-head">
      <Video /><strong>视频课程</strong><i />
      <button title="关闭视频课程" disabled={busy} onClick={close}><X /></button>
    </div>
    <div className="vid-controls">
      <Problem />
      {!courses.length ? <p>请先在资料库中创建课程笔记（_course.md）。</p> : <>
        <div className="vid-source">
          <select aria-label="目标课程" value={course} disabled={editing || pending}
            onChange={e => { select(e.target.value); reset(); }}>
            {courses.map(n => <option value={n.path} key={n.path}>{n.title}</option>)}
          </select>
          <input aria-label="视频链接" placeholder="粘贴 B 站视频链接或 BV 号" value={input}
            disabled={editing || pending} onChange={e => type(e.target.value)} />
          {editing ? <button onClick={reset} disabled={busy}>返回</button> :
            <button className="action" disabled={!ready || pending || busy} onClick={lookup}>
              {pending ? "读取中…" : "解析分 P"}
            </button>}
        </div>
        {!editing && <details>
          <summary>不能自动读取？手动粘贴分 P 目录</summary>
          <textarea aria-label="手动目录" disabled={pending} placeholder={"每行一个标题，默认从 P1 开始。也可指定编号，例如：\nP3 频率与概率\nP5 条件概率"}
            value={manual} onChange={e => paste(e.target.value)} />
        </details>}
        {manual.trim() && !editing && <small>将使用手动目录，清空后恢复自动读取。</small>}
        {problem && <div className="vid-error" role="alert">{problem}</div>}
        {message && <p role="status">{message}</p>}
        {(editing || clips.length > 0) && <div className="vid-search">
          <input placeholder="搜索标题、分 P 或知识点" aria-label="搜索视频" value={search} onChange={e => find(e.target.value)} />
          {editing && <label><input type="checkbox" checked={onlyMissing} onChange={e => filter(e.target.checked)} />
            仅未关联 ({missing})</label>}
        </div>}
      </>}
    </div>
    <div className="vid-list">
      {noResults && <p className="vid-empty">{editing && onlyMissing && !missing ?
        "所有分 P 均已关联。" : "没有匹配项，请调整筛选条件。"}</p>}
      {editing ? rows.map((r, i) => {
        if ((onlyMissing && r.targets.some(Boolean)) || !matches(r, search, notes)) return null;
        return <div className="vid-map" key={r.page}>
          <a href={watchURL(bv!, r.page)} target="_blank" rel="noreferrer">
            <b>P{r.page}</b> {r.part} <time>{duration(r)}</time>
          </a>
          <TargetPicker options={options} targets={r.targets} change={targets =>
            preview(rows.map((old, j) => j === i ? { ...old, targets } : old))} />
        </div>;
      }) : !clips.length ? <div className="vid-empty">
        <CirclePlay /><strong>把视频分 P 放到对应的章节</strong>
        <p>选择课程，粘贴多 P 视频链接。按标题推荐的关联可以调整，确认后才写入资料库。播放时在 B 站打开。</p>
      </div> : Array.from(new Set(clips.map(v => v.bv))).map(id => {
        const group = clips.filter(v => v.bv === id);
        return <section key={id}>
          <div className="vid-group"><b>{id}</b> 已看 {group.filter(v => v.watched).length} / {group.length}
            <i /><button disabled={busy || pending} onClick={() => {
              reset(); type(id); paste(""); showParts(group, id);
            }}>调整关联</button>
          </div>
          {group.filter(v => matches(v, search, notes)).map(v =>
            <div key={v.page} className="vid-saved">
              <Clip video={v} />
              <div>{v.targets.map(p => <button key={p} disabled={!notes[p]}
                onClick={() => { close(); open(p); }}>{notes[p]?.title || "笔记已移动"}</button>)}</div>
            </div>)}
        </section>;
      })}
    </div>
    {editing && <div className="vid-footer">
      <div>已关联 {selected.length} / {rows.length} 个分 P
        <div>{previous.length ? "将替换本课该 BV 原有的 " + previous.length + " 条关联。未选项将移除。" :
          "按标题推荐，请核对。未关联的分 P 会跳过。"}</div></div>
      <button className="action" disabled={busy || (!selected.length && !previous.length)}
        onClick={() => {
          if (previous.length && !window.confirm("确认替换该视频在本课程的关联？移除的分 P 将清除观看标记。")) return;
          commit();
        }}>{previous.length ? "保存调整" : "确认导入"}</button>
    </div>}
  </dialog>;
}

function matches(row: Row, query: string, notes: Summary["notes"]) {
  return ("P" + row.page + " " + row.part + " " + row.targets.map(t => notes[t]?.title).join(" "))
    .toLowerCase().includes(query.trim().toLowerCase());
}

export function VideoButton({ current, open }: { current: string; open: (path: string) => void }) {
  const [visible, show] = useState(false);
  return <>
    <button title="视频课程" onClick={() => show(true)}><Video /><span>视频</span></button>
    {visible && createPortal(<VideoManager current={current} open={open} close={() => show(false)} />, document.body)}
  </>;
}
