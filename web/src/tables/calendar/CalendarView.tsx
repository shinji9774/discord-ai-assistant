import dayGridPlugin from "@fullcalendar/daygrid";
import FullCalendar from "@fullcalendar/react";
import { useMemo } from "react";
import type { Column, Row, View } from "../../api/types";
import { asText, normalizeValue } from "../cellValues";
import "./CalendarView.css";

const TEXT_CHOOSE_DATE_COLUMN = "日付の列を選んでください";
const CALENDAR_INITIAL_VIEW = "dayGridMonth";

export interface CalendarEvent {
  rowId: string;
  title: string;
  date: string;
}

function dateColumnOf(view: View, cols: Column[]): Column | undefined {
  const column = cols.find((c) => c.id === view.dateColumnId);
  return column?.type === "date" ? column : undefined;
}

// 正規化した日付（YYYY-MM-DD）。空や日付として読めない値は null
function dateOf(row: Row, column: Column): string | null {
  const result = normalizeValue(column, row.cells[column.id]?.value ?? null);
  return result.ok && typeof result.value === "string" ? result.value : null;
}

// 日付の列が無い（削除された）か date 型でなければ空。タイトルは最初の text 列の値。
export function calendarEvents(view: View, cols: Column[], rows: Row[]): CalendarEvent[] {
  const dateColumn = dateColumnOf(view, cols);
  if (dateColumn === undefined) return [];
  const titleColumn = cols.find((c) => c.type === "text");
  return rows.flatMap((row) => {
    const date = dateOf(row, dateColumn);
    if (date === null) return [];
    const title = titleColumn === undefined ? "" : (asText(titleColumn, row.cells[titleColumn.id]?.value ?? null) ?? "");
    return [{ rowId: row.id, title, date }];
  });
}

interface Props {
  view: View;
  columns: Column[]; // 表のすべての列
  rows: Row[]; // ビューの絞り込みと並べ替えを済ませた行
  onSelectRow: (rowId: string) => void;
}

export function CalendarView({ view, columns, rows, onSelectRow }: Props): React.JSX.Element {
  const events = useMemo(
    () => calendarEvents(view, columns, rows).map((e) => ({ id: e.rowId, title: e.title, start: e.date, allDay: true })),
    [view, columns, rows],
  );
  if (dateColumnOf(view, columns) === undefined) return <p>{TEXT_CHOOSE_DATE_COLUMN}</p>;
  return (
    <div className="calendar-view">
      <FullCalendar
        plugins={[dayGridPlugin]}
        initialView={CALENDAR_INITIAL_VIEW}
        events={events}
        eventClick={(info) => onSelectRow(info.event.id)}
        height="auto"
      />
    </div>
  );
}
