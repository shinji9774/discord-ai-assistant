import { act, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Route, Routes } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import { ApiError } from "../api/types";
import type { Page } from "../api/types";
import type { WorkspaceApi } from "../api/workspaceApi";
import { AuthGate } from "../auth/AuthGate";
import { AUTOSAVE_DELAY_MS, MAX_PAGE_CONTENT_BYTES, PAGE_CONTENT_WARN_RATIO } from "../limits";
import { renderWithProviders } from "../test/renderWithProviders";
import { PageEditor } from "./PageEditor";

const PAGE_ID = "p1";
const STATUS_FORBIDDEN = 403;
const TITLE_LABEL = "タイトル";
const NEAR_LIMIT_TEXT = "残りわずかです";
const FORBIDDEN_TEXT = "操作する権限がありません。閲覧のみ可能です";
const SAVED_TEXT = "保存済み";
const IN_TRASH_TEXT = "ゴミ箱にあります";
const VIEWER = { userId: "u2", name: "閲覧者", isStaff: false };
const COPY_BODY_BUTTON = "本文をコピー";
const PARAGRAPH_ID = "b1";

function paragraph(text: string): unknown {
  return {
    id: PARAGRAPH_ID,
    type: "paragraph",
    props: { textColor: "default", backgroundColor: "default", textAlignment: "left" },
    content: [{ type: "text", text, styles: {} }],
    children: [],
  };
}

function seedPage(content: unknown): Page {
  return { id: PAGE_ID, title: "議事録", order: "a0", content, version: 1, inTrash: false };
}

function renderEditor(api: WorkspaceApi): void {
  renderWithProviders(
    <AuthGate>
      <Routes>
        <Route path="/pages/:id" element={<PageEditor />} />
      </Routes>
    </AuthGate>,
    { api, initialPath: `/pages/${PAGE_ID}` },
  );
}

describe("PageEditor", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("PageEditor は forbidden のとき閲覧専用に切り替え、本文のコピーを出す", async () => {
    // 条件: 保存が 403 forbidden で失敗する（編集の途中でスタッフロールを外された）。タイトルを編集して保存を試みる
    // 内容: 「操作する権限がありません。閲覧のみ可能です」と本文のコピーのボタンが出て、タイトルが編集できなくなり、コピーを押すと本文が Markdown でクリップボードに入る
    const base = createMemoryWorkspaceApi({ pages: [seedPage([paragraph("本文です")])] });
    const api: WorkspaceApi = {
      ...base,
      savePage: async () => {
        throw new ApiError(STATUS_FORBIDDEN, { code: "forbidden", message: "権限なし" });
      },
    };
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    renderEditor(api);
    await user.type(await screen.findByLabelText(TITLE_LABEL), "追記");
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));

    await user.click(await screen.findByRole("button", { name: COPY_BODY_BUTTON }));

    const title = screen.getByLabelText(TITLE_LABEL);
    expect({
      notice: screen.getByText(FORBIDDEN_TEXT).textContent,
      titleReadOnly: title instanceof HTMLInputElement && title.readOnly,
      clipboard: await navigator.clipboard.readText(),
    }).toEqual({ notice: FORBIDDEN_TEXT, titleReadOnly: true, clipboard: "本文です\n" });
  });

  it("PageEditor は本文が上限の 8 割を超えると残りわずかを出す", async () => {
    // 条件: 本文の JSON が MAX_PAGE_CONTENT_BYTES * PAGE_CONTENT_WARN_RATIO を超えるページを開く
    // 内容: 「残りわずかです」を出す
    const filler = "a".repeat(MAX_PAGE_CONTENT_BYTES * PAGE_CONTENT_WARN_RATIO);
    renderEditor(createMemoryWorkspaceApi({ pages: [seedPage([paragraph(filler)])] }));

    const notice = await screen.findByText(NEAR_LIMIT_TEXT);

    expect(notice.textContent).toBe(NEAR_LIMIT_TEXT);
  });

  it("PageEditor はスタッフでない人には閲覧専用で出す", async () => {
    // 条件: isStaff=false の利用者がページを開く
    // 内容: タイトルが読み取り専用で、保存せずに「保存済み」のまま
    renderEditor(createMemoryWorkspaceApi({ pages: [seedPage([paragraph("本文です")])], me: VIEWER }));

    const title = await screen.findByLabelText(TITLE_LABEL);

    expect({ readOnly: title instanceof HTMLInputElement && title.readOnly, status: screen.getByText(SAVED_TEXT).textContent }).toEqual({
      readOnly: true,
      status: SAVED_TEXT,
    });
  });

  it("PageEditor はゴミ箱のページを閲覧専用にして「ゴミ箱にあります」を出す", async () => {
    // 条件: スタッフがゴミ箱にあるページを開く
    // 内容: 「ゴミ箱にあります」を出し、タイトルが読み取り専用になる
    renderEditor(createMemoryWorkspaceApi({ pages: [{ ...seedPage([]), inTrash: true }] }));

    const notice = await screen.findByText(IN_TRASH_TEXT);

    const title = screen.getByLabelText(TITLE_LABEL);
    expect({ notice: notice.textContent, readOnly: title instanceof HTMLInputElement && title.readOnly }).toEqual({
      notice: IN_TRASH_TEXT,
      readOnly: true,
    });
  });
});
