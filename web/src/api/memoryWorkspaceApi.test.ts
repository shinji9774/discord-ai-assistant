import { generateKeyBetween } from "fractional-indexing";
import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "./memoryWorkspaceApi";
import { ApiError } from "./types";
import type { Column, Page, Row, TableSnapshot, View } from "./types";
import { MAX_PAGE_CONTENT_BYTES, MAX_ROWS } from "../limits";

const STATUS_CONFLICT = 409;
const STATUS_TOO_LARGE = 413;
const PAGE_ID = "page-1";
const TABLE_ID = "table-1";
const COLUMN_ID = "col-1";
const ROW_ID = "row-1";
const CURRENT_VERSION = 3;
const STALE_VERSION = CURRENT_VERSION - 1;
const EMPTY_CONTENT: unknown[] = [];
const JSON_QUOTE_BYTES = 2; // 文字列の本文は JSON にすると前後の " が付く
const UTF8_BYTES_OF_HIRAGANA = 3;
const MULTIBYTE_CHARS = 1000;

function buildPage(overrides: Partial<Page> = {}): Page {
  return {
    id: PAGE_ID,
    title: "議事録",
    order: "a0",
    content: EMPTY_CONTENT,
    version: CURRENT_VERSION,
    inTrash: false,
    ...overrides,
  };
}

const VIEW_TEMPLATE: View = {
  id: "",
  name: "ビュー",
  layout: "grid",
  filters: [],
  sorts: [],
  visibleColumnIds: [],
  dateColumnId: "",
  order: "a0",
};

const textColumn: Column = { id: COLUMN_ID, name: "名前", type: "text", options: [] };

function buildRow(id: string, order: string): Row {
  return { id, order, cells: { [COLUMN_ID]: { value: "x", version: CURRENT_VERSION } } };
}

function buildSnapshot(rows: Row[], inTrash = false): TableSnapshot {
  return {
    table: { id: TABLE_ID, name: "表", columns: [textColumn], rowCount: rows.length, version: 1, inTrash },
    rows,
    views: [],
  };
}

// 期待値の生成規則: 0 から MAX_ROWS-1 までの連番を行 ID・並び順にする
function buildRows(count: number): Row[] {
  return Array.from({ length: count }, (_, i) => buildRow(`row-${i}`, `a${i}`));
}

async function errorOf(promise: Promise<unknown>): Promise<unknown> {
  return promise.catch((e: unknown) => e);
}

describe("memoryWorkspaceApi", () => {
  // 条件: 保存済みの version が 3 のページに、古い baseVersion（2）で savePage する
  // 内容: 409 conflict で拒み、latest に最新のページを入れる
  it("savePage_古いbaseVersion_409conflictとlatestで拒む", async () => {
    const page = buildPage();
    const api = createMemoryWorkspaceApi({ pages: [page] });

    const error = await errorOf(api.savePage(PAGE_ID, { title: "更新", content: EMPTY_CONTENT, baseVersion: STALE_VERSION }));

    expect(error).toEqual(
      new ApiError(STATUS_CONFLICT, { code: "conflict", message: "他の人の変更と衝突しました。", latest: page }),
    );
    expect((error as ApiError).status).toBe(STATUS_CONFLICT);
    expect((error as ApiError).body).toEqual({ code: "conflict", message: "他の人の変更と衝突しました。", latest: page });
  });

  // 条件: 保存済みの version と同じ baseVersion で savePage する
  // 内容: 本文を更新し、version を 1 上げたページを返す
  it("savePage_一致するbaseVersion_versionを1上げて保存する", async () => {
    const api = createMemoryWorkspaceApi({ pages: [buildPage()] });

    const saved = await api.savePage(PAGE_ID, { title: "更新", content: EMPTY_CONTENT, baseVersion: CURRENT_VERSION });

    expect(saved).toEqual(buildPage({ title: "更新", version: CURRENT_VERSION + 1 }));
  });

  // 条件: 本文の JSON が MAX_PAGE_CONTENT_BYTES（UTF-8 のバイト数）ちょうどのとき、1 バイト超えたとき
  // 内容: ちょうどは保存でき、超えると 413 too_large で拒む（Go の len(in.Content) > MaxPageContentBytes に合わせる）
  it("savePage_本文が上限を1バイト超える_413too_largeで拒む", async () => {
    const api = createMemoryWorkspaceApi({ pages: [buildPage()] });
    const multibyte = "あ".repeat(MULTIBYTE_CHARS);
    const asciiCount = MAX_PAGE_CONTENT_BYTES - JSON_QUOTE_BYTES - MULTIBYTE_CHARS * UTF8_BYTES_OF_HIRAGANA;
    const padded = multibyte + "a".repeat(asciiCount);
    const saved = await api.savePage(PAGE_ID, { title: "更新", content: padded, baseVersion: CURRENT_VERSION });

    const error = await errorOf(api.savePage(PAGE_ID, { title: "更新", content: padded + "a", baseVersion: saved.version }));

    expect(saved.version).toBe(CURRENT_VERSION + 1);
    expect(error).toEqual(new ApiError(STATUS_TOO_LARGE, { code: "too_large", message: "ページが大きすぎます。" }));
  });

  // 条件: 本文の入れ子の children の中に tableView があるページと、tableView の props.tableId が空のページ
  // 内容: placements は入れ子の中の tableView を持つページだけを返す（Go の EmbeddedTableIDs と同じ規則）
  it("placements_入れ子のchildrenにtableViewがある_そのページだけを返す", async () => {
    const nested = [{ type: "bulletListItem", children: [{ type: "tableView", props: { tableId: TABLE_ID }, children: [] }] }];
    const emptyId = [{ type: "tableView", props: { tableId: "" }, children: [] }];
    const api = createMemoryWorkspaceApi({
      pages: [buildPage({ id: "p-nested", content: nested }), buildPage({ id: "p-other", order: "a1", content: emptyId })],
    });

    const placed = await api.placements(TABLE_ID);

    expect(placed).toEqual([{ id: "p-nested", title: "議事録", order: "a0" }]);
  });

  // 条件: ゴミ箱へ移したページに savePage する
  // 内容: 409 in_trash で拒む
  it("savePage_ゴミ箱のページ_409in_trashで拒む", async () => {
    const api = createMemoryWorkspaceApi({ pages: [buildPage()] });
    await api.trashPage(PAGE_ID);

    const error = await errorOf(api.savePage(PAGE_ID, { title: "更新", content: EMPTY_CONTENT, baseVersion: CURRENT_VERSION }));

    expect((error as ApiError).status).toBe(STATUS_CONFLICT);
    expect((error as ApiError).body).toEqual({ code: "in_trash", message: "ゴミ箱にあるため変更できません。" });
  });

  // 条件: 行が上限（MAX_ROWS）に達した表に addRow する
  // 内容: 409 row_limit で拒む
  it("addRow_行が上限_409row_limitで拒む", async () => {
    const api = createMemoryWorkspaceApi({ tables: [buildSnapshot(buildRows(MAX_ROWS))] });

    const error = await errorOf(api.addRow(TABLE_ID, { cells: {} }));

    expect((error as ApiError).status).toBe(STATUS_CONFLICT);
    expect((error as ApiError).body).toEqual({ code: "row_limit", message: "行数の上限に達しています。" });
  });

  // 条件: 行が上限未満の表に addRow し、続けて getTable する
  // 内容: 行が増え、rowCount も増える
  it("addRow_上限未満_行を追加してrowCountを増やす", async () => {
    const api = createMemoryWorkspaceApi({ tables: [buildSnapshot([buildRow(ROW_ID, "a0")])] });

    const row = await api.addRow(TABLE_ID, { id: "row-2", order: "a1", cells: { [COLUMN_ID]: "y" } });
    const snapshot = await api.getTable(TABLE_ID);

    expect(snapshot.rows).toEqual([buildRow(ROW_ID, "a0"), row]);
    expect(snapshot.table.rowCount).toBe(2);
  });

  // 条件: ゴミ箱へ移した表に addRow する
  // 内容: 409 in_trash で拒む
  it("addRow_ゴミ箱の表_409in_trashで拒む", async () => {
    const api = createMemoryWorkspaceApi({ tables: [buildSnapshot([], true)] });

    const error = await errorOf(api.addRow(TABLE_ID, { cells: {} }));

    expect((error as ApiError).status).toBe(STATUS_CONFLICT);
    expect((error as ApiError).body).toEqual({ code: "in_trash", message: "ゴミ箱にあるため変更できません。" });
  });

  // 条件: セルの version が 3 のところへ、古い baseVersion（2）の変更と、一致する baseVersion（3）の変更を同時に送る
  // 内容: 古いほうだけ conflict（最新のセル）になり、一致したほうは ok で保存される（セルごとの結果）
  it("patchCells_一部のセルが古い_セルごとに結果を返す", async () => {
    const rows = [buildRow("row-a", "a0"), buildRow("row-b", "a1")];
    const api = createMemoryWorkspaceApi({ tables: [buildSnapshot(rows)] });

    const response = await api.patchCells(TABLE_ID, [
      { rowId: "row-a", columnId: COLUMN_ID, value: "新", baseVersion: STALE_VERSION },
      { rowId: "row-b", columnId: COLUMN_ID, value: "新", baseVersion: CURRENT_VERSION },
    ]);

    expect(response).toEqual({
      results: [
        { rowId: "row-a", columnId: COLUMN_ID, status: "conflict", cell: { value: "x", version: CURRENT_VERSION } },
        { rowId: "row-b", columnId: COLUMN_ID, status: "ok", cell: { value: "新", version: CURRENT_VERSION + 1 } },
      ],
      columns: [textColumn],
    });
  });
});

describe("createMemoryWorkspaceApi の me", () => {
  it("me_未ログインを指定した_401のApiErrorを投げる", async () => {
    // 条件: seed.meFailure に "unauthenticated" を指定する
    // 内容: me() が 401 / unauthenticated の ApiError で失敗する
    const api = createMemoryWorkspaceApi({ meFailure: "unauthenticated" });

    const result = await api.me().catch((e: unknown) => e);

    expect(result).toMatchObject({ status: 401, body: { code: "unauthenticated" } });
  });

  it("me_参加者でないことを指定した_403のApiErrorを投げる", async () => {
    // 条件: seed.meFailure に "not_member" を指定する
    // 内容: me() が 403 / not_member の ApiError で失敗する
    const api = createMemoryWorkspaceApi({ meFailure: "not_member" });

    const result = await api.me().catch((e: unknown) => e);

    expect(result).toMatchObject({ status: 403, body: { code: "not_member" } });
  });
});

describe("createMemoryWorkspaceApi の logout", () => {
  it("logout_失敗を指定した_ApiErrorを投げる", async () => {
    // 条件: seed.logoutFailure を true にする
    // 内容: logout() が 500 の ApiError で失敗する
    const api = createMemoryWorkspaceApi({ logoutFailure: true });

    const result = await api.logout().catch((e: unknown) => e);

    expect(result).toMatchObject({ status: 500, body: { code: "internal" } });
  });
});

describe("createMemoryWorkspaceApi の reorderPage", () => {
  it("reorderPage_先頭の前のキーへ動かした_listPagesの先頭に来る", async () => {
    // 条件: order が a0 のページの前（大文字を含むキー）へ、別のページを動かす
    // 内容: listPages がコードポイント順（Go と同じ）で、動かしたページを先頭に返す
    const api = createMemoryWorkspaceApi({ pages: [buildPage({ id: "p1", order: "a0" }), buildPage({ id: "p2", order: "a1" })] });

    await api.reorderPage("p2", generateKeyBetween(null, "a0"));
    const ids = (await api.listPages()).map((p) => p.id);

    expect(ids).toEqual(["p2", "p1"]);
  });

  // 条件: 表示する列を明示したビューと、空のビューがある表に、列を追加する
  // 内容: 明示したビューの末尾にだけ新しい列の ID が足され、空のビューは空のまま
  it("addColumn_表示する列を明示したビューがある_そのビューの末尾にだけ列を足す", async () => {
    const explicitView: View = { ...VIEW_TEMPLATE, id: "v-explicit", visibleColumnIds: [COLUMN_ID] };
    const emptyView: View = { ...VIEW_TEMPLATE, id: "v-empty", visibleColumnIds: [] };
    const snapshot = { ...buildSnapshot([]), views: [explicitView, emptyView] };
    const api = createMemoryWorkspaceApi({ tables: [snapshot] });

    const table = await api.addColumn(TABLE_ID, { name: "日付", type: "date" });

    const addedId = table.columns[table.columns.length - 1]?.id ?? "";
    const { views } = await api.getTable(TABLE_ID);
    expect(views.map((v) => [v.id, v.visibleColumnIds])).toEqual([
      ["v-explicit", [COLUMN_ID, addedId]],
      ["v-empty", []],
    ]);
  });
});
