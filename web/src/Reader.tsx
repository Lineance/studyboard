import { memo, useEffect, useState, useRef, useMemo, lazy, Suspense } from "react";
import Markdown from "react-markdown";
import math from "remark-math";
import gfm from "remark-gfm";
import katex from "rehype-katex";
import { Download, Paperclip, SquarePen } from "lucide-react";
import "katex/dist/katex.min.css";
import { QuizBlock, QuizScope } from "./Quiz";
import { VideosForNote } from "./Videos";

const PDF = lazy(() => import("./Pdf"));
export const base = (s: string) => s.split("/").pop()!;
export const kind = (s: string) =>
  /\.md$/i.test(s)
    ? "note"
    : /\.pdf$/i.test(s)
      ? "pdf"
      : /\.(png|jpe?g|webp|gif)$/i.test(s)
        ? "image"
        : "other";

type Props = {
  vault: string;
  path: string;
  anchor?: string;
  files: string[];
  open: (p: string, anchor?: string) => void;
  refresh: () => void;
  editorFont: number;
};
// Resolve a wiki-link the way Obsidian and tools/linkcheck.py do: exact
// vault path first, then relative to the current note's folder, then a
// suffix match anywhere in the vault. Ties are ranked by shared directory
// depth with the current note (nearest course wins), so bare basenames
// like [[期末考试]] resolve inside their own course. Returns best-first.
export function resolveWiki(
  files: string[],
  notePath: string | undefined,
  target: string,
): string[] {
  const t = target.trim().replace(/\\+$/, "");
  const norm = (s: string) => s.replace(/\.md$/i, "");
  const eq = (a: string, b: string) => a === b || norm(a) === norm(b);
  let hit = files.filter((p) => eq(p, t));
  if (hit.length === 0 && notePath) {
    const dir = notePath.split("/").slice(0, -1).join("/");
    if (dir) hit = files.filter((p) => eq(p, dir + "/" + t));
  }
  if (hit.length === 0)
    hit = files.filter(
      (p) => p.endsWith("/" + t) || norm(p).endsWith("/" + t),
    );
  if (hit.length > 1 && notePath) {
    const depth = (p: string) => {
      const a = p.split("/"),
        b = notePath.split("/");
      let i = 0;
      while (i < a.length && i < b.length && a[i] === b[i]) i++;
      return i;
    };
    hit = [...hit].sort(
      (a, b) =>
        depth(b) - depth(a) || a.length - b.length || a.localeCompare(b),
    );
  }
  return hit;
}
function Note({
  vault,
  url,
  files,
  open,
  anchor,
  path,
  refresh,
  editorFont,
  editing,
  onDone,
}: { url: string } & Omit<Props, "path"> & {
  path: string;
  editing: boolean;
  onDone: () => void;
}) {
  const [raw, set] = useState("");
  const [base, setBase] = useState(0);
  const [draft, write] = useState("");
  const [error, fail] = useState("");
  const body = useMemo(() => raw.replace(/^\uFEFF?---\r?\n[\s\S]*?\r?\n---(?:\r?\n|$)/, ""), [raw]);
  useEffect(() => {
    const ctl = new AbortController();
    fetch(url, { signal: ctl.signal })
      .then((r) => {
        if (!r.ok) throw Error();
        setBase(Number(r.headers.get("X-Vault-Mtime")) || 0);
        return r.text();
      })
      .then((md) => set(md))
      .catch(() => {
        if (!ctl.signal.aborted) set("笔记已移动或暂时无法读取。");
      });
    return () => ctl.abort();
  }, [url, files]);
  useEffect(() => {
    if (editing) {
      write(raw);
      fail("");
    }
  }, [editing]);
  async function save() {
    try {
      const r = await fetch("/api/files/content", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path, text: draft, mtime: base }),
      });
      if (r.status === 409) {
        fail("笔记已在 Obsidian 或其他窗口被修改，请取消后重新打开编辑。");
        return;
      }
      if (!r.ok) throw Error(await r.text());
      const d = await r.json();
      setBase(d.mtime);
      set(draft);
      refresh();
      onDone();
    } catch (e) {
      fail(e instanceof Error ? e.message : String(e));
    }
  }
  const ref = useRef<HTMLElement>(null);
  useEffect(() => {
    const article = ref.current;
    if (!body || !article || !anchor) return;
    delete article.dataset.missing;
    const heading = Array.from(
      article.querySelectorAll("h1,h2,h3,h4,h5,h6"),
    ).find((h) => h.textContent?.trim() === anchor);
    if (heading) {
      heading.closest("details")?.setAttribute("open", "");
      heading.scrollIntoView({ block: "start" });
      heading.classList.add("located");
    } else {
      article.dataset.missing = anchor;
    }
  }, [body, anchor]);
  if (editing) {
    return (
      <div className="editor">
        <textarea
          value={draft}
          spellCheck={false}
          style={{ fontSize: editorFont }}
          onChange={(e) => write(e.target.value)}
          onKeyDown={(e) => {
            if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
              e.preventDefault();
              save();
            }
          }}
        />
        {error && <p className="ederr">{error}</p>}
        <div className="editorbar">
          <span className="dirty">{draft !== raw ? "有未保存的修改" : ""}</span>
          <i />
          <button onClick={onDone}>取消</button>
          <button className="action" onClick={save}>
            保存
          </button>
        </div>
      </div>
    );
  }
  return (
    <article ref={ref}>
      <VideosForNote path={path} />
      <QuizScope.Provider value={{ vault, path, files, open }}>
        <RichText text={body} files={files} open={open} path={path} />
      </QuizScope.Provider>
    </article>
  );
}
export const RichText = memo(function RichText({
  text,
  files,
  open,
  path,
}: Pick<Props, "files" | "open"> & { text: string; path?: string }) {
  const source = text
    .replace(/^\$\$([^\n$]+)\$\$[ \t]*$/gm, (_, body) =>
      ["$$", body, "$$"].join("\n"),
    )
    .replace(
      /(`{3}[\s\S]*?`{3}|`[^`\n]+`)|(!?)\[\[([^\]\n|]+)(?:\|([^\]\n]+))?\]\]/g,
      (_, code, embed, name, alias) =>
        code ||
        (embed && kind(name) === "image"
          ? "![" + (alias || name) + "](" + encodeURIComponent(name) + ")"
          : "[" +
            (alias || name) +
            "](#wiki-" +
            encodeURIComponent(name) +
            ")"),
    );
  return (
    <Markdown
      remarkPlugins={[gfm, math]}
      rehypePlugins={[katex]}
      components={{
        pre: QuizBlock,
        blockquote: ({ node, children }) => {
          const raw = source.slice(
            node?.position?.start.offset,
            node?.position?.end.offset,
          );
          const match = raw.match(
            /^>\s*\[!([\w-]+)\]([+-]?)\s*([^\r\n]*)\r?\n([\s\S]*)$/,
          );
          if (!match) return <blockquote>{children}</blockquote>;
          const content = (
            <RichText
              text={match[4].replace(/^\s*> ?/gm, "")}
              files={files}
              open={open}
              path={path}
            />
          );
          return match[2] ? (
            <details className="callout" open={match[2] === "+"}>
              <summary>{match[3] || match[1]}</summary>
              {content}
            </details>
          ) : (
            <blockquote>
              <strong>{match[3] || match[1]}</strong>
              {content}
            </blockquote>
          );
        },
        img: ({ alt, src }) => {
          let name = "";
          try {
            name = decodeURIComponent(String(src));
          } catch {
            return <>{alt}</>;
          }
          const paths = files.filter(
            (f) => kind(f) === "image" && (f === name || base(f) === name),
          );
          return paths.length === 1 ? (
            <img
              alt={alt}
              src={"/api/files/content?path=" + encodeURIComponent(paths[0])}
            />
          ) : (
            <span>{alt || name}</span>
          );
        },
        a: ({ href, children }) => {
          if (!href?.startsWith("#wiki-"))
            return (
              <a href={href} target="_blank" rel="noreferrer">
                {children}
              </a>
            );
          let name = "";
          try {
            name = decodeURIComponent(href.slice(6));
          } catch {
            return <>{children}</>;
          }
          const [target, ...anchors] = name.split("#");
          const match = resolveWiki(files, path, target);
          return (
            <button
              className="ref"
              disabled={match.length === 0}
              onClick={() => open(match[0], anchors.join("#"))}
              title={match[0] ?? "未找到目标文件"}
            >
              {children}
            </button>
          );
        },
      }}
    >
      {source}
    </Markdown>
  );
});

export function Reader({
  vault,
  path,
  anchor,
  files,
  open,
  refresh,
  editorFont,
  meta,
}: Props & { meta: React.ReactNode }) {
  const [editing, setEdit] = useState(false);
  const url = "/api/files/content?path=" + encodeURIComponent(path);
  const type = kind(path);
  return (
    <div className="reader">
      <div className="crumb">
        <span title={path}>{path.split("/").join("  /  ")}</span>
        <span className="crumbact">
          {type === "note" && (
            <button
              title={editing ? "退出编辑" : "编辑笔记"}
              onClick={() => setEdit(!editing)}
            >
              <SquarePen />
            </button>
          )}
          <a href={url} title="下载原文件" download={base(path)}>
            <Download />
          </a>
        </span>
      </div>
      {meta}
      {type === "note" ? (
        <Note
          vault={vault}
          key={path + "#" + anchor}
          path={path}
          anchor={anchor}
          url={url}
          files={files}
          open={open}
          refresh={refresh}
          editorFont={editorFont}
          editing={editing}
          onDone={() => setEdit(false)}
        />
      ) : type === "pdf" ? (
        <Suspense fallback={<p>正在加载 PDF…</p>}>
          <PDF
            key={path + "#" + anchor}
            url={url}
            initialPage={anchor?.match(/^page=([1-9]\d*)$/)?.[1]}
          />
        </Suspense>
      ) : type === "image" ? (
        <div className="photo">
          <img src={url} alt={base(path)} />
        </div>
      ) : (
        <div className="start">
          <Paperclip />
          <h2>{base(path)}</h2>
          <a className="action" href={url} download={base(path)}>
            下载原文件
          </a>
        </div>
      )}
    </div>
  );
}
