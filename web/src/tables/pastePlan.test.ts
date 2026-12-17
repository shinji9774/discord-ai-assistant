import { describe, expect, it } from "vitest";
import type { Column, Row } from "../api/types";
import { MAX_ROWS } from "../limits";
import { maxRowsInView, planPaste } from "./pastePlan";

const COLUMNS: Column[] = [
  { id: "c1", name: "名前", type: "text", options: [] },
  { id: "c2", name: "メモ", type: "text", options: [] },
];

function emptyRows(count: number): Row[] {
  return Array.from({ length: count }, (_, i) => ({ id: `r${i}`, order: `o${i}`, cells: {} }));
}

function pastedGrid(rowCount: number, colCount: number): string[][] {
  return Array.from({ length: rowCount }, (_, r) => Array.from({ length: colCount }, (_, c) => `${r}-${c}`));
}

describe("planPaste", () => {
  it("planPaste は列の範囲を超える分を捨て、足りない行を追加する", () => {
    // 3 行 × 2 列の表の左上に 10 行 × 8 列を貼ると、変更は 10 行 × 2 列、追加は 10 - 3 = 7 行
    const pastedRows = 10;
    const pastedCols = 8;
    const rows = emptyRows(3);

    const plan = planPaste({
      grid: pastedGrid(pastedRows, pastedCols),
      startRow: 0,
      startCol: 0,
      rows,
      visibleColumns: COLUMNS,
      maxRows: MAX_ROWS,
    });

    expect(plan).toEqual({
      changes: Array.from({ length: pastedRows }, (_, r) => [
        { rowIndex: r, columnId: "c1", text: `${r}-0` },
        { rowIndex: r, columnId: "c2", text: `${r}-1` },
      ]).flat(),
      newRowCount: pastedRows - rows.length,
      truncated: false,
    });
  });

  it("planPaste は 1000 行を超える分を捨て truncated を返す", () => {
    // 998 行の表の最後の行から 5 行を貼ると、収まるのは最後の行 + 追加 2 行の 3 行。残り 2 行は捨てる
    const existingRows = MAX_ROWS - 2;
    const rows = emptyRows(existingRows);
    const startRow = existingRows - 1;
    const pastedRows = 5;
    const keptRows = MAX_ROWS - startRow;

    const plan = planPaste({
      grid: pastedGrid(pastedRows, 1),
      startRow,
      startCol: 0,
      rows,
      visibleColumns: COLUMNS,
      maxRows: MAX_ROWS,
    });

    expect(plan).toEqual({
      changes: Array.from({ length: keptRows }, (_, i) => ({ rowIndex: startRow + i, columnId: "c1", text: `${i}-0` })),
      newRowCount: MAX_ROWS - existingRows,
      truncated: true,
    });
  });

  it("planPaste は起点の列から右へ並べ、列が足りない分を捨てる", () => {
    // 2 列目を起点に 3 列を貼ると、入るのは 2 列目の 1 列だけ
    const rows = emptyRows(1);

    const plan = planPaste({
      grid: [["a", "b", "c"]],
      startRow: 0,
      startCol: 1,
      rows,
      visibleColumns: COLUMNS,
      maxRows: MAX_ROWS,
    });

    expect(plan).toEqual({ changes: [{ rowIndex: 0, columnId: "c2", text: "a" }], newRowCount: 0, truncated: false });
  });

  it("planPaste は絞り込んだビューで、表全体の 1000 行を超える分を捨て truncated を返す", () => {
    // 表は 1000 行で、ビューは 10 行だけを見せている。最後の行（添字 9）から 5 行を貼ると、収まるのはその 1 行だけ（新しい行は追加できない）
    const shownRows = 10;
    const startRow = shownRows - 1;
    const pastedRows = 5;
    const rows = emptyRows(shownRows);
    const maxRows = maxRowsInView({ maxRows: MAX_ROWS, totalRowCount: MAX_ROWS, shownRowCount: shownRows });

    const plan = planPaste({ grid: pastedGrid(pastedRows, 1), startRow, startCol: 0, rows, visibleColumns: COLUMNS, maxRows });

    expect(plan).toEqual({ changes: [{ rowIndex: startRow, columnId: "c1", text: "0-0" }], newRowCount: 0, truncated: true });
  });
});
