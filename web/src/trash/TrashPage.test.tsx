import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import type { Page } from "../api/types";
import { AuthGate } from "../auth/AuthGate";
import { PageList } from "../pages/PageList";
import { renderWithProviders } from "../test/renderWithProviders";
import { TrashPage } from "./TrashPage";

const TRASH_LIST = "ゴミ箱";
const RESTORE_BUTTON = "戻す";
const TRASH_EMPTY = "ゴミ箱は空です";
const PAGE_TITLE = "議事録";
const VIEWER = { userId: "u2", name: "閲覧者", isStaff: false };

const TRASHED_PAGE: Page = { id: "p1", title: PAGE_TITLE, order: "a0", content: [], version: 1, inTrash: true };

function trashedNames(): string[] {
  const list = screen.queryByRole("list", { name: TRASH_LIST });
  return list === null ? [] : within(list).queryAllByRole("listitem").map((item) => item.textContent ?? "");
}

describe("TrashPage", () => {
  it("TrashPage で戻すと一覧から消え、ページ一覧に戻る", async () => {
    // 条件: ゴミ箱にページ「議事録」があり、ゴミ箱とページ一覧を同じ画面に出す。スタッフが戻すを押す
    // 内容: ゴミ箱は空になり、ページ一覧に「議事録」が出る
    const api = createMemoryWorkspaceApi({ pages: [TRASHED_PAGE] });
    renderWithProviders(
      <AuthGate>
        <TrashPage />
        <PageList />
      </AuthGate>,
      { api },
    );
    await userEvent.click(await screen.findByRole("button", { name: RESTORE_BUTTON }));

    const link = await screen.findByRole("link", { name: PAGE_TITLE });

    expect({ trash: trashedNames(), emptyShown: screen.queryByText(TRASH_EMPTY) !== null, pageLink: link.textContent }).toEqual({
      trash: [],
      emptyShown: true,
      pageLink: PAGE_TITLE,
    });
  });

  it("TrashPage はスタッフでない人に戻すボタンを出さない", async () => {
    // 条件: ゴミ箱にページがあり、isStaff=false の利用者がゴミ箱を開く
    // 内容: 一覧は見えるが、戻すボタンは出ない
    const api = createMemoryWorkspaceApi({ pages: [TRASHED_PAGE], me: VIEWER });
    renderWithProviders(
      <AuthGate>
        <TrashPage />
      </AuthGate>,
      { api },
    );

    await screen.findByRole("list", { name: TRASH_LIST });

    expect({ restoreButtons: screen.queryAllByRole("button", { name: RESTORE_BUTTON }).length, itemCount: trashedNames().length }).toEqual({
      restoreButtons: 0,
      itemCount: 1,
    });
  });
});
