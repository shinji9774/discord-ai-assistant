import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useRef } from "react";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import type { CellChange, CellResult, CellValue, ColumnType, Row, Table, TableSnapshot } from "../api/types";
import { MAX_CELL_CHANGES } from "../limits";
import { UndoStack, undo as undoEntry } from "./undoStack";
import type { UndoEntry, UndoResult } from "./undoStack";

export const tableQueryKey = (tableId: string): readonly string[] => ["table", tableId];

type CellsEntry = Extract<UndoEntry, { kind: "cells" }>;

export interface UseTable {
  snapshot?: TableSnapshot;
  isPending: boolean;
  isError: boolean;
  error: Error | null;
  // MAX_CELL_CHANGES 件ごとに分けて送り、応答でキャッシュを更新し、反映された変更を取り消しに積む。
  // 途中の送信が失敗したときは、反映済みの分を積んでから失敗を投げる。
  changeCells(changes: CellChange[]): Promise<CellResult[]>;
  addRow(cells?: Record<string, CellValue>): Promise<Row>;
  deleteRow(rowId: string): Promise<void>;
  // 直前の変更を戻す。戻せなかったセルは結果で返す。送信が失敗したときは、再試行できるよう積み直して失敗を投げる。
  undo(): Promise<UndoResult>;
  addColumn(input: { name: string; type: ColumnType }): Promise<Table>;
  updateColumn(colId: string, input: { name?: string; type?: ColumnType }): Promise<Table>;
  deleteColumn(colId: string): Promise<void>;
  reorderColumns(columnIds: string[]): Promise<Table>;
}

function cellKey(rowId: string, columnId: string): string {
  return JSON.stringify([rowId, columnId]);
}

function valuesBefore(snapshot: TableSnapshot | undefined, changes: CellChange[]): Map<string, CellValue> {
  const rowsById = new Map((snapshot?.rows ?? []).map((r) => [r.id, r]));
  return new Map(changes.map((c) => [cellKey(c.rowId, c.columnId), rowsById.get(c.rowId)?.cells[c.columnId]?.value ?? null]));
}

function appliedChanges(before: Map<string, CellValue>, results: CellResult[]): CellsEntry["changes"] {
  return results.flatMap((r) =>
    r.status === "ok"
      ? [{ rowId: r.rowId, columnId: r.columnId, before: before.get(cellKey(r.rowId, r.columnId)) ?? null, afterVersion: r.cell.version }]
      : [],
  );
}

// ok と conflict の結果のセル（conflict は最新の値）をキャッシュの行に反映する。
function withResults(snapshot: TableSnapshot, results: CellResult[]): TableSnapshot {
  const cellsByRow = new Map<string, Row["cells"]>();
  for (const r of results) {
    if (r.status === "invalid") continue;
    cellsByRow.set(r.rowId, { ...cellsByRow.get(r.rowId), [r.columnId]: r.cell });
  }
  const rows = snapshot.rows.map((row) => {
    const changed = cellsByRow.get(row.id);
    return changed === undefined ? row : { ...row, cells: { ...row.cells, ...changed } };
  });
  return { ...snapshot, rows };
}

// 取り消しのスタックは、この hook を使う画面ごと・表ごとに持つ。表の読み直しでは消さない。
function useUndoStack(tableId: string): UndoStack {
  const holder = useRef<{ tableId: string; stack: UndoStack } | null>(null);
  if (holder.current === null || holder.current.tableId !== tableId) {
    holder.current = { tableId, stack: new UndoStack() };
  }
  return holder.current.stack;
}

export function useTable(tableId: string): UseTable {
  const api = useWorkspaceApi();
  const queryClient = useQueryClient();
  const undoStack = useUndoStack(tableId);
  const query = useQuery({
    queryKey: tableQueryKey(tableId),
    queryFn: () => api.getTable(tableId),
    refetchOnWindowFocus: true,
    refetchOnMount: "always",
  });

  return useMemo(() => {
    const key = tableQueryKey(tableId);
    const update = (change: (snapshot: TableSnapshot) => TableSnapshot): void => {
      queryClient.setQueryData<TableSnapshot>(key, (old) => (old === undefined ? old : change(old)));
    };
    const reload = (): Promise<void> => queryClient.invalidateQueries({ queryKey: key });

    return {
      snapshot: query.data,
      isPending: query.isPending,
      isError: query.isError,
      error: query.error,

      async changeCells(changes) {
        const results: CellResult[] = [];
        const applied: CellsEntry["changes"] = [];
        try {
          for (let start = 0; start < changes.length; start += MAX_CELL_CHANGES) {
            const chunk = changes.slice(start, start + MAX_CELL_CHANGES);
            const before = valuesBefore(queryClient.getQueryData<TableSnapshot>(key), chunk);
            const response = await api.patchCells(tableId, chunk);
            update((s) => ({ ...withResults(s, response.results), table: { ...s.table, columns: response.columns } }));
            results.push(...response.results);
            applied.push(...appliedChanges(before, response.results));
          }
        } finally {
          if (applied.length > 0) undoStack.push({ kind: "cells", changes: applied });
        }
        return results;
      },

      async addRow(cells = {}) {
        const row = await api.addRow(tableId, { cells });
        undoStack.push({ kind: "addRow", rowId: row.id });
        update((s) => ({ ...s, table: { ...s.table, rowCount: s.rows.length + 1 }, rows: [...s.rows, row] }));
        return row;
      },

      async deleteRow(rowId) {
        const row = await api.deleteRow(tableId, rowId);
        undoStack.push({ kind: "deleteRow", row });
        update((s) => {
          const rows = s.rows.filter((r) => r.id !== rowId);
          return { ...s, table: { ...s.table, rowCount: rows.length }, rows };
        });
      },

      async undo() {
        const entry = undoStack.pop();
        if (entry === undefined) return { conflicts: [], invalid: [] };
        try {
          return await undoEntry(api, tableId, entry);
        } catch (error) {
          undoStack.push(entry);
          throw error;
        } finally {
          await reload();
        }
      },

      // 列の操作は Go が views の表示列も変えるため、deleteColumn と同じく取り直す。
      async addColumn(input) {
        const table = await api.addColumn(tableId, input);
        await reload();
        return table;
      },
      async updateColumn(colId, input) {
        const table = await api.updateColumn(tableId, colId, input);
        await reload();
        return table;
      },
      async deleteColumn(colId) {
        await api.deleteColumn(tableId, colId);
        await reload();
      },
      async reorderColumns(columnIds) {
        const table = await api.reorderColumns(tableId, columnIds);
        await reload();
        return table;
      },
    };
  }, [api, queryClient, tableId, undoStack, query.data, query.isPending, query.isError, query.error]);
}
