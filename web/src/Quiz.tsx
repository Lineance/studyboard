import { createContext, useContext, useId, useState } from "react";
import type { Components } from "react-markdown";
import { ArrowRight, CheckCircle2, RotateCcw, XCircle } from "lucide-react";
import "./quiz.css";

type Scope = {
  vault: string;
  path: string;
  files: string[];
  open: (path: string) => void;
};
export const QuizScope = createContext<Scope | null>(null);

type Question = {
  question: string;
  options: string[];
  answer: number;
  explanation: string;
  next?: string;
};

function parse(raw: string): Question | null {
  try {
    const q = JSON.parse(raw);
    if (
      typeof q?.question !== "string" || !q.question.trim() ||
      !Array.isArray(q.options) || q.options.length < 2 || q.options.length > 8 ||
      !q.options.every((x: unknown) => typeof x === "string" && x.trim()) ||
      !Number.isInteger(q.answer) || q.answer < 1 || q.answer > q.options.length ||
      typeof q.explanation !== "string" || !q.explanation.trim()
    ) return null;
    return q;
  } catch {
    return null;
  }
}

// Only note readers supply a scope. Agent replies and ordinary code stay inert.
export const QuizBlock: NonNullable<Components["pre"]> = ({ node, children }) => {
  const scope = useContext(QuizScope);
  const code = node?.children[0];
  if (scope && code?.type === "element" && code.tagName === "code" &&
      Array.isArray(code.properties.className) &&
      code.properties.className.includes("language-quiz")) {
    const text = code.children[0];
    const q = text?.type === "text" && parse(text.value);
    if (q) {
      const id = JSON.stringify([scope.vault, scope.path, node?.position?.start.line]);
      return <Quiz key={id + text.value} id={id} q={q} scope={scope} />;
    }
  }
  return <pre>{children}</pre>;
};

type Result = { selected: number; attempts: number; correct: number };
const empty = { selected: 0, attempts: 0, correct: 0 };

function load(key: string, version: string, count: number): Result {
  try {
    const r = JSON.parse(localStorage.getItem(key) || "null");
    if (r?.version === version && Number.isInteger(r.selected) &&
        r.selected >= 0 && r.selected <= count && Number.isInteger(r.attempts) &&
        Number.isInteger(r.correct) && r.correct >= 0 && r.attempts >= r.correct)
      return r;
  } catch {}
  return empty;
}

function Quiz({ id, q, scope }: { id: string; q: Question; scope: Scope }) {
  const group = useId();
  const key = "sb.quiz." + id;
  const version = JSON.stringify([q.question, q.options, q.answer]);
  const [result, setResult] = useState(() => load(key, version, q.options.length));
  const [choice, choose] = useState(result.selected);
  const [unsaved, warn] = useState(false);
  const done = result.selected > 0;
  const right = result.selected === q.answer;
  const letter = (n: number) => String.fromCharCode(64 + n);

  function save(next: Result) {
    setResult(next);
    try {
      localStorage.setItem(key, JSON.stringify({ ...next, version }));
      warn(false);
    } catch {
      warn(true);
    }
  }

  return (
    <div className="quiz">
      <div className="quiz-row">
        <strong>单选题</strong>
        <span>已答 {result.attempts} 次 · 答对 {result.correct} 次</span>
      </div>
      <fieldset>
        <legend>{q.question}</legend>
        {q.options.map((option, i) => {
          const n = i + 1;
          const mark = done && n === q.answer ? "correct" :
            done && n === choice ? "wrong" : "";
          return (
            <label key={n} className={mark}>
              <input type="radio" name={group} checked={choice === n}
                disabled={done} onChange={() => choose(n)} />
              <b>{letter(n)}</b><span>{option}</span>
              {mark === "correct" && <CheckCircle2 aria-label="正确选项" />}
              {mark === "wrong" && <XCircle aria-label="回答错误" />}
            </label>
          );
        })}
      </fieldset>
      <div aria-live="polite">
        {done && <div className="quiz-feedback">
          <strong>{right ? "回答正确" : "本次选了 " + letter(choice) + "，正确答案是 " + letter(q.answer)}</strong>
          <p>{q.explanation}</p>
        </div>}
        {unsaved && <small>浏览器未能保存本次记录。</small>}
      </div>
      <div className="quiz-actions">
        {!done ? <button className="action" disabled={!choice}
          onClick={() => save({ selected: choice, attempts: result.attempts + 1,
            correct: result.correct + Number(choice === q.answer) })}>提交答案</button> :
          <button onClick={() => { choose(0); save({ ...result, selected: 0 }); }}>
            <RotateCcw /> 再做一次
          </button>}
        {done && q.next && scope.files.includes(q.next) &&
          <button className="action" onClick={() => scope.open(q.next!)}>下一题 <ArrowRight /></button>}
      </div>
    </div>
  );
}
