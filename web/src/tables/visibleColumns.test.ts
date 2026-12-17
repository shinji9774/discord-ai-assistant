import { describe, expect, it } from "vitest";
import type { Column } from "../api/types";
import { visibleColumnsOf } from "./visibleColumns";

const NAME: Column = { id: "c-name", name: "名前", type: "text", options: [] };
const DATE: Column = { id: "c-date", name: "日付", type: "date", options: [] };
const MEMO: Column = { id: "c-memo", name: "メモ", type: "text", options: [] };

describe("visibleColumnsOf", () => {
  it("visibleColumnsOf は visibleColumnIds が空のビューで全列を返す", () => {
    // 条件: visibleColumnIds が空のビュー。表には 3 列ある（後から追加した列も含む）
    // 内容: 表の全列を、表の列の順に返す
    const columns = [NAME, DATE, MEMO];

    const shown = visibleColumnsOf({ visibleColumnIds: [] }, columns);

    expect(shown).toEqual(columns);
  });

  it("visibleColumnsOf は visibleColumnIds が空でないビューで、リストにある列を表の列の順に返す", () => {
    // 条件: リストが [メモ, 名前] の順のビュー。表の列の順は 名前、日付、メモ
    // 内容: 日付は出ず、名前、メモの順（表の列の順）で返す
    const columns = [NAME, DATE, MEMO];

    const shown = visibleColumnsOf({ visibleColumnIds: [MEMO.id, NAME.id] }, columns);

    expect(shown).toEqual([NAME, MEMO]);
  });
});
