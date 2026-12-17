import { generateKeyBetween } from "fractional-indexing";
import { describe, expect, it } from "vitest";
import afterCases from "../../../internal/workspace/orderkey/testdata/after_cases.json";

interface AfterCase {
  last: string;
  expected: string;
}

const CASES: AfterCase[] = afterCases;
const NO_LAST_KEY = "";

describe("fractional-indexing", () => {
  it("fractional-indexing の generateKeyBetween は Go と共通の期待値と一致する", () => {
    // 条件: Go の orderkey.After の期待値（last と、その直後のキー）。last が空なら先頭のキー
    // 内容: SPA で使うライブラリの generateKeyBetween(last, null) が、全ケースで Go のキーと一致する
    const lasts = CASES.map((c) => c.last);

    const result = lasts.map((last) => ({
      last,
      expected: generateKeyBetween(last === NO_LAST_KEY ? null : last, null),
    }));

    expect(result).toEqual(CASES);
  });
});
