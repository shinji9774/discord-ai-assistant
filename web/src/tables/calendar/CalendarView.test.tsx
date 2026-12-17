import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "../../api/memoryWorkspaceApi";
import type { Column, Row, TableSnapshot, View } from "../../api/types";
import { AuthGate } from "../../auth/AuthGate";
import { renderWithProviders } from "../../test/renderWithProviders";
import { TableViews } from "../TableViews";
import { calendarEvents } from "./CalendarView";

const TABLE_ID = "t1";
const CELL_VERSION = 1;
const TITLE_COLUMN: Column = { id: "c-title", name: "名前", type: "text", options: [] };
const DATE_COLUMN: Column = { id: "c-date", name: "日付", type: "date", options: [] };
const MEMO_COLUMN: Column = { id: "c-memo", name: "メモ", type: "text", options: [] };
const COLUMNS = [TITLE_COLUMN, DATE_COLUMN, MEMO_COLUMN];
const DELETED_COLUMN_ID = "c-deleted";
const DETAIL_DIALOG = "行の詳細";

const CALENDAR_VIEW: View = {
  id: "v-calendar",
  name: "予定",
  layout: "calendar",
  filters: [],
  sorts: [],
  visibleColumnIds: [TITLE_COLUMN.id, DATE_COLUMN.id], // メモは隠す
  dateColumnId: DATE_COLUMN.id,
  order: "a0",
};

function row(id: string, order: string, values: Record<string, string>): Row {
  return {
    id,
    order,
    cells: Object.fromEntries(Object.entries(values).map(([columnId, value]) => [columnId, { value, version: CELL_VERSION }])),
  };
}

describe("calendarEvents", () => {
  it("calendarEvents は削除済みの日付列を参照するビューで空を返す", () => {
    // 条件: ビューの dateColumnId が、表に存在しない列（削除済み）を指している。行には日付の値が入っている
    // 内容: 予定は 1 件も出ない
    const view: View = { ...CALENDAR_VIEW, dateColumnId: DELETED_COLUMN_ID };
    const rows = [row("r1", "a0", { [TITLE_COLUMN.id]: "会議", [DATE_COLUMN.id]: "2026-12-10" })];

    const events = calendarEvents(view, COLUMNS, rows);

    expect(events).toEqual([]);
  });

  it("calendarEvents は日付として読めない値の行を出さない", () => {
    // 条件: 日付の値が、ISO 形式・スラッシュ形式・日付として読めない文字列・存在しない日・空の 5 行
    // 内容: 読める 2 行だけが、最初の text 列をタイトル、YYYY-MM-DD の日付として並ぶ
    const rows = [
      row("r1", "a0", { [TITLE_COLUMN.id]: "会議", [DATE_COLUMN.id]: "2026-12-10" }),
      row("r2", "a1", { [TITLE_COLUMN.id]: "締め切り", [DATE_COLUMN.id]: "2026/12/9" }),
      row("r3", "a2", { [TITLE_COLUMN.id]: "未定", [DATE_COLUMN.id]: "来週" }),
      row("r4", "a3", { [TITLE_COLUMN.id]: "存在しない日", [DATE_COLUMN.id]: "2026-02-30" }),
      row("r5", "a4", { [TITLE_COLUMN.id]: "日付なし" }),
    ];

    const events = calendarEvents(CALENDAR_VIEW, COLUMNS, rows);

    expect(events).toEqual([
      { rowId: "r1", title: "会議", date: "2026-12-10" },
      { rowId: "r2", title: "締め切り", date: "2026-12-09" },
    ]);
  });
});

describe("CalendarView", () => {
  it("CalendarView の予定を選ぶと RowDetail に全列の値を出す", async () => {
    // 条件: メモ列を隠したカレンダーのビューで、予定「会議」を選ぶ（FullCalendar の予定をクリックし、eventClick から onSelectRow を通る）
    // 内容: 行の詳細に、隠している列も含めた全列の値が、列の順に出る
    const snapshot: TableSnapshot = {
      table: { id: TABLE_ID, name: "予定表", columns: COLUMNS, rowCount: 1, version: 1, inTrash: false },
      rows: [row("r1", "a0", { [TITLE_COLUMN.id]: "会議", [DATE_COLUMN.id]: "2026-12-10", [MEMO_COLUMN.id]: "会議室 A" })],
      views: [CALENDAR_VIEW],
    };
    renderWithProviders(
      <AuthGate>
        <TableViews tableId={TABLE_ID} />
      </AuthGate>,
      { api: createMemoryWorkspaceApi({ tables: [snapshot] }) },
    );

    await userEvent.click(await screen.findByText("会議"));

    const dialog = await screen.findByRole("dialog", { name: DETAIL_DIALOG });
    const values = within(dialog)
      .getAllByRole("textbox")
      .map((input) => (input as HTMLInputElement).value);
    expect(values).toEqual(["会議", "2026-12-10", "会議室 A"]);
  });
});
