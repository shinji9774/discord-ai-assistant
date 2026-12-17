import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import type { Page, TableSnapshot } from "../api/types";
import { AuthGate } from "../auth/AuthGate";
import { renderWithProviders } from "../test/renderWithProviders";
import { TablesPage } from "./TablesPage";

const DELETE_BUTTON = "削除";
const CONFIRM_DIALOG = "この表をゴミ箱に移しますか";
const BLOCK_TYPE_TABLE_VIEW = "tableView";
const PLACEMENTS_TWO = "2 件のページに配置されています";
const TABLE_ID = "t1";
const TABLE_NAME = "顧客";

const TABLE: TableSnapshot = {
  table: { id: TABLE_ID, name: TABLE_NAME, columns: [], rowCount: 0, version: 1, inTrash: false },
  rows: [],
  views: [],
};

function pageEmbedding(id: string, title: string, order: string, tableId: string): Page {
  const content = [{ type: BLOCK_TYPE_TABLE_VIEW, props: { tableId } }];
  return { id, title, order, content, version: 1, inTrash: false };
}

describe("TablesPage", () => {
  it("TablesPage の削除の確認は配置しているページの数を出す", async () => {
    // 条件: 表「顧客」を 2 ページが埋め込んでおり、別の表を埋め込むページもある。スタッフが削除を押す
    // 内容: 確認に、2 件という数と、その 2 ページの名前だけが出る
    const pages = [
      pageEmbedding("p1", "議事録", "a0", TABLE_ID),
      pageEmbedding("p2", "営業メモ", "a1", TABLE_ID),
      pageEmbedding("p3", "無関係", "a2", "other"),
    ];
    const api = createMemoryWorkspaceApi({ tables: [TABLE], pages });
    renderWithProviders(
      <AuthGate>
        <TablesPage />
      </AuthGate>,
      { api },
    );
    await userEvent.click(await screen.findByRole("button", { name: DELETE_BUTTON }));

    const dialog = await screen.findByRole("alertdialog", { name: CONFIRM_DIALOG });

    expect({
      count: within(dialog).getByText(PLACEMENTS_TWO).textContent,
      pages: within(dialog)
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    }).toEqual({ count: PLACEMENTS_TWO, pages: ["議事録", "営業メモ"] });
  });
});
