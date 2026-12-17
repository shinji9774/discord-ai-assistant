import type { Column, View } from "../api/types";

// ビューの visibleColumnIds が空なら全列、空でなければ、リストにある列を表の列の順に返す。
// ビューが無い表も全列を出す。
export function visibleColumnsOf(view: Pick<View, "visibleColumnIds"> | undefined, columns: Column[]): Column[] {
  if (view === undefined || view.visibleColumnIds.length === 0) return columns;
  return columns.filter((c) => view.visibleColumnIds.includes(c.id));
}
