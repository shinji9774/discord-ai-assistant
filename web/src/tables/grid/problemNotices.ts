import type { CellResult, Column } from "../../api/types";

const MAX_LISTED_PROBLEMS = 5;
const TEXT_CELL_UNIT = "セル";
const TEXT_REST_PREFIX = "ほか";
const TEXT_LIST_SEPARATOR = "、";

export interface ProblemTexts {
  conflict: string;
  invalid: string;
}

// 衝突したセルの数と、変更できなかったセルの列と理由を、利用者に見せる文にする（3.2、4.9）。
export function problemNotices(columns: Column[], problems: { conflicts: CellResult[]; invalid: CellResult[] }, texts: ProblemTexts): string[] {
  const columnName = (columnId: string): string => columns.find((c) => c.id === columnId)?.name ?? columnId;
  const notices: string[] = [];
  if (problems.conflicts.length > 0) {
    notices.push(`${texts.conflict}（${problems.conflicts.length} ${TEXT_CELL_UNIT}）`);
  }
  if (problems.invalid.length > 0) {
    const listed = problems.invalid
      .slice(0, MAX_LISTED_PROBLEMS)
      .map((r) => `${columnName(r.columnId)}: ${r.status === "invalid" ? r.message : ""}`);
    const rest = problems.invalid.length - listed.length;
    notices.push(`${texts.invalid}（${problems.invalid.length} ${TEXT_CELL_UNIT}）${listed.join(TEXT_LIST_SEPARATOR)}${rest > 0 ? `${TEXT_LIST_SEPARATOR}${TEXT_REST_PREFIX} ${rest} ${TEXT_CELL_UNIT}` : ""}`);
  }
  return notices;
}

export function splitResults(results: CellResult[]): { conflicts: CellResult[]; invalid: CellResult[] } {
  return {
    conflicts: results.filter((r) => r.status === "conflict"),
    invalid: results.filter((r) => r.status === "invalid"),
  };
}
