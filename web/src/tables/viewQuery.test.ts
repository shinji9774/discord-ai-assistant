import { describe, expect, it } from "vitest";
import type { CellValue, Column, Row, View } from "../api/types";
import viewQueryCases from "../../../testdata/workspace/view_query_cases.json";
import { applyView } from "./viewQuery";

interface ViewQueryCase {
  name: string;
  columns: Column[];
  rows: { id: string; order: string; cells: Record<string, CellValue> }[];
  view: Pick<View, "filters" | "sorts">;
  expectedRowIds: string[];
}

// JSON は列の型を string と推論するため、期待値ファイルの形（Go の dto と同じ）として型を付ける
const CASES = viewQueryCases as unknown as ViewQueryCase[];
const UNWRITTEN_CELL_VERSION = 0;

// 期待値ファイルのセルは値だけなので、API の Row の形（値と version）に包む
function toRows(rows: ViewQueryCase["rows"]): Row[] {
  return rows.map((r) => ({
    id: r.id,
    order: r.order,
    cells: Object.fromEntries(
      Object.entries(r.cells).map(([columnId, value]) => [columnId, { value, version: UNWRITTEN_CELL_VERSION }]),
    ),
  }));
}

describe("applyView", () => {
  it.each(CASES.map((c) => [c.name, c] as const))("applyView は共通の期待値の行の並びと一致する: %s", (_name, c) => {
    // 条件: Go と共通の期待値ファイルの 1 ケース（列・行・絞り込みと並べ替え）
    // 内容: 適用後の行 ID の並びが期待値と一致する
    const rows = toRows(c.rows);

    const result = applyView(c.view, c.columns, rows);

    expect(result.map((r) => r.id)).toEqual(c.expectedRowIds);
  });

  it("applyView は渡された行の配列を並べ替えない", () => {
    // 条件: Order と逆の並びで行を渡し、並べ替えなしのビューを適用する
    // 内容: 結果は Order 順になり、渡した配列の並びは変わらない
    const rows = toRows([
      { id: "r2", order: "b", cells: {} },
      { id: "r1", order: "a", cells: {} },
    ]);

    const result = applyView({ filters: [], sorts: [] }, [], rows);

    expect({ result: result.map((r) => r.id), input: rows.map((r) => r.id) }).toEqual({
      result: ["r1", "r2"],
      input: ["r2", "r1"],
    });
  });
});
