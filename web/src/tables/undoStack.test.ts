import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import type { CellResult, Column, Row, TableSnapshot } from "../api/types";
import type { WorkspaceApi } from "../api/workspaceApi";
import { MAX_CELL_CHANGES } from "../limits";
import { visibleContent } from "../test/tableContent";
import { UndoStack, undo } from "./undoStack";
import type { UndoEntry } from "./undoStack";

const TABLE_ID = "t1";
const COLUMN_ID = "c1";
const TEXT_COLUMN: Column = { id: COLUMN_ID, name: "名前", type: "text", options: [] };
const INITIAL_CELL_VERSION = 1;
const MESSAGE_CELL_NOT_FOUND = "行または列が見つかりません。";

function textRow(id: string, order: string, value: string): Row {
  return { id, order, cells: { [COLUMN_ID]: { value, version: INITIAL_CELL_VERSION } } };
}

function snapshotOf(rows: Row[]): TableSnapshot {
  return {
    table: { id: TABLE_ID, name: "表", columns: [TEXT_COLUMN], rowCount: rows.length, version: 1, inTrash: false },
    rows,
    views: [],
  };
}

async function undoAll(api: WorkspaceApi, stack: UndoStack): Promise<void> {
  for (let e = stack.pop(); e; e = stack.pop()) {
    await undo(api, TABLE_ID, e);
  }
}

async function undoRecordingPatchSizes(api: WorkspaceApi, entry: UndoEntry): Promise<number[]> {
  const sizes: number[] = [];
  const recording: WorkspaceApi = {
    ...api,
    patchCells: async (tableId, changes) => {
      sizes.push(changes.length);
      return api.patchCells(tableId, changes);
    },
  };
  await undo(recording, TABLE_ID, entry);
  return sizes;
}

describe("UndoStack", () => {
  it("UndoStack_積んだ順と逆に取り出す_最後に積んだものから返る", () => {
    // 条件: 3 つ積む。内容: pop は新しいものから返り、空になると undefined、clear で size が 0 になる。
    const stack = new UndoStack();
    stack.push({ kind: "addRow", rowId: "r1" });
    stack.push({ kind: "addRow", rowId: "r2" });

    const popped = stack.pop();

    expect({ popped, size: stack.size }).toEqual({ popped: { kind: "addRow", rowId: "r2" }, size: 1 });
  });

  it("UndoStack_clear_履歴が空になる", () => {
    // 条件: 積んだ後に clear する。内容: size が 0 で pop は undefined。
    const stack = new UndoStack();
    stack.push({ kind: "addRow", rowId: "r1" });

    stack.clear();

    expect({ size: stack.size, popped: stack.pop() }).toEqual({ size: 0, popped: undefined });
  });
});

describe("undo", () => {
  it("undo_セルの変更と行の追加と行の削除を積んで3回戻す_最初の状態の見える内容に戻る", async () => {
    // 条件: セルの変更、行の追加、行の削除をこの順に行い、それぞれを積む。内容: 3 回戻すと最初の表の内容に戻る。
    const api = createMemoryWorkspaceApi({ tables: [snapshotOf([textRow("r1", "a", "old"), textRow("r2", "b", "keep")])] });
    const before = visibleContent(await api.getTable(TABLE_ID));
    const stack = new UndoStack();
    const patched = await api.patchCells(TABLE_ID, [
      { rowId: "r1", columnId: COLUMN_ID, value: "new", baseVersion: INITIAL_CELL_VERSION },
    ]);
    const patchedCell = patched.results[0];
    if (patchedCell?.status !== "ok") {
      throw new Error("セルの変更に失敗");
    }
    stack.push({
      kind: "cells",
      changes: [{ rowId: "r1", columnId: COLUMN_ID, before: "old", afterVersion: patchedCell.cell.version }],
    });
    const added = await api.addRow(TABLE_ID, { cells: { [COLUMN_ID]: "added" } });
    stack.push({ kind: "addRow", rowId: added.id });
    const deleted = await api.deleteRow(TABLE_ID, "r2");
    stack.push({ kind: "deleteRow", row: deleted });

    await undoAll(api, stack);

    expect(visibleContent(await api.getTable(TABLE_ID))).toEqual(before);
  });

  it("undo_取り消しの間に別の人が変えたセルがある_conflictsで返しそのセルを変えない", async () => {
    // 条件: 2 つのセルの取り消しのうち、1 つは別の人が先に変更している。内容: 衝突した方は conflicts に入り値が残り、もう一方は戻る。
    const api = createMemoryWorkspaceApi({ tables: [snapshotOf([textRow("r1", "a", "new"), textRow("r2", "b", "new")])] });
    const othersEdit = await api.patchCells(TABLE_ID, [
      { rowId: "r1", columnId: COLUMN_ID, value: "by someone", baseVersion: INITIAL_CELL_VERSION },
    ]);
    const entry: UndoEntry = {
      kind: "cells",
      changes: [
        { rowId: "r1", columnId: COLUMN_ID, before: "old", afterVersion: INITIAL_CELL_VERSION },
        { rowId: "r2", columnId: COLUMN_ID, before: "old", afterVersion: INITIAL_CELL_VERSION },
      ],
    };

    const result = await undo(api, TABLE_ID, entry);

    const expectedConflict: CellResult = {
      rowId: "r1",
      columnId: COLUMN_ID,
      status: "conflict",
      cell: { value: "by someone", version: INITIAL_CELL_VERSION + 1 },
    };
    expect({ result, content: visibleContent(await api.getTable(TABLE_ID)) }).toEqual({
      result: { conflicts: [expectedConflict], invalid: [] },
      content: { columns: [TEXT_COLUMN], rows: [{ [COLUMN_ID]: "by someone" }, { [COLUMN_ID]: "old" }] },
    });
    expect(othersEdit.results[0]?.status).toBe("ok");
  });

  it("undo_上限を1件超えるセルの変更_2回のpatchCellsに分けて全て戻す", async () => {
    // 条件: MAX_CELL_CHANGES + 1 件のセルの取り消し。内容: patchCells が MAX_CELL_CHANGES 件と 1 件に分かれ、全セルが戻る。
    const count = MAX_CELL_CHANGES + 1;
    const ids = Array.from({ length: count }, (_, i) => i);
    const rows = ids.map((i) => textRow(`r${i}`, `o${String(i).padStart(4, "0")}`, "new"));
    const api = createMemoryWorkspaceApi({ tables: [snapshotOf(rows)] });
    const entry: UndoEntry = {
      kind: "cells",
      changes: ids.map((i) => ({ rowId: `r${i}`, columnId: COLUMN_ID, before: "old", afterVersion: INITIAL_CELL_VERSION })),
    };

    const sizes = await undoRecordingPatchSizes(api, entry);

    expect({ sizes, content: visibleContent(await api.getTable(TABLE_ID)) }).toEqual({
      sizes: [MAX_CELL_CHANGES, 1],
      content: { columns: [TEXT_COLUMN], rows: ids.map(() => ({ [COLUMN_ID]: "old" })) },
    });
  });

  it("undo_取り消しの間に消された行のセル_invalidで返し他のセルは戻す", async () => {
    // 条件: 2 行のセルの取り消しのうち、1 行は別の人が先に削除している。内容: 消えた行のセルは invalid で返り、残った行のセルは戻る。
    const api = createMemoryWorkspaceApi({ tables: [snapshotOf([textRow("r1", "a", "new"), textRow("r2", "b", "new")])] });
    await api.deleteRow(TABLE_ID, "r1");
    const entry: UndoEntry = {
      kind: "cells",
      changes: [
        { rowId: "r1", columnId: COLUMN_ID, before: "old", afterVersion: INITIAL_CELL_VERSION },
        { rowId: "r2", columnId: COLUMN_ID, before: "old", afterVersion: INITIAL_CELL_VERSION },
      ],
    };

    const result = await undo(api, TABLE_ID, entry);

    const expectedInvalid: CellResult = {
      rowId: "r1",
      columnId: COLUMN_ID,
      status: "invalid",
      message: MESSAGE_CELL_NOT_FOUND,
    };
    expect({ result, content: visibleContent(await api.getTable(TABLE_ID)) }).toEqual({
      result: { conflicts: [], invalid: [expectedInvalid] },
      content: { columns: [TEXT_COLUMN], rows: [{ [COLUMN_ID]: "old" }] },
    });
  });

  it("undo_行の削除_同じidとorderとセルの値で行が戻る", async () => {
    // 条件: 行を削除して deleteRow を積む。内容: 取り消すと同じ id・order・値の行が戻る。
    const api = createMemoryWorkspaceApi({ tables: [snapshotOf([textRow("r1", "a", "keep")])] });
    const deleted = await api.deleteRow(TABLE_ID, "r1");

    await undo(api, TABLE_ID, { kind: "deleteRow", row: deleted });

    const restored = (await api.getTable(TABLE_ID)).rows;
    expect(restored).toEqual([textRow("r1", "a", "keep")]);
  });
});

