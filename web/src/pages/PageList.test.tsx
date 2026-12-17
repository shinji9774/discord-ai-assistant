import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import type { Page } from "../api/types";
import { AuthGate } from "../auth/AuthGate";
import { renderWithProviders } from "../test/renderWithProviders";
import { PageList } from "./PageList";

const FILTER_LABEL = "タイトルで絞り込む";
const DELETE_BUTTON = "削除";
const DELETE_EXECUTE_BUTTON = "削除する";
const NEW_PAGE_BUTTON = "新しいページ";
const DRAG_HANDLE = "並べ替え";
const VIEWER = { userId: "u2", name: "閲覧者", isStaff: false };

function page(id: string, title: string, order: string): Page {
  return { id, title, order, content: [], version: 1, inTrash: false };
}

const SEED_PAGES = [page("p1", "議事録", "a0"), page("p2", "アイデア", "a1"), page("p3", "議事録の下書き", "a2")];

function renderList(options: Parameters<typeof createMemoryWorkspaceApi>[0]): void {
  renderWithProviders(
    <AuthGate>
      <PageList />
    </AuthGate>,
    { api: createMemoryWorkspaceApi(options) },
  );
}

function shownTitles(): string[] {
  return within(screen.getByRole("list"))
    .getAllByRole("link")
    .map((link) => link.textContent ?? "");
}

describe("PageList", () => {
  it("PageList は絞り込みの文字を含むタイトルだけを出す", async () => {
    // 条件: 3 件のページがあり、絞り込みに「議事録」を入力する
    // 内容: タイトルに「議事録」を含む 2 件だけが order の順に出る
    renderList({ pages: SEED_PAGES });
    await screen.findByRole("list");

    await userEvent.type(screen.getByLabelText(FILTER_LABEL), "議事録");

    expect(shownTitles()).toEqual(["議事録", "議事録の下書き"]);
  });

  it("PageList はスタッフでない人に新規作成・削除・ドラッグの操作を出さない", async () => {
    // 条件: isStaff=false の利用者がページ一覧を開く
    // 内容: 「新しいページ」「削除」「並べ替え」のボタンが出ない
    renderList({ pages: SEED_PAGES, me: VIEWER });

    await screen.findByRole("list");

    const names = [NEW_PAGE_BUTTON, DELETE_BUTTON, DRAG_HANDLE];
    expect(names.filter((name) => screen.queryAllByRole("button", { name }).length > 0)).toEqual([]);
  });

  it("PageList で削除を確定するとページが一覧から消える", async () => {
    // 条件: スタッフが「アイデア」の削除を押して確認を開き、削除するを押す
    // 内容: 「アイデア」が一覧から消え、残りが order の順に出る
    renderList({ pages: SEED_PAGES });
    const item = (await screen.findByText("アイデア")).closest("li");
    if (item === null) {
      throw new Error("行が見つかりません");
    }
    await userEvent.click(within(item).getByRole("button", { name: DELETE_BUTTON }));

    await userEvent.click(within(item).getByRole("button", { name: DELETE_EXECUTE_BUTTON }));
    await waitFor(() => expect(screen.queryByText("アイデア")).toBeNull());

    expect(shownTitles()).toEqual(["議事録", "議事録の下書き"]);
  });
});
