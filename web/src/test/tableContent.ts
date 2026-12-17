import type { CellValue, Column, TableSnapshot } from "../api/types";

export interface VisibleContent {
  columns: Column[];
  rows: Record<string, CellValue>[];
}

// 利用者に見える内容だけを取り出す。version と行 ID は含めず、行は order の順に並べ、
// 各行は列 ID から値への対応にする（セルが無い列は null）。
export function visibleContent(snapshot: TableSnapshot): VisibleContent {
  const rows = [...snapshot.rows]
    .sort((a, b) => a.order.localeCompare(b.order))
    .map((row) =>
      Object.fromEntries(snapshot.table.columns.map((column) => [column.id, row.cells[column.id]?.value ?? null])),
    );
  return { columns: structuredClone(snapshot.table.columns), rows };
}
