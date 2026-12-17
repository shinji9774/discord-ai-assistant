import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import { ApiError } from "../api/types";
import type { Column, Row, TableSnapshot } from "../api/types";
import { MAX_ROWS } from "../limits";
import { applyPaste } from "./pasteToTable";

const TABLE_ID = "t1";
const COLUMNS: Column[] = [
  { id: "c1", name: "名前", type: "text", options: [] },
  { id: "c2", name: "期限", type: "date", options: [] },
];
const INITIAL_CELL_VERSION = 1;

function fullTable(): TableSnapshot {
  const rows: Row[] = Array.from({ length: MAX_ROWS }, (_, i) => ({
    id: `r${i}`,
    order: `o${String(i).padStart(4, "0")}`,
    cells: { c1: { value: `old-${i}`, version: INITIAL_CELL_VERSION } },
  }));
  return { table: { id: TABLE_ID, name: "表", columns: COLUMNS, rowCount: MAX_ROWS, version: 1, inTrash: false }, rows, views: [] };
}

describe("applyPaste", () => {
  it("applyPaste は行の上限で addRow が失敗しても、そこまでの結果と失敗を返す", async () => {
    // 行が上限の表に、1 行目へ「正しい名前」と「不正な日付」、さらに追加 2 行を貼る。
    // 名前は反映され、不正な日付は invalid、行の追加は row_limit で失敗する
    const snapshot = fullTable();
    const api = createMemoryWorkspaceApi({ tables: [snapshot] });
    const table = {
      changeCells: async (changes: Parameters<typeof api.patchCells>[1]) => (await api.patchCells(TABLE_ID, changes)).results,
      addRow: (cells: Parameters<typeof api.addRow>[1]["cells"]) => api.addRow(TABLE_ID, { cells }),
    };
    const plan = {
      changes: [
        { rowIndex: 0, columnId: "c1", text: "新しい名前" },
        { rowIndex: 0, columnId: "c2", text: "あした" },
      ],
      newRowCount: 2,
      truncated: false,
    };

    const outcome = await applyPaste({ plan, rows: snapshot.rows, columns: COLUMNS, table });

    expect({ ...outcome, failure: outcome.failure instanceof ApiError ? outcome.failure.body.code : outcome.failure }).toEqual({
      results: [
        { rowId: "r0", columnId: "c2", status: "invalid", message: expect.any(String) },
        { rowId: "r0", columnId: "c1", status: "ok", cell: { value: "新しい名前", version: INITIAL_CELL_VERSION + 1 } },
      ],
      failure: "row_limit",
    });
  });
});
