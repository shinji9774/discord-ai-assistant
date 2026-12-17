import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Route, Routes } from "react-router";
import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import type { Column, Page, Row, TableSnapshot, View } from "../api/types";
import { AuthGate } from "../auth/AuthGate";
import { PageEditor } from "../pages/PageEditor";
import { TableViewBlock } from "../pages/TableViewBlock";
import { renderWithProviders } from "../test/renderWithProviders";
import { TableViews } from "./TableViews";

const CELL_VERSION = 1;
const TITLE_COLUMN: Column = { id: "c-title", name: "名前", type: "text", options: [] };
const DATE_COLUMN: Column = { id: "c-date", name: "日付", type: "date", options: [] };
const COLUMNS = [TITLE_COLUMN, DATE_COLUMN];
const TITLE_LABEL = "名前";
const BEFORE_TITLE = "会議";
const AFTER_TITLE = "打ち合わせ";
const FIRST_REGION = "1 つ目の表示";
const SECOND_REGION = "2 つ目の表示";
const PAGE_ID = "p1";
const TABLE_NAMES = ["予定表", "タスク表"];

function calendarView(id: string, name: string, order: string): View {
  return {
    id,
    name,
    layout: "calendar",
    filters: [],
    sorts: [],
    visibleColumnIds: COLUMNS.map((c) => c.id),
    dateColumnId: DATE_COLUMN.id,
    order,
  };
}

function snapshotOf(tableId: string, name: string, title: string, views: View[], inTrash = false): TableSnapshot {
  const rows: Row[] = [
    {
      id: `${tableId}-r1`,
      order: "a0",
      cells: { [TITLE_COLUMN.id]: { value: title, version: CELL_VERSION }, [DATE_COLUMN.id]: { value: "2026-12-10", version: CELL_VERSION } },
    },
  ];
  return { table: { id: tableId, name, columns: COLUMNS, rowCount: rows.length, version: 1, inTrash }, rows, views };
}

function tableViewBlock(id: string, tableId: string): unknown {
  return { id, type: "tableView", props: { tableId }, children: [] };
}

describe("TableViews", () => {
  it("TableViews は同じ表の 2 つのビューに、片方で変えたセルを同時に反映する", async () => {
    // 条件: 同じ表を 2 か所に表示する（どちらもカレンダーのビュー）。1 か所目で行の詳細を開き、名前のセルを書き換えて確定する
    // 内容: 2 か所目の予定の名前も、再読み込みなしで書き換わる
    const table = snapshotOf("t1", "予定表", BEFORE_TITLE, [calendarView("v1", "カレンダー", "a0")]);
    renderWithProviders(
      <AuthGate>
        <section aria-label={FIRST_REGION}>
          <TableViews tableId="t1" />
        </section>
        <section aria-label={SECOND_REGION}>
          <TableViews tableId="t1" />
        </section>
      </AuthGate>,
      { api: createMemoryWorkspaceApi({ tables: [table] }) },
    );
    const first = await screen.findByRole("region", { name: FIRST_REGION });
    const second = screen.getByRole("region", { name: SECOND_REGION });
    await userEvent.click(await within(first).findByText(BEFORE_TITLE));
    const titleInput = await within(first).findByLabelText(TITLE_LABEL);
    await userEvent.clear(titleInput);

    await userEvent.type(titleInput, AFTER_TITLE);
    await userEvent.tab();

    await waitFor(() => expect(within(second).getByText(AFTER_TITLE)).toBeDefined());
    expect(within(second).queryByText(BEFORE_TITLE)).toBeNull();
  });

  it("TableViewBlock はゴミ箱にある表を何も描画しない", async () => {
    // 条件: ブロックが参照する表がゴミ箱にある
    // 内容: ブロックの中身が空のまま（表の名前もビューも出ない）
    const table = snapshotOf("t1", "予定表", BEFORE_TITLE, [calendarView("v1", "カレンダー", "a0")], true);
    renderWithProviders(
      <AuthGate>
        <div aria-label="ブロック">
          <TableViewBlock tableId="t1" />
        </div>
      </AuthGate>,
      { api: createMemoryWorkspaceApi({ tables: [table] }) },
    );
    const block = await screen.findByLabelText("ブロック");

    await waitFor(() => expect(block.textContent).toBe(""));
  });

  it("1 つの本文に置いた 2 つの tableView ブロックが、それぞれの表を描画する", async () => {
    // 条件: ページの本文に、異なる表を参照する tableView ブロックが 2 つある
    // 内容: 2 つの表の名前が、それぞれ見出しとして出る（カレンダーの月の見出しとは名前で区別する）
    const page: Page = {
      id: PAGE_ID,
      title: "進行",
      order: "a0",
      content: [tableViewBlock("b1", "t1"), tableViewBlock("b2", "t2")],
      version: 1,
      inTrash: false,
    };
    const tables = [
      snapshotOf("t1", "予定表", BEFORE_TITLE, [calendarView("v1", "カレンダー", "a0")]),
      snapshotOf("t2", "タスク表", AFTER_TITLE, [calendarView("v2", "締め切り", "a0")]),
    ];
    renderWithProviders(
      <AuthGate>
        <Routes>
          <Route path="/pages/:id" element={<PageEditor />} />
        </Routes>
      </AuthGate>,
      { api: createMemoryWorkspaceApi({ pages: [page], tables }), initialPath: `/pages/${PAGE_ID}` },
    );

    const headings = await Promise.all(TABLE_NAMES.map((name) => screen.findByRole("heading", { name })));

    expect(headings.map((h) => h.textContent)).toEqual(TABLE_NAMES);
  });
});
