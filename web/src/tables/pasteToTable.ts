import type { CellChange, CellResult, CellValue, Column, Row } from "../api/types";
import { parseCellText, toCellChange } from "./cellText";
import type { PastePlan } from "./pastePlan";
import type { UseTable } from "./useTable";

type PasteTarget = Pick<UseTable, "changeCells" | "addRow">;

export interface PasteOutcome {
  results: CellResult[];
  failure?: unknown; // 送信が失敗したときの例外。results は、失敗するまでに分かった分
}

// planPaste の結果を表に反映する。既存の行は changeCells、足りない行は addRow で入れる。
// 列の型に合わない値は送らず、invalid の結果として返す（4.9）。
// 送信が失敗しても投げず、そこまでの結果と失敗を返す。
export async function applyPaste(args: { plan: PastePlan; rows: Row[]; columns: Column[]; table: PasteTarget }): Promise<PasteOutcome> {
  const { plan, rows, columns, table } = args;
  const columnById = new Map(columns.map((c) => [c.id, c]));
  const rejected: CellResult[] = [];
  const changes: CellChange[] = [];
  const newRows: Record<string, CellValue>[] = Array.from({ length: plan.newRowCount }, () => ({}));

  for (const { rowIndex, columnId, text } of plan.changes) {
    const column = columnById.get(columnId);
    if (column === undefined) continue;
    const row = rows[rowIndex];
    const parsed = parseCellText(column, text);
    if (!parsed.ok) {
      rejected.push({ rowId: row?.id ?? "", columnId, status: "invalid", message: parsed.message });
    } else if (row !== undefined) {
      changes.push(toCellChange(row, column, parsed.value));
    } else if (parsed.value !== null) {
      Object.assign(newRows[rowIndex - rows.length] ?? {}, { [columnId]: parsed.value });
    }
  }

  const results: CellResult[] = [];
  try {
    results.push(...(await table.changeCells(changes)));
    for (const cells of newRows) {
      await table.addRow(cells);
    }
  } catch (failure) {
    return { results: [...rejected, ...results], failure };
  }
  return { results: [...rejected, ...results] };
}
