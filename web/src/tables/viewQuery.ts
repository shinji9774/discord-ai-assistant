import type { CellValue, Column, Filter, Row, Sort, View } from "../api/types";
import { asText, elementTexts, normalizeValue } from "./cellValues";

// Go の internal/workspace/query.go と同じ規則。共通の期待値ファイルが正。
type ColumnsById = Map<string, Column>;

// 絞り込み（すべて AND）と並べ替えを適用し、新しい配列で返す。
// cols にない列を参照する条件・並べ替えは無視する。同値の行は元の order 順になる。
export function applyView(view: Pick<View, "filters" | "sorts">, cols: Column[], rows: Row[]): Row[] {
  const colById: ColumnsById = new Map(cols.map((c) => [c.id, c]));
  const ordered = [...rows].sort((a, b) => compareStrings(a.order, b.order));
  const filtered = ordered.filter((r) => matchesAll(r, view.filters, colById));
  return sortRows(filtered, view.sorts, colById);
}

function compareStrings(a: string, b: string): number {
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

function cellValue(row: Row, col: Column): CellValue {
  return row.cells[col.id]?.value ?? null;
}

function matchesAll(row: Row, filters: Filter[], colById: ColumnsById): boolean {
  return filters.every((f) => {
    const col = colById.get(f.columnId);
    return col === undefined || matchesFilter(col, cellValue(row, col), f);
  });
}

function matchesFilter(col: Column, v: CellValue, f: Filter): boolean {
  const text = asText(col, v) ?? "";
  switch (f.op) {
    case "equals":
      return matchesEquals(col, v, text, f.value);
    case "contains":
      return text.toLowerCase().includes(f.value.toLowerCase());
    case "isEmpty":
      return text === "";
    case "isNotEmpty":
      return text !== "";
    case "before":
      return col.type !== "date" || (text !== "" && text < f.value);
    case "after":
      return col.type !== "date" || (text !== "" && text > f.value);
  }
}

function matchesEquals(col: Column, v: CellValue, text: string, want: string): boolean {
  if (col.type === "multiSelect" || col.type === "person") return elements(col, v).includes(want);
  return text === want;
}

// 解釈できない値は空
function elements(col: Column, v: CellValue): string[] {
  const result = normalizeValue(col, v);
  if (!result.ok || result.value === null || typeof result.value === "string") return [];
  return elementTexts(result.value);
}

function sortRows(rows: Row[], sorts: Sort[], colById: ColumnsById): Row[] {
  const active = sorts.flatMap((s) => {
    const col = colById.get(s.columnId);
    return col === undefined ? [] : [{ col, descending: s.descending }];
  });
  return [...rows].sort((a, b) => {
    for (const { col, descending } of active) {
      const c = compareText(asText(col, cellValue(a, col)) ?? "", asText(col, cellValue(b, col)) ?? "", descending);
      if (c !== 0) return c;
    }
    return 0;
  });
}

// 空の値は昇順・降順のどちらでも最後にする。
function compareText(a: string, b: string, descending: boolean): number {
  if (a === b) return 0;
  if (a === "") return 1;
  if (b === "") return -1;
  return a < b !== descending ? -1 : 1;
}
