import { describe, expect, it } from "vitest";
import type { Column } from "../api/types";
import { parseCellText } from "./cellText";

const MULTI_SELECT: Column = { id: "c1", name: "タグ", type: "multiSelect", options: [] };
const PERSON: Column = { id: "c2", name: "担当", type: "person", options: [] };
const DATE: Column = { id: "c3", name: "期限", type: "date", options: [] };

describe("parseCellText", () => {
  it("parseCellText は複数選択の文字列をカンマで分けてラベルの配列にする", () => {
    // 「a, b」は 2 つのラベルになり、まだ無いラベルは addedOptions に入る
    const text = "a, b";

    const result = parseCellText(MULTI_SELECT, text);

    expect(result).toEqual({ ok: true, value: ["a", "b"], addedOptions: ["a", "b"] });
  });

  it("parseCellText は人の列の文字列を拒否し、空なら空にする", () => {
    // 名前から ID は決められないので、空でない文字列は変更しない
    const results = [parseCellText(PERSON, "山田"), parseCellText(PERSON, "")];

    expect(results.map((r) => r.ok)).toEqual([false, true]);
  });

  it("parseCellText は型に合わない日付を理由つきで拒否する", () => {
    // 日付の列に日付でない文字列
    const result = parseCellText(DATE, "あした");

    expect(result.ok).toBe(false);
  });
});
