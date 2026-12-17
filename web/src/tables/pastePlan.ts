import type { Column, Row } from "../api/types";

export interface PasteChange {
  rowIndex: number; // rows の添字。rows.length 以上は、これから追加する行
  columnId: string;
  text: string;
}

export interface PastePlan {
  changes: PasteChange[];
  newRowCount: number;
  truncated: boolean;
}

// 貼り付けの起点（startRow, startCol）から、表示中の列と行の範囲に収まる分だけを変更にする。
// 列が足りない分は捨て、行が足りない分は newRowCount だけ追加する。maxRows を超える行は捨てる。
export function planPaste(args: {
  grid: string[][];
  startRow: number;
  startCol: number;
  rows: Row[];
  visibleColumns: Column[];
  maxRows: number;
}): PastePlan {
  const { grid, startRow, startCol, rows, visibleColumns, maxRows } = args;
  const rowCapacity = Math.max(0, maxRows - startRow);
  const pastedRows = grid.slice(0, rowCapacity);
  const changes = pastedRows.flatMap((cells, i) =>
    cells.flatMap((text, j) => {
      const column = visibleColumns[startCol + j];
      return column === undefined ? [] : [{ rowIndex: startRow + i, columnId: column.id, text }];
    }),
  );
  return {
    changes,
    newRowCount: Math.max(0, startRow + pastedRows.length - rows.length),
    truncated: pastedRows.length < grid.length,
  };
}

// 絞り込んだビューは、表の一部の行だけを見せる。表全体の上限までに貼れる行数を、見せている行の添字を基準にした値で返す。
export function maxRowsInView(args: { maxRows: number; totalRowCount: number; shownRowCount: number }): number {
  const hiddenRowCount = args.totalRowCount - args.shownRowCount;
  return args.maxRows - hiddenRowCount;
}
