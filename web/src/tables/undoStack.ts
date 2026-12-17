import type { CellChange, CellResult, CellValue, Row } from "../api/types";
import type { WorkspaceApi } from "../api/workspaceApi";
import { MAX_CELL_CHANGES } from "../limits";

export type UndoEntry =
  | { kind: "cells"; changes: { rowId: string; columnId: string; before: CellValue; afterVersion: number }[] }
  | { kind: "addRow"; rowId: string }
  | { kind: "deleteRow"; row: Row };

export interface UndoResult {
  conflicts: CellResult[];
  invalid: CellResult[];
}

export class UndoStack {
  private entries: UndoEntry[] = [];

  push(e: UndoEntry): void {
    this.entries.push(e);
  }

  pop(): UndoEntry | undefined {
    return this.entries.pop();
  }

  clear(): void {
    this.entries = [];
  }

  get size(): number {
    return this.entries.length;
  }
}

async function undoCells(
  api: WorkspaceApi,
  tableId: string,
  changes: Extract<UndoEntry, { kind: "cells" }>["changes"],
): Promise<UndoResult> {
  const conflicts: CellResult[] = [];
  const invalid: CellResult[] = [];
  for (let start = 0; start < changes.length; start += MAX_CELL_CHANGES) {
    const chunk: CellChange[] = changes.slice(start, start + MAX_CELL_CHANGES).map((c) => ({
      rowId: c.rowId,
      columnId: c.columnId,
      value: c.before,
      baseVersion: c.afterVersion,
    }));
    const { results } = await api.patchCells(tableId, chunk);
    conflicts.push(...results.filter((r) => r.status === "conflict"));
    invalid.push(...results.filter((r) => r.status === "invalid"));
  }
  return { conflicts, invalid };
}

export async function undo(api: WorkspaceApi, tableId: string, e: UndoEntry): Promise<UndoResult> {
  if (e.kind === "cells") {
    return undoCells(api, tableId, e.changes);
  }
  if (e.kind === "addRow") {
    await api.deleteRow(tableId, e.rowId);
    return { conflicts: [], invalid: [] };
  }
  const cells = Object.fromEntries(Object.entries(e.row.cells).map(([columnId, cell]) => [columnId, cell.value]));
  await api.addRow(tableId, { id: e.row.id, order: e.row.order, cells });
  return { conflicts: [], invalid: [] };
}
