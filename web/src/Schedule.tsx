import { useState } from "react";
import {
  ArrowUpRight,
  CalendarDays,
  CalendarClock,
  CheckCircle2,
  Circle,
  Clock3,
  BookOpen,
  GraduationCap,
  AlarmClock,
  ChevronLeft,
  ChevronRight,
  MapPin,
  NotebookPen,
  FolderOpen,
  X,
} from "lucide-react";
import { base } from "./Reader";
import "./schedule.css";

import { LiveIn } from "./Countdown";

export type Note = {
  title: string;
  course: string;
  path: string;
  mtime?: number;
  view: string;
  chapter?: string;
  mastery?: number;
  importance?: number;
  total: number;
  completed: number;
  location?: string;
  scope?: string[];
  start?: string;
  end?: string;
};
export type Event = {
  kind: "exam" | "deadline" | "task";
  title: string;
  path: string;
  at?: number;
  course: string;
  day: string;
  clock?: string;
  due?: string;
  planned?: string;
  done: boolean;
  state: string;
  days: number;
  priority?: string;
};
export type Summary = {
  today: string;
  notes: Record<string, Note>;
  events: Event[];
  issues: string[];
};
export type Settings = {
  refreshMs: number;
  explorerWidth: number;
  weekStart: 0 | 1;
  editorFont: number;
};
type Props = {
  overview: Summary;
  open: (path: string) => void;
  refresh: () => void;
  go: (page: "home" | "planner") => void;
  recent: string[];
  files: string[];
  settings: Settings;
};
const date = (day: string) => new Date(day + "T12:00:00");
const short = (day: string) =>
  day
    ? date(day).toLocaleDateString("zh-CN", { month: "long", day: "numeric" })
    : "";
const weekday = (day: string) =>
  date(day).toLocaleDateString("zh-CN", { weekday: "long" });
export const MASTERY = ["未学", "初识", "理解", "掌握", "熟练"];
const pct = (n: Note) =>
  n.total ? Math.round((100 * n.completed) / n.total) : 0;
function meter(n: Note) {
  return n.total ? (
    <div className="meter" title={n.completed + " / " + n.total}>
      <span style={{ width: pct(n) + "%" }} />
    </div>
  ) : null;
}
function offset(n: number) {
  return n < 0 ? "已过期" : n === 0 ? "今天" : n === 1 ? "明天" : n + " 天后";
}
let masteryChain: Promise<void> = Promise.resolve();
function setMastery(path: string, value: number, refresh: () => void, fail: (m: string) => void) {
  // 串行化快速连点：服务端 CAS 自愈，最终值 = 最后一次点击
  masteryChain = masteryChain.then(async () => {
    try {
      const r = await fetch("/api/notes/mastery", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path, value }),
      });
      if (!r.ok) throw new Error(await r.text());
      fail("");
      refresh();
    } catch (e) {
      fail(e instanceof Error ? e.message : String(e));
    }
  });
  return masteryChain;
}
function Section({
  name,
  count,
  children,
  more,
}: {
  name: string;
  count?: string | number;
  children: React.ReactNode;
  more?: () => void;
}) {
  return (
    <section className="slice">
      <div className="caption">
        <h2>{name}</h2>
        {count != null && <small>{count}</small>}
        <i />
        {more && (
          <button onClick={more}>
            查看规划 <ChevronRight />
          </button>
        )}
      </div>
      {children}
    </section>
  );
}
function Empty({ children }: { children: React.ReactNode }) {
  return <p className="nothing">{children}</p>;
}
function Row({
  e,
  open,
  today,
  compact = false,
  onCheck,
  busy,
}: {
  e: Event;
  open: Props["open"];
  today: string;
  compact?: boolean;
  onCheck?: (e: Event) => void;
  busy?: boolean;
}) {
  const Icon = e.done
    ? CheckCircle2
    : e.kind === "exam"
      ? GraduationCap
      : e.kind === "deadline"
        ? AlarmClock
        : Circle;
  const late = e.state === "overdue";
  const showDue = e.due && e.due !== e.day;
  const detail = compact
    ? late
      ? e.due === today
        ? "今日逾期"
        : short(e.due || "") + " 已逾期"
      : e.due === today
        ? "今天"
        : short(e.due || "")
    : e.state === "missed"
      ? short(e.planned || "") + " 计划"
      : late
        ? short(e.due || "") + " 截止"
        : e.kind === "exam"
          ? "考试"
          : e.kind === "deadline" || (e.due === e.day && e.due)
            ? "截止"
            : e.priority || "";
  const checkable = e.kind === "task" && !!onCheck;
  return (
    <div className={"taskrow " + e.kind + " " + e.state} title={"打开 " + e.path}>
      {checkable ? (
        <button
          className="check"
          disabled={busy}
          title={e.done ? "标记未完成" : "标记完成"}
          onClick={() => onCheck!(e)}
        >
          {e.done ? <CheckCircle2 /> : <Circle />}
        </button>
      ) : (
        <Icon />
      )}
      {e.clock && !compact && <time>{e.clock}</time>}
      <button className="open" onClick={() => open(e.path)}>
        <div>
          <strong>{e.title}</strong>
          <div className="meta">
            {e.course || base(e.path).replace(/\.md$/i, "")}
            {showDue && !compact && " · " + short(e.due!) + " 截止"}
            {compact && e.kind === "deadline" && e.clock && " · " + e.clock}
          </div>
        </div>
        {detail && <span>{detail}</span>}
      </button>
    </div>
  );
}

function Dashboard({ overview: s, open, go, recent, files, onCheck, busy }: Props & { onCheck?: (e: Event) => void; busy?: boolean }) {
  const check = onCheck;
  const valid = s.events.filter((e) => !e.done && e.state !== "past");
  const exams = valid.filter((e) => e.kind === "exam");
  const tasks = s.events.filter(
    (e) =>
      e.kind === "task" &&
      (e.planned === s.today || (!e.planned && e.due === s.today)),
  );
  const backlog = valid.filter(
    (e) => e.kind === "task" && !e.planned && !e.due,
  );
  const showBacklog = tasks.length === 0 && backlog.length > 0;
  const deadlines = valid
    .filter((e) => e.due)
    .sort(
      (a, b) =>
        a.due!.localeCompare(b.due!) ||
        Number(b.state === "overdue") - Number(a.state === "overdue"),
    );
  const courses = Object.values(s.notes).filter((n) => n.view === "course");
  const reads = recent.filter((f) => files.includes(f)).slice(0, 5);
  const [expanded, toggle] = useState(false);
  const plan = () => go("planner");
  const suggestions = Object.values(s.notes)
    .filter((n) => n.view === "resource" || n.view === "plan")
    .slice(0, 6)
    .map((n) => n.path);
  const starting = !exams.length && !!suggestions.length;
  const showResources = starting && !deadlines.length;
  return (
    <>
      {!starting && (
        <Section name="考试倒计时" count={exams.length}>
          {exams.length ? (
            <div className="exams">
              {exams.map((e, i) => {
                const n = s.notes[e.path];
                return (
                  <button
                    className="examcard"
                    key={e.path}
                    onClick={() => open(e.path)}
                    title={e.path}
                  >
                    <div className="line">
                      <strong>{e.course || e.title}</strong>
                      <ArrowUpRight />
                    </div>
                    <div className="line">
                      <b>
                        <LiveIn day={e.day} clock={e.clock} />
                      </b>
                      <i />
                      <span>
                        {short(e.day)} {e.clock}
                      </span>
                    </div>
                    <div className="line sub">
                      {n.scope?.length ? "考点掌握" : "全课掌握"}
                      <i />
                      {n.total
                        ? n.completed + " / " + n.total + " · " + pct(n) + "%"
                        : "暂无知识点"}
                    </div>
                    {meter(n)}
                  </button>
                );
              })}
            </div>
          ) : (
            <Empty>
              还没有待考日期。在课程目录中创建考试笔记，填写 date
              后即可查看倒计时。
            </Empty>
          )}
        </Section>
      )}
      <div className="duo">
        <Section
          name={showBacklog ? "待安排" : "今日计划"}
          count={
            showBacklog
              ? backlog.length
              : tasks.filter((t) => t.done).length + " / " + tasks.length
          }
          more={plan}
        >
          {showBacklog || tasks.length ? (
            (showBacklog ? backlog.slice(0, 4) : tasks).map((e, i) => (
              <Row key={i} e={e} open={open} today={s.today} onCheck={check} busy={busy} />
            ))
          ) : (
            <Empty>今天没有安排任务。</Empty>
          )}
        </Section>
        {showResources ? (
          <Section name="复习资料">
            {suggestions.map((f) => (
              <button
                className="courseLine resourceLine"
                key={f}
                title={f}
                onClick={() => open(f)}
              >
                <NotebookPen />
                <strong>{s.notes[f].title}</strong>
                <i />
                <ArrowUpRight />
              </button>
            ))}
            {files.includes("使用指南.md") && (
              <button
                className="courseLine resourceLine"
                onClick={() => open("使用指南.md")}
              >
                <BookOpen />
                <strong>如何添加考试和计划</strong>
                <i />
                <ChevronRight />
              </button>
            )}
          </Section>
        ) : (
          <Section name="截止事项" count={deadlines.length} more={plan}>
            {deadlines.length ? (
              deadlines
                .slice(0, 5)
                .map((e, i) => (
                  <Row key={i} e={e} compact open={open} today={s.today} />
                ))
            ) : (
              <Empty>没有待处理的截止事项。</Empty>
            )}
          </Section>
        )}
      </div>
      {courses.length > 0 && (
        <Section name="课程">
          {courses.map((c) => (
            <button
              className="courseLine"
              key={c.path}
              onClick={() => open(c.path)}
            >
              <BookOpen />
              <strong>{c.title}</strong>
              <i />
              {meter(c)}
              <span>
                {c.total
                  ? c.completed + " / " + c.total + " 已掌握"
                  : "暂无知识点"}
              </span>
              <ChevronRight />
            </button>
          ))}
        </Section>
      )}
      <Section name="最近阅读">
        {reads.length ? (
          <div className="recent">
            {reads.map((f) => (
              <button title={f} key={f} onClick={() => open(f)}>
                <NotebookPen />
                {base(f)}
              </button>
            ))}
          </div>
        ) : (
          <Empty>打开过的笔记和课件会在这里显示。</Empty>
        )}
      </Section>
      {s.issues.length > 0 && (
        <details
          className="issue"
          open={expanded}
          onToggle={(e) => toggle(e.currentTarget.open)}
        >
          <summary>有 {s.issues.length} 处资料需要检查</summary>
          {s.issues.map((e, i) => (
            <p key={i}>{e}</p>
          ))}
        </details>
      )}
    </>
  );
}

const categories = [
  ["all", "全部"],
  ["task", "任务"],
  ["deadline", "截止"],
  ["exam", "考试"],
  ["done", "已完成"],
];
const chipLabel = (e: Event) => (e.clock ? e.clock + " " : "") + e.title;
const chipClass = (e: Event) =>
  e.kind === "exam"
    ? "exam"
    : e.state === "overdue" || e.state === "missed"
      ? "overdue"
      : e.done
        ? "done"
        : e.kind === "deadline"
          ? "deadline"
          : "plain";

function MonthCalendar({
  s,
  picked,
  pick,
  weekStart,
}: {
  s: Summary;
  picked: string;
  pick: (d: string) => void;
  weekStart: 0 | 1;
}) {
  const [cursor, setCur] = useState(s.today.slice(0, 7));
  const first = new Date(cursor + "-01T12:00:00");
  const lead = (first.getDay() - weekStart + 7) % 7;
  const total = new Date(first.getFullYear(), first.getMonth() + 1, 0).getDate();
  const dows = ["日", "一", "二", "三", "四", "五", "六"];
  const labels = [...dows.slice(weekStart), ...dows.slice(0, weekStart)];
  const byDay = new Map<string, Event[]>();
  for (const e of s.events) {
    const list = byDay.get(e.day) ?? [];
    list.push(e);
    byDay.set(e.day, list);
  }
  const shift = (n: number) => {
    const d = new Date(first.getFullYear(), first.getMonth() + n, 1);
    setCur(d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0"));
  };
  return (
    <section className="cal">
      <div className="calhead">
        <h2>日历</h2>
        <small>
          {first.getFullYear()}年{first.getMonth() + 1}月
        </small>
        <i />
        <button title="上个月" onClick={() => shift(-1)}>
          <ChevronLeft />
        </button>
        <button onClick={() => setCur(s.today.slice(0, 7))}>今天</button>
        <button title="下个月" onClick={() => shift(1)}>
          <ChevronRight />
        </button>
      </div>
      <div className="calgrid">
        {labels.map((d) => (
          <span className="dow" key={d}>
            {d}
          </span>
        ))}
        {Array.from({ length: lead }, (_, i) => (
          <span key={"lead" + i} className="calcell dim" />
        ))}
        {Array.from({ length: total }, (_, i) => {
          const iso = cursor + "-" + String(i + 1).padStart(2, "0");
          const list = byDay.get(iso) ?? [];
          const show = list.filter((e) => e.state !== "done" || e.kind === "exam");
          const extra = show.length - 3;
          return (
            <button
              key={iso}
              className={
                "calcell" +
                (iso === s.today ? " today" : "") +
                (iso === picked ? " picked" : "")
              }
              title={show.map(chipLabel).join("\n")}
              onClick={() => pick(iso)}
            >
              <span className="d">{i + 1}</span>
              {show.slice(0, 3).map((e, j) => (
                <span key={j} className={"calchip " + chipClass(e)}>
                  {chipLabel(e)}
                </span>
              ))}
              {extra > 0 && <span className="calmore">+{extra}</span>}
            </button>
          );
        })}
      </div>
    </section>
  );
}

function Timeline({ overview: s, open, picked, clearPick, onCheck, busy }: Props & { picked: string; clearPick: () => void; onCheck?: (e: Event) => void; busy?: boolean }) {
  const [type, select] = useState("all");
  const [course, filter] = useState("");
  const courses = Array.from(
    new Set(s.events.map((e) => e.course).filter(Boolean)),
  );
  const filtered = s.events.filter(
    (e) =>
      (!picked || e.day === picked) &&
      (!course || course === e.course) &&
      (type === "done"
        ? e.done || e.state === "past"
        : !e.done &&
          e.state !== "past" &&
          (type === "all" ||
            (type === "deadline" && e.due) ||
            type === e.kind)),
  );
  const byDue = type === "deadline";
  const day = (e: Event) => (byDue ? e.due : e.day) || "";
  const group = (e: Event) =>
    e.state === "overdue"
      ? "0"
      : !byDue && e.state === "missed"
        ? "1"
        : day(e) || "z";
  const groups = Array.from(Map.groupBy(filtered, group)).sort(([a], [b]) =>
    a.localeCompare(b),
  );
  const next = date(s.today);
  next.setDate(next.getDate() + 1);
  return (
    <>
      <div className="filters">
        <div>
          {categories.map(([id, name]) => (
            <button
              key={id}
              aria-pressed={type === id}
              onClick={() => select(id)}
            >
              {name}
            </button>
          ))}
        </div>
        <select
          aria-label="筛选课程"
          value={course}
          onChange={(e) => filter(e.target.value)}
        >
          <option value="">全部课程</option>
          {courses.map((c) => (
            <option key={c}>{c}</option>
          ))}
        </select>
      </div>
      {picked && (
        <div className="pickbar">
          <span>
            只看 {short(picked)} · {weekday(picked)}
          </span>
          <button onClick={clearPick}>显示全部</button>
        </div>
      )}
      {!filtered.length && <Empty>当前筛选下没有安排。</Empty>}
      {groups.map(([key, events]) => {
        const name =
          key === "0"
            ? "已逾期"
            : key === "1"
              ? "计划未完成"
              : key === "z"
                ? "未安排"
                : (key === s.today
                    ? "今天 · "
                    : date(key).getTime() === next.getTime()
                      ? "明天 · "
                      : "") +
                  (key.slice(0, 4) === s.today.slice(0, 4)
                    ? ""
                    : key.slice(0, 4) + "年") +
                  short(key) +
                  "  " +
                  weekday(key);
        return (
          <section
            key={key}
            className={
              "dayblock " +
              (key === "0" ? "overdue" : key === s.today ? "now" : "")
            }
          >
            <h2>{name}</h2>
            {events.map((e, i) => (
              <Row
                key={i}
                onCheck={onCheck}
                busy={busy}
                e={
                  byDue && e.kind === "task"
                    ? {
                        ...e,
                        clock: "",
                        day: day(e),
                        state: e.state === "missed" ? "" : e.state,
                      }
                    : e
                }
                today={s.today}
                open={open}
              />
            ))}
          </section>
        );
      })}
    </>
  );
}
export function Schedule(p: Props & { page: "home" | "planner" }) {
  const [picked, setPicked] = useState("");
  const [busy, setBusy] = useState(false);
  async function check(e: Event) {
    setBusy(true);
    try {
      const r = await fetch("/api/tasks/check", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path: e.path, at: e.at, done: !e.done }),
      });
      if (!r.ok) throw new Error(await r.text());
      p.refresh();
    } catch {
      p.refresh();
    } finally {
      setBusy(false);
    }
  }
  const d = p.overview.today;
  return (
    <div className="schedule">
      <div className="paper">
        <div className="topline">
          <div>
            <div className="date">
              <CalendarDays />
              {d.slice(0, 4)}年{short(d)} · {weekday(d)}
            </div>
            <h1>{p.page === "home" ? "复习总览" : "复习规划"}</h1>
          </div>
        </div>
        {p.page === "planner" && (
          <MonthCalendar
            s={p.overview}
            picked={picked}
            pick={(day) => setPicked(day === picked ? "" : day)}
            weekStart={p.settings.weekStart}
          />
        )}
        {p.page === "home" ? (
          <Dashboard {...p} onCheck={check} busy={busy} />
        ) : (
          <Timeline {...p} picked={picked} clearPick={() => setPicked("")} onCheck={check} busy={busy} />
        )}
      </div>
    </div>
  );
}

export function Metadata({
  overview: s,
  path,
  open,
  refresh,
}: {
  overview: Summary;
  path: string;
  open: Props["open"];
  refresh: () => void;
}) {
  const [err, setErr] = useState("");
  const n = s.notes[path];
  if (!n?.view) return null;
  const event = s.events.find((e) => e.path === path && e.kind !== "task");
  const stats =
    n.total > 0
      ? (["exam", "course", "chapter"].includes(n.view) ? "掌握 " : "完成 ") +
        n.completed +
        " / " +
        n.total +
        " · " +
        pct(n) +
        "%"
      : "";
  const isGroup = n.view === "course" || n.view === "chapter";
  const children = isGroup
    ? Object.values(s.notes).filter(
        (item) =>
          item.course === n.course &&
          (n.view === "course"
            ? item.view === "chapter"
            : item.view === "concept" && item.chapter === n.chapter),
      )
    : [];
  return (
    <div className="metabox">
      <div className="line">
        {n.course && (
          <span>
            <BookOpen />
            {n.course}
          </span>
        )}
        {n.view === "concept" && (
          <>
            <span className="masteryset" title="掌握度，点击即存">
              {[0, 1, 2, 3, 4].map((v) => (
                <button
                  key={v}
                  title={MASTERY[v]}
                  className={v === n.mastery ? "on" : ""}
                  onClick={() => setMastery(n.path, v, refresh, setErr)}
                >
                  {v}
                </button>
              ))}
            </span>
            <span>重要性 {n.importance}/5</span>
            {err && <span className="meterr">{err}</span>}
          </>
        )}
        {event && (
          <span>
            <Clock3 />
            {event.day} {event.clock} ·{" "}
            {event.done
              ? "已完成"
              : event.state === "overdue"
                ? "已逾期"
                : event.state === "past"
                  ? "已结束"
                  : offset(event.days)}
          </span>
        )}
        {n.location && (
          <span>
            <MapPin />
            {n.location}
          </span>
        )}
        {n.view === "exam" && (
          <span>{n.scope?.length ? n.scope.join("、") : "按整门课程统计"}</span>
        )}
        {n.view === "plan" && (n.start || n.end) && (
          <span>
            <CalendarClock />
            {n.start || "待定"} 至 {n.end || "待定"}
          </span>
        )}
        {stats && <span>{stats}</span>}
      </div>
      {children.length > 0 && (
        <details>
          <summary>
            <FolderOpen />
            {n.view === "course" ? "章节" : "知识点"} · {children.length}
          </summary>
          {children.map((c) => (
            <button key={c.path} onClick={() => open(c.path)}>
              {c.title}
              <i />
              {c.view === "chapter"
                ? c.completed + " / " + c.total
                : c.mastery == null
                  ? "未评估"
                  : MASTERY[c.mastery]}
              <ChevronRight />
            </button>
          ))}
        </details>
      )}
    </div>
  );
}
