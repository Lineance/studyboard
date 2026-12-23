import assert from "node:assert/strict";
import test from "node:test";
import { parseBV, manualParts, suggest, keywords, watchURL } from "../src/videoMatch.ts";

test("video links only use the BV id and selected P", () => {
  const id = "BV1234567890";
  assert.equal(parseBV(id), id);
  assert.equal(parseBV("https://www.bilibili.com/video/" + id + "/?p=4"), id);
  assert.equal(parseBV("https://example.org/video/" + id), undefined);
  assert.equal(watchURL(id, 7), "https://www.bilibili.com/video/" + id + "/?p=7");
});

test("manual imports keep explicit part numbers and reject duplicates", () => {
  assert.deepEqual(manualParts("Intro\nP7 Example").map(p => p.page), [1, 7]);
  assert.throws(() => manualParts("P3 First\nP3 Second"));
});

test("topic text outranks numbering and ambiguous matches stay empty", () => {
  const notes = [
    { title: "1.2 矩阵", path: "a.md" },
    { title: "1.3 行列式", path: "b.md" },
  ];
  assert.deepEqual(suggest("1.2 行列式", notes), ["b.md"]);
  assert.deepEqual(suggest("1.2 预备知识", notes), []);
  assert.deepEqual(suggest("矩阵", [...notes, {title: "矩阵", path: "c.md"}]), []);
  const rules = keywords("| 1.2 矩阵 | 向量,乘积 |\n| 1.3 行列式 | 向量乘积,展开 |", notes);
  assert.deepEqual(suggest("向量乘积", notes, rules), ["b.md"]);
  assert.deepEqual(suggest("向量与展开", notes, rules), ["a.md","b.md"]);
});
