import { useEffect, useState } from "react";
import { Timer, AlarmClock, Hourglass } from "lucide-react";
import type { Event, Summary } from "./Schedule";
import "./countdown.css";

// big-screen per-second countdowns for every exam.
const pad2 = (n: number) => String(n).padStart(2, "0");
const WEEK = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];

function examDate(e: Event): Date {
  return new Date(e.day + "T" + (e.clock || "00:00") + ":00");
}
function split(ms: number) {
  const s = Math.max(0, Math.floor(ms / 1000));
  return {
    days: Math.floor(s / 86400),
    hh: pad2(Math.floor((s % 86400) / 3600)),
    mm: pad2(Math.floor((s % 3600) / 60)),
    ss: pad2(s % 60),
  };
}

// per-second readout, reused on the home exam cards
export function LiveIn({ day, clock }: { day: string; clock?: string }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const target = new Date(day + "T" + (clock || "00:00") + ":00").getTime();
  const diff = target - now;
  if (diff <= 0) return <>已开考</>;
  const { days, hh, mm, ss } = split(diff);
  const sameDay = new Date(now).toDateString() === new Date(target).toDateString();
  if (sameDay) return <>今天 {hh}:{mm}:{ss}</>;
  return (
    <>
      {days}
      <span>天</span> {hh}:{mm}:{ss}
    </>
  );
}

function Card({ e, course, location, now, open }: { e: Event; course?: string; location?: string; now: number; open?: (p: string) => void }) {
  const target = examDate(e).getTime();
  const diff = target - now;
  const past = diff <= 0;
  const { days, hh, mm, ss } = split(diff);
  const urgent = !past && diff < 86400000 * 3;
  const d = e.day ? new Date(e.day + "T12:00:00") : null;
  return (
    <button
      className={"cdcard" + (past ? " past" : urgent ? " urgent" : "")}
      onClick={() => open?.(e.path)}
      title={e.path}
    >
      <div className="cdcourse">{course || e.course || e.title}</div>
      <div className="cddate">
        {e.day} · {d ? WEEK[d.getDay()] : ""} {e.clock && e.clock !== "00:00" ? e.clock : ""}
      </div>
      <div className="cdcount">
        {past ? (
          <span className="cdpast">已开考</span>
        ) : (
          <>
            <em>{days}</em>
            <span className="cdunit">天</span>
            <em>{hh}</em>
            <span className="cdunit">:</span>
            <em>{mm}</em>
            <span className="cdunit">:</span>
            <em>{ss}</em>
          </>
        )}
      </div>
      {location && <div className="cdloc">{location}</div>}
    </button>
  );
}

export function Countdown({ overview: s, open }: { overview: Summary; open?: (p: string) => void }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const exams = s.events
    .filter((e) => e.kind === "exam")
    .sort((a, b) => examDate(a).getTime() - examDate(b).getTime());
  const upcoming = exams.filter((e) => examDate(e).getTime() > now);
  const first = upcoming[0];
  const last = exams[exams.length - 1];
  const toFirst = first ? split(examDate(first).getTime() - now) : null;
  const toLast = last ? split(examDate(last).getTime() - now) : null;
  const clock = new Date(now);
  const wall = `${clock.getFullYear()}-${pad2(clock.getMonth() + 1)}-${pad2(clock.getDate())} ` +
    `${pad2(clock.getHours())}:${pad2(clock.getMinutes())}:${pad2(clock.getSeconds())}`;
  return (
    <div className="bigscreen">
      <header className="cdhead">
        <div className="cdtitle">
          <Timer /> 期末考试 · 全场读秒
        </div>
        <div className="cdwall">{wall}</div>
      </header>
      {first && toFirst && (
        <div className="cdstrip">
          <span>
            <AlarmClock /> 距首考 <b>{first.course || first.title}</b>
          </span>
          <b className="cdaggr">
            {toFirst.days} 天 {toFirst.hh}:{toFirst.mm}:{toFirst.ss}
          </b>
          {toLast && toLast.days > toFirst.days && (
            <span>
              <Hourglass /> 全部考完还需 <b>{toLast.days} 天</b>
            </span>
          )}
        </div>
      )}
      <main className="cdgrid">
        {exams.length ? (
          exams.map((e) => (
            <Card
              key={e.path}
              e={e}
              course={s.notes[e.path]?.course}
              location={s.notes[e.path]?.location}
              now={now}
              open={open}
            />
          ))
        ) : (
          <p className="cdempty">还没有考试笔记（type: exam + date 字段）。</p>
        )}
      </main>
    </div>
  );
}
