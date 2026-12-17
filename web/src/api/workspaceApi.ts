import { request } from "./http";
import type {
  CellChange,
  CellValue,
  ColumnType,
  Me,
  Member,
  Page,
  PageSummary,
  PatchCellsResponse,
  Row,
  Table,
  TableSnapshot,
  TableSummary,
  TrashItem,
  View,
} from "./types";

export interface WorkspaceApi {
  me(): Promise<Me>;
  logout(): Promise<void>;
  searchMembers(q: string): Promise<Member[]>;
  listPages(): Promise<PageSummary[]>;
  createPage(input: { title?: string; order?: string }): Promise<Page>;
  getPage(id: string): Promise<Page>;
  savePage(id: string, input: { title: string; content: unknown; baseVersion: number }): Promise<Page>;
  reorderPage(id: string, order: string): Promise<void>;
  trashPage(id: string): Promise<void>;
  listTables(): Promise<TableSummary[]>;
  createTable(name: string): Promise<Table>;
  getTable(id: string): Promise<TableSnapshot>;
  renameTable(id: string, name: string): Promise<Table>;
  placements(id: string): Promise<PageSummary[]>;
  trashTable(id: string): Promise<void>;
  addColumn(tableId: string, input: { name: string; type: ColumnType }): Promise<Table>;
  updateColumn(tableId: string, colId: string, input: { name?: string; type?: ColumnType }): Promise<Table>;
  deleteColumn(tableId: string, colId: string): Promise<void>;
  reorderColumns(tableId: string, columnIds: string[]): Promise<Table>;
  addRow(tableId: string, input: { id?: string; order?: string; cells: Record<string, CellValue> }): Promise<Row>;
  deleteRow(tableId: string, rowId: string): Promise<Row>;
  patchCells(tableId: string, changes: CellChange[]): Promise<PatchCellsResponse>;
  createView(tableId: string, view: Omit<View, "id">): Promise<View>;
  updateView(tableId: string, view: View): Promise<View>;
  deleteView(tableId: string, viewId: string): Promise<void>;
  listTrash(): Promise<TrashItem[]>;
  restorePage(id: string): Promise<void>;
  restoreTable(id: string): Promise<void>;
}

const API_PREFIX = "/api";

export const httpWorkspaceApi: WorkspaceApi = {
  me: () => request("GET", `${API_PREFIX}/me`),
  logout: () => request("POST", `${API_PREFIX}/auth/logout`),
  searchMembers: (q) => request("GET", `${API_PREFIX}/members?q=${encodeURIComponent(q)}`),
  listPages: () => request("GET", `${API_PREFIX}/pages`),
  createPage: (input) => request("POST", `${API_PREFIX}/pages`, input),
  getPage: (id) => request("GET", `${API_PREFIX}/pages/${id}`),
  savePage: (id, input) => request("PUT", `${API_PREFIX}/pages/${id}`, input),
  reorderPage: (id, order) => request("PATCH", `${API_PREFIX}/pages/${id}/order`, { order }),
  trashPage: (id) => request("DELETE", `${API_PREFIX}/pages/${id}`),
  listTables: () => request("GET", `${API_PREFIX}/tables`),
  createTable: (name) => request("POST", `${API_PREFIX}/tables`, { name }),
  getTable: (id) => request("GET", `${API_PREFIX}/tables/${id}`),
  renameTable: (id, name) => request("PATCH", `${API_PREFIX}/tables/${id}`, { name }),
  placements: (id) => request("GET", `${API_PREFIX}/tables/${id}/placements`),
  trashTable: (id) => request("DELETE", `${API_PREFIX}/tables/${id}`),
  addColumn: (tableId, input) => request("POST", `${API_PREFIX}/tables/${tableId}/columns`, input),
  updateColumn: (tableId, colId, input) => request("PATCH", `${API_PREFIX}/tables/${tableId}/columns/${colId}`, input),
  deleteColumn: (tableId, colId) => request("DELETE", `${API_PREFIX}/tables/${tableId}/columns/${colId}`),
  reorderColumns: (tableId, columnIds) => request("PUT", `${API_PREFIX}/tables/${tableId}/columns/order`, { columnIds }),
  addRow: (tableId, input) => request("POST", `${API_PREFIX}/tables/${tableId}/rows`, input),
  deleteRow: (tableId, rowId) => request("DELETE", `${API_PREFIX}/tables/${tableId}/rows/${rowId}`),
  patchCells: (tableId, changes) => request("PATCH", `${API_PREFIX}/tables/${tableId}/cells`, { changes }),
  createView: (tableId, view) => request("POST", `${API_PREFIX}/tables/${tableId}/views`, view),
  updateView: (tableId, view) => request("PUT", `${API_PREFIX}/tables/${tableId}/views/${view.id}`, view),
  deleteView: (tableId, viewId) => request("DELETE", `${API_PREFIX}/tables/${tableId}/views/${viewId}`),
  listTrash: () => request("GET", `${API_PREFIX}/trash`),
  restorePage: (id) => request("POST", `${API_PREFIX}/trash/pages/${id}/restore`),
  restoreTable: (id) => request("POST", `${API_PREFIX}/trash/tables/${id}/restore`),
};
