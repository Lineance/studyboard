import type { Note } from "./Schedule";

export type Part = { page: number; part: string; cid: number; duration: number };
export type Link = Part & {
  bv: string;
  course: string;
  targets: string[];
  watched: boolean;
};

export function parseBV(input: string) {
  const id = input.trim();
  if (/^BV[a-zA-Z0-9]{10}$/.test(id)) return id;
  try {
    const u = new URL(id);
    if (/^(www\.|m\.)?bilibili\.com$/.test(u.hostname) && /^https?:$/.test(u.protocol))
      return u.pathname.match(/^\/video\/(BV[a-zA-Z0-9]{10})\/?$/)?.[1];
  } catch {}
}

export function manualParts(text: string): Part[] {
  const seen = new Set<number>();
  return text.trim().split(/\r?\n/).filter(l => l.trim()).map((line, i) => {
    const m = line.trim().match(/^P(\d+)[\s:：.-]+(.+)$/i);
    const page = m ? Number(m[1]) : i + 1;
    const part = (m?.[2] ?? line).trim();
    if (page < 1 || page > 10000 || seen.has(page) || !part)
      throw Error("分 P 编号重复或无效，请检查目录");
    seen.add(page);
    return { page, part, duration: 0, cid: 0 };
  });
}

function clean(s: string) {
  return s.normalize("NFKC").toLowerCase().replace(/^第[一二三四五六七八九十\d]+章/, "")
    .replace(/[^\p{L}]/gu, "").replace(/的/g, "");
}

// Optional course-local Markdown table: note title | keywords separated by commas.
export function keywords(markdown: string, notes: Note[]) {
  const rules: { word: string; path: string }[] = [];
  for (const line of markdown.split(/\r?\n/)) {
    const [title, words] = line.trim().replace(/^\||\|$/g, "").split("|").map(s => s.trim());
    if (!words) continue;
    const targets = notes.filter(n => n.title === title || n.path === title);
    if (targets.length !== 1) continue;
    for (const word of words.split(/[,，、]/).map(clean)) {
      if (word.length >= 2) rules.push({ word, path: targets[0].path });
    }
  }
  return rules;
}

// Prefer topic text to chapter numbers. Numbers only break close ties.
export function suggest(title: string, notes: Note[], rules: ReturnType<typeof keywords> = []): string[] {
  const text = clean(title);
  if (text.length < 2) return [];
  const found = rules.filter(r => text.includes(r.word));
  if (found.length) {
    const longest = found.filter(r => !found.some(x => x.word !== r.word && x.word.includes(r.word)));
    return [...new Set(longest.map(r => r.path))];
  }
  const num = title.match(/\d+\.\d+/)?.[0];
  const pairs = (s: string) => new Set(Array.from(s.slice(1), (_, i) => s.slice(i, i + 2)));
  const words = pairs(text);
  let best = 0, second = 0, path = "";
  for (const n of notes) {
    const topic = clean(n.title);
    if (topic.length < 2) continue;
    const keys = pairs(topic);
    const hits = [...keys].filter(k => words.has(k)).length;
    let score = 2 * hits / (words.size + keys.size);
    if (text === topic) score = 1;
    else if (text.includes(topic) || topic.includes(text))
      score = Math.max(score, .35 + .5 * Math.min(topic.length, text.length) / Math.max(topic.length, text.length));
    if (num && n.title.match(/\d+\.\d+/)?.[0] === num) score += .08;
    if (n.view === "chapter") score -= .09;
    if (score > best) {
      second = best;
      best = score;
      path = n.path;
    } else second = Math.max(second, score);
  }
  return best >= .49 && best - second >= .055 ? [path] : [];
}

export function watchURL(bv: string, page: number) {
  return "https://www.bilibili.com/video/" + bv + "/?p=" + page;
}
