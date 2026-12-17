// この型は Go の internal/webapi/dto.go と対になる。項目名は JSON のまま（camelCase）。

export interface Me {
  userId: string;
  name: string;
  isStaff: boolean;
}

export interface Member {
  id: string;
  name: string;
}

export interface PageSummary {
  id: string;
  title: string;
  order: string;
}

export interface Page {
  id: string;
  title: string;
  order: string;
  content: unknown;
  version: number;
  inTrash: boolean;
}

export type ColumnType = "text" | "select" | "multiSelect" | "date" | "person" | "link";

export interface SelectOption {
  label: string;
  color: string;
}

export interface Column {
  id: string;
  name: string;
  type: ColumnType;
  options: SelectOption[];
}

export interface TableSummary {
  id: string;
  name: string;
}

export interface Table {
  id: string;
  name: string;
  columns: Column[];
  rowCount: number;
  version: number;
  inTrash: boolean;
}

// text・select・date・link は文字列、multiSelect は文字列の配列、person は Person の配列、空は null
export interface Person {
  id: string;
  name: string;
}
export type CellValue = string | string[] | Person[] | null;

export interface Cell {
  value: CellValue;
  version: number;
}

export interface Row {
  id: string;
  order: string;
  cells: Record<string, Cell>;
}

export type FilterOp = "equals" | "contains" | "isEmpty" | "isNotEmpty" | "before" | "after";

export interface Filter {
  columnId: string;
  op: FilterOp;
  value: string;
}

export interface Sort {
  columnId: string;
  descending: boolean;
}

export type ViewLayout = "grid" | "calendar";

export interface View {
  id: string;
  name: string;
  layout: ViewLayout;
  filters: Filter[];
  sorts: Sort[];
  visibleColumnIds: string[];
  dateColumnId: string;
  order: string;
}

export interface TableSnapshot {
  table: Table;
  rows: Row[];
  views: View[];
}

export interface CellChange {
  rowId: string;
  columnId: string;
  value: CellValue;
  baseVersion: number;
}

export type CellResult =
  | { rowId: string; columnId: string; status: "ok"; cell: Cell }
  | { rowId: string; columnId: string; status: "conflict"; cell: Cell }
  | { rowId: string; columnId: string; status: "invalid"; message: string };

// columns は、セルの変更で選択肢が増えたときの列
export interface PatchCellsResponse {
  results: CellResult[];
  columns: Column[];
}

export type TrashKind = "page" | "table";

export interface TrashItem {
  kind: TrashKind;
  id: string;
  name: string;
  deletedAt: string;
  deletedBy: Member;
  purgeAt: string;
}

export type ApiErrorCode =
  | "unauthenticated"
  | "not_member"
  | "forbidden"
  | "not_found"
  | "conflict"
  | "invalid_value"
  | "row_limit"
  | "too_large"
  | "in_trash"
  | "bad_request"
  | "internal";

export interface ApiErrorBody {
  code: ApiErrorCode;
  message: string;
  latest?: Page; // conflict（ページ）のときの最新の内容
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly body: ApiErrorBody,
  ) {
    super(body.message);
    this.name = "ApiError";
  }
}
