import { act, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import { ApiError } from "../api/types";
import type { CellChange, CellValue, Column, Row, TableSnapshot, View } from "../api/types";
import type { WorkspaceApi } from "../api/workspaceApi";
import { MAX_CELL_CHANGES, MAX_ROWS } from "../limits";
import { renderWithProviders } from "../test/renderWithProviders";
import { visibleContent } from "../test/tableContent";
import { useTable } from "./useTable";
import type { UseTable } from "./useTable";

const TABLE_ID = "t1";
const COLUMNS: Column[] = [
  { id: "c1", name: "名前", type: "text", options: [] },
  { id: "c2", name: "メモ", type: "text", options: [] },
];
const INITIAL_CELL_VERSION = 1;
const MISSING_COLUMN_ID = "c-missing";
const NEW_COLUMN_INPUT = { name: "備考", type: "text" } as const;
const COLUMN_LIMITED_VIEW: View = {
  id: "v1",
  name: "名前だけ",
  layout: "grid",
  filters: [],
  sorts: [],
  visibleColumnIds: ["c1"],
  dateColumnId: "",
  order: "a0",
};

function seededTable(rowCount: number): TableSnapshot {
  const rows: Row[] = Array.from({ length: rowCount }, (_, i) => ({
    id: `r${i}`,
    order: `o${String(i).padStart(4, "0")}`,
    cells: Object.fromEntries(COLUMNS.map((c) => [c.id, { value: `${c.id}-${i}`, version: INITIAL_CELL_VERSION }])),
  }));
  return {
    table: { id: TABLE_ID, name: "表", columns: COLUMNS, rowCount, version: 1, inTrash: false },
    rows,
    views: [],
  };
}

function setCell(row: number, column: string, value: CellValue): CellChange {
  return { rowId: `r${row}`, columnId: column, value, baseVersion: INITIAL_CELL_VERSION };
}

// api の patchCells が受け取った件数を記録する（fake の挙動はそのまま）。
function recordingApi(base: WorkspaceApi): { api: WorkspaceApi; patchSizes: number[] } {
  const patchSizes: number[] = [];
  const api: WorkspaceApi = {
    ...base,
    patchCells: async (tableId, changes) => {
      patchSizes.push(changes.length);
      return base.patchCells(tableId, changes);
    },
  };
  return { api, patchSizes };
}

async function mountTable(api: WorkspaceApi): Promise<() => UseTable> {
  let latest: UseTable | undefined;
  function Probe(): null {
    latest = useTable(TABLE_ID);
    return null;
  }
  renderWithProviders(<Probe />, { api });
  await waitFor(() => expect(latest?.snapshot).toBeDefined());
  return () => latest as UseTable;
}

async function inAct<T>(action: () => Promise<T>): Promise<T> {
  let result: T | undefined;
  await act(async () => {
    result = await action();
  });
  return result as T;
}

describe("useTable", () => {
  it("useTable の changeCells は 1200 件を 500・500・200 件に分けて送る", async () => {
    // 600 行 × 2 列の 1200 セルを 1 回で変更すると、patchCells は MAX_CELL_CHANGES ごとに分かれる
    const remainder = 200;
    const changeCount = MAX_CELL_CHANGES * 2 + remainder;
    const rowCount = changeCount / COLUMNS.length;
    const { api, patchSizes } = recordingApi(createMemoryWorkspaceApi({ tables: [seededTable(rowCount)] }));
    const table = await mountTable(api);
    const changes = Array.from({ length: rowCount }, (_, i) => COLUMNS.map((c) => setCell(i, c.id, `new-${i}`))).flat();

    await inAct(() => table().changeCells(changes));

    expect(patchSizes).toEqual([MAX_CELL_CHANGES, MAX_CELL_CHANGES, remainder]);
  });

  it("useTable の changeCells は invalid のセルを変えず、ほかのセルの変更を反映する", async () => {
    // 存在しない列への変更（invalid）と、ふつうの変更を一緒に送る。表全体の内容は、ふつうの変更だけが反映された形になる
    const api = createMemoryWorkspaceApi({ tables: [seededTable(2)] });
    const table = await mountTable(api);
    const changes = [setCell(0, "c1", "変更後"), setCell(1, MISSING_COLUMN_ID, "無効")];
    const expected = { columns: COLUMNS, rows: [{ c1: "変更後", c2: "c2-0" }, { c1: "c1-1", c2: "c2-1" }] };

    const results = await inAct(() => table().changeCells(changes));

    expect(results.map((r) => r.status)).toEqual(["ok", "invalid"]);
    await waitFor(() => expect(visibleContent(table().snapshot as TableSnapshot)).toEqual(expected));
    expect(visibleContent(await api.getTable(TABLE_ID))).toEqual(expected);
  });

  it("useTable の changeCells は conflict のセルを最新の値に置き換える", async () => {
    // 画面が読んだあとに、別の人が同じセルを変更した。古い version での変更は反映されず、画面は別の人の値になる
    const api = createMemoryWorkspaceApi({ tables: [seededTable(1)] });
    const table = await mountTable(api);
    await api.patchCells(TABLE_ID, [setCell(0, "c1", "他の人の値")]);
    const expected = { columns: COLUMNS, rows: [{ c1: "他の人の値", c2: "c2-0" }] };

    const results = await inAct(() => table().changeCells([setCell(0, "c1", "自分の値")]));

    expect(results.map((r) => r.status)).toEqual(["conflict"]);
    await waitFor(() => expect(visibleContent(table().snapshot as TableSnapshot)).toEqual(expected));
  });

  it("useTable の undo は changeCells の変更を元の表に戻す", async () => {
    // 2 回に分けて送る件数を変更したあとで取り消すと、表全体が変更前に戻り、取り消せないセルは無い
    const changeCount = MAX_CELL_CHANGES + 1;
    const initial = seededTable(changeCount);
    const api = createMemoryWorkspaceApi({ tables: [initial] });
    const table = await mountTable(api);
    await inAct(() => table().changeCells(Array.from({ length: changeCount }, (_, i) => setCell(i, "c1", `new-${i}`))));

    const result = await inAct(() => table().undo());

    expect(result).toEqual({ conflicts: [], invalid: [] });
    await waitFor(() => expect(visibleContent(table().snapshot as TableSnapshot)).toEqual(visibleContent(initial)));
  });

  it("useTable の addRow は行の上限に達していると row_limit で失敗する", async () => {
    // 行が MAX_ROWS ある表に行を足すと拒否され、行数は変わらない
    const api = createMemoryWorkspaceApi({ tables: [seededTable(MAX_ROWS)] });
    const table = await mountTable(api);

    const failure = inAct(() => table().addRow()).catch((e: unknown) => e);

    expect(await failure).toBeInstanceOf(ApiError);
    expect(((await failure) as ApiError).body.code).toBe("row_limit");
    expect(table().snapshot?.rows.length).toBe(MAX_ROWS);
  });

  it("表示する列を指定したビューを開いたまま列を追加すると、新しい列がそのビューに出る", async () => {
    // 条件: 表示する列に c1 だけを指定したビューがある表を開いたまま、列を追加する
    // 内容: 取り直しで、ビューの表示する列が c1 と新しい列の ID になる（キャッシュのビューが fake の応答と一致する）
    const initial: TableSnapshot = { ...seededTable(1), views: [COLUMN_LIMITED_VIEW] };
    const api = createMemoryWorkspaceApi({ tables: [initial] });
    const table = await mountTable(api);

    const added = await inAct(() => table().addColumn(NEW_COLUMN_INPUT));

    const expected = [{ ...COLUMN_LIMITED_VIEW, visibleColumnIds: ["c1", added.columns[added.columns.length - 1]?.id] }];
    await waitFor(() => expect(table().snapshot?.views).toEqual(expected));
  });
});
