import type { CellChange, CellValue, Column, Row } from "../api/types";
import { normalizeValue } from "./cellValues";
import type { NormalizeResult } from "./cellValues";

const MULTI_SELECT_SEPARATOR = ",";
// セルがまだ無い（空の）ときの version。サーバと同じ値。
const MISSING_CELL_VERSION = 0;
const REASON_PERSON_TEXT = "参加者は選択して入力してください";

// グリッドで入力・貼り付けされた文字列を、列の型に合う値にする。
export function parseCellText(column: Column, text: string): NormalizeResult {
  if (column.type === "multiSelect") {
    return normalizeValue(column, text.split(MULTI_SELECT_SEPARATOR).map((label) => label.trim()));
  }
  if (column.type === "person") {
    return text.trim() === "" ? normalizeValue(column, null) : { ok: false, message: REASON_PERSON_TEXT };
  }
  return normalizeValue(column, text);
}

export function toCellChange(row: Row, column: Column, value: CellValue): CellChange {
  return { rowId: row.id, columnId: column.id, value, baseVersion: row.cells[column.id]?.version ?? MISSING_CELL_VERSION };
}
