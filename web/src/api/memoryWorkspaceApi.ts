import { MAX_PAGE_CONTENT_BYTES, MAX_ROWS, MEMBER_SEARCH_LIMIT } from "../limits";
import type { WorkspaceApi } from "./workspaceApi";
import { ApiError } from "./types";
import type {
  ApiErrorBody,
  Cell,
  CellResult,
  Column,
  Me,
  Member,
  Page,
  Row,
  Table,
  TableSnapshot,
  TrashItem,
} from "./types";

// 画面のテスト用の WorkspaceApi。Go の MemoryStore のうち、画面の挙動に効く規則だけを持つ。
// version の衝突（409 conflict）、行の上限（409 row_limit）、ゴミ箱への書き込み（409 in_trash）、
// ページ本文の上限（413 too_large）。

const STATUS_NOT_FOUND = 404;
const STATUS_CONFLICT = 409;
const STATUS_TOO_LARGE = 413;

const MESSAGE_NOT_FOUND = "見つかりません。";
const MESSAGE_CONFLICT = "他の人の変更と衝突しました。";
const MESSAGE_ROW_LIMIT = "行数の上限に達しています。";
const MESSAGE_IN_TRASH = "ゴミ箱にあるため変更できません。";
const MESSAGE_TOO_LARGE = "ページが大きすぎます。";
const MESSAGE_CELL_NOT_FOUND = "行または列が見つかりません。";

const TRASH_RETENTION_MS = 30 * 24 * 60 * 60 * 1000;
const INITIAL_VERSION = 1;
const MISSING_CELL_VERSION = 0;

const DEFAULT_ME: Me = { userId: "user-1", name: "テスト利用者", isStaff: true };

export type MeFailure = "unauthenticated" | "not_member";

const MESSAGE_UNAUTHENTICATED = "ログインしていません";
const MESSAGE_NOT_MEMBER = "このサーバの参加者だけが使えます";
const STATUS_UNAUTHORIZED = 401;
const STATUS_FORBIDDEN = 403;
const STATUS_INTERNAL = 500;
const MESSAGE_INTERNAL = "内部エラー";

export interface MemorySeed {
  me?: Me;
  logoutFailure?: boolean; // true にすると logout() が失敗する
  meFailure?: MeFailure; // 指定すると me() がこの理由で失敗する
  pages?: Page[];
  tables?: TableSnapshot[];
  members?: Member[];
}

// Go と同じコードポイント順。localeCompare は大文字と小文字の順が Go と食い違う。
function compareOrder(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

// Go の blocknote.EmbeddedTableIDs（internal/workspace/blocknote/convert.go）と同じ規則。
// type が "tableView" のブロックの props.tableId（空でない文字列）を文書順・重複なしで取り出し、children の中も辿る。
const BLOCK_TYPE_TABLE_VIEW = "tableView";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function collectTableIds(blocks: unknown, ids: Set<string>): void {
  if (!Array.isArray(blocks)) {
    return;
  }
  for (const block of blocks) {
    if (!isRecord(block)) {
      continue;
    }
    const tableId = isRecord(block.props) ? block.props.tableId : undefined;
    if (block.type === BLOCK_TYPE_TABLE_VIEW && typeof tableId === "string" && tableId !== "") {
      ids.add(tableId);
    }
    collectTableIds(block.children, ids);
  }
}

function embeddedTableIds(content: unknown): Set<string> {
  const ids = new Set<string>();
  collectTableIds(content, ids);
  return ids;
}

// Go の len(in.Content)（本文の JSON の UTF-8 バイト数）に合わせる。
function contentBytes(content: unknown): number {
  return new TextEncoder().encode(JSON.stringify(content)).length;
}

function fail(status: number, body: ApiErrorBody): never {
  throw new ApiError(status, body);
}

function failMe(failure: MeFailure): never {
  if (failure === "unauthenticated") {
    return fail(STATUS_UNAUTHORIZED, { code: "unauthenticated", message: MESSAGE_UNAUTHENTICATED });
  }
  return fail(STATUS_FORBIDDEN, { code: "not_member", message: MESSAGE_NOT_MEMBER });
}

function notFound(): never {
  return fail(STATUS_NOT_FOUND, { code: "not_found", message: MESSAGE_NOT_FOUND });
}

function inTrash(): never {
  return fail(STATUS_CONFLICT, { code: "in_trash", message: MESSAGE_IN_TRASH });
}

export function createMemoryWorkspaceApi(seed: MemorySeed = {}): WorkspaceApi {
  const me = seed.me ?? DEFAULT_ME;
  const members = structuredClone(seed.members ?? []);
  const pages = new Map((structuredClone(seed.pages ?? [])).map((p) => [p.id, p]));
  const tables = new Map((structuredClone(seed.tables ?? [])).map((t) => [t.table.id, t]));
  const trashedAt = new Map<string, Date>();
  let nextNumber = 1;

  const newId = (prefix: string): string => `${prefix}-new-${nextNumber++}`;
  const newOrder = (): string => `n${String(nextNumber++).padStart(6, "0")}`;

  const findPage = (id: string): Page => pages.get(id) ?? notFound();
  const findTable = (id: string): TableSnapshot => tables.get(id) ?? notFound();
  const writableTable = (id: string): TableSnapshot => {
    const snapshot = findTable(id);
    return snapshot.table.inTrash ? inTrash() : snapshot;
  };
  const bumpTable = (table: Table): Table => {
    table.version += 1;
    return structuredClone(table);
  };

  const trashItems = (): TrashItem[] => {
    const deletedBy: Member = { id: me.userId, name: me.name };
    const toItem = (kind: TrashItem["kind"], id: string, name: string): TrashItem => {
      const deletedAt = trashedAt.get(id) ?? new Date(0);
      return {
        kind,
        id,
        name,
        deletedAt: deletedAt.toISOString(),
        deletedBy,
        purgeAt: new Date(deletedAt.getTime() + TRASH_RETENTION_MS).toISOString(),
      };
    };
    const pageItems = [...pages.values()].filter((p) => p.inTrash).map((p) => toItem("page", p.id, p.title));
    const tableItems = [...tables.values()]
      .filter((t) => t.table.inTrash)
      .map((t) => toItem("table", t.table.id, t.table.name));
    return [...pageItems, ...tableItems];
  };

  return {
    me: async () => {
      if (seed.meFailure) {
        failMe(seed.meFailure);
      }
      return { ...me };
    },
    logout: async () => {
      if (seed.logoutFailure) {
        fail(STATUS_INTERNAL, { code: "internal", message: MESSAGE_INTERNAL });
      }
    },
    searchMembers: async (q) => structuredClone(members.filter((m) => m.name.includes(q)).slice(0, MEMBER_SEARCH_LIMIT)),

    listPages: async () =>
      [...pages.values()]
        .filter((p) => !p.inTrash)
        .sort((a, b) => compareOrder(a.order, b.order))
        .map(({ id, title, order }) => ({ id, title, order })),
    createPage: async (input) => {
      const page: Page = {
        id: newId("page"),
        title: input.title ?? "",
        order: input.order ?? newOrder(),
        content: [],
        version: INITIAL_VERSION,
        inTrash: false,
      };
      pages.set(page.id, page);
      return structuredClone(page);
    },
    getPage: async (id) => structuredClone(findPage(id)),
    savePage: async (id, input) => {
      if (contentBytes(input.content) > MAX_PAGE_CONTENT_BYTES) {
        return fail(STATUS_TOO_LARGE, { code: "too_large", message: MESSAGE_TOO_LARGE });
      }
      const page = findPage(id);
      if (page.inTrash) {
        return inTrash();
      }
      if (input.baseVersion !== page.version) {
        return fail(STATUS_CONFLICT, { code: "conflict", message: MESSAGE_CONFLICT, latest: structuredClone(page) });
      }
      page.title = input.title;
      page.content = structuredClone(input.content);
      page.version += 1;
      return structuredClone(page);
    },
    reorderPage: async (id, order) => {
      findPage(id).order = order;
    },
    trashPage: async (id) => {
      findPage(id).inTrash = true;
      trashedAt.set(id, new Date());
    },

    listTables: async () => [...tables.values()].filter((t) => !t.table.inTrash).map((t) => ({ id: t.table.id, name: t.table.name })),
    createTable: async (name) => {
      const table: Table = { id: newId("table"), name, columns: [], rowCount: 0, version: INITIAL_VERSION, inTrash: false };
      tables.set(table.id, { table, rows: [], views: [] });
      return structuredClone(table);
    },
    getTable: async (id) => structuredClone(findTable(id)),
    renameTable: async (id, name) => {
      const { table } = writableTable(id);
      table.name = name;
      return bumpTable(table);
    },
    placements: async (id) =>
      [...pages.values()]
        .filter((p) => !p.inTrash && embeddedTableIds(p.content).has(id))
        .map(({ id: pageId, title, order }) => ({ id: pageId, title, order })),
    trashTable: async (id) => {
      findTable(id).table.inTrash = true;
      trashedAt.set(id, new Date());
    },

    addColumn: async (tableId, input) => {
      const { table, views } = writableTable(tableId);
      const added: Column = { id: newId("col"), name: input.name, type: input.type, options: [] };
      table.columns.push(added);
      // Go の Service.ChangeColumns と同じく、表示する列を明示しているビューの末尾に足す（空のビューは全列を表示するので変えない）
      for (const view of views) {
        if (view.visibleColumnIds.length > 0) view.visibleColumnIds.push(added.id);
      }
      return bumpTable(table);
    },
    updateColumn: async (tableId, colId, input) => {
      const { table } = writableTable(tableId);
      const column = table.columns.find((c) => c.id === colId) ?? notFound();
      column.name = input.name ?? column.name;
      column.type = input.type ?? column.type;
      return bumpTable(table);
    },
    deleteColumn: async (tableId, colId) => {
      const snapshot = writableTable(tableId);
      if (!snapshot.table.columns.some((c) => c.id === colId)) {
        return notFound();
      }
      snapshot.table.columns = snapshot.table.columns.filter((c) => c.id !== colId);
      snapshot.rows.forEach((row) => delete row.cells[colId]);
      bumpTable(snapshot.table);
    },
    reorderColumns: async (tableId, columnIds) => {
      const { table } = writableTable(tableId);
      table.columns = columnIds.map((id) => table.columns.find((c) => c.id === id) ?? notFound());
      return bumpTable(table);
    },

    addRow: async (tableId, input) => {
      const snapshot = writableTable(tableId);
      if (snapshot.rows.length >= MAX_ROWS) {
        return fail(STATUS_CONFLICT, { code: "row_limit", message: MESSAGE_ROW_LIMIT });
      }
      const cells: Row["cells"] = {};
      for (const [columnId, value] of Object.entries(input.cells)) {
        cells[columnId] = { value: structuredClone(value), version: INITIAL_VERSION };
      }
      const row: Row = { id: input.id ?? newId("row"), order: input.order ?? newOrder(), cells };
      snapshot.rows.push(row);
      snapshot.table.rowCount = snapshot.rows.length;
      return structuredClone(row);
    },
    deleteRow: async (tableId, rowId) => {
      const snapshot = writableTable(tableId);
      const row = snapshot.rows.find((r) => r.id === rowId) ?? notFound();
      snapshot.rows = snapshot.rows.filter((r) => r.id !== rowId);
      snapshot.table.rowCount = snapshot.rows.length;
      return structuredClone(row);
    },
    patchCells: async (tableId, changes) => {
      const snapshot = writableTable(tableId);
      const results = changes.map((change): CellResult => {
        const { rowId, columnId } = change;
        const row = snapshot.rows.find((r) => r.id === rowId);
        if (!row || !snapshot.table.columns.some((c) => c.id === columnId)) {
          return { rowId, columnId, status: "invalid", message: MESSAGE_CELL_NOT_FOUND };
        }
        const current: Cell = row.cells[columnId] ?? { value: null, version: MISSING_CELL_VERSION };
        if (change.baseVersion !== current.version) {
          return { rowId, columnId, status: "conflict", cell: structuredClone(current) };
        }
        const updated: Cell = { value: structuredClone(change.value), version: current.version + 1 };
        row.cells[columnId] = updated;
        return { rowId, columnId, status: "ok", cell: structuredClone(updated) };
      });
      return { results, columns: structuredClone(snapshot.table.columns) };
    },

    createView: async (tableId, view) => {
      const snapshot = writableTable(tableId);
      const created = { ...structuredClone(view), id: newId("view") };
      snapshot.views.push(created);
      return structuredClone(created);
    },
    updateView: async (tableId, view) => {
      const snapshot = writableTable(tableId);
      const index = snapshot.views.findIndex((v) => v.id === view.id);
      if (index < 0) {
        return notFound();
      }
      snapshot.views[index] = structuredClone(view);
      return structuredClone(view);
    },
    deleteView: async (tableId, viewId) => {
      const snapshot = writableTable(tableId);
      if (!snapshot.views.some((v) => v.id === viewId)) {
        return notFound();
      }
      snapshot.views = snapshot.views.filter((v) => v.id !== viewId);
    },

    listTrash: async () => trashItems(),
    restorePage: async (id) => {
      findPage(id).inTrash = false;
      trashedAt.delete(id);
    },
    restoreTable: async (id) => {
      findTable(id).table.inTrash = false;
      trashedAt.delete(id);
    },
  };
}
