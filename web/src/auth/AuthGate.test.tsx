import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import { renderWithProviders } from "../test/renderWithProviders";
import { AuthGate } from "./AuthGate";

const CHILD_TEXT = "子の画面";
const LOGIN_BUTTON = "Discord でログイン";
const LOGIN_PATH = "/api/auth/login";
const NOT_MEMBER_TEXT = "このサーバの参加者だけが使えます";
const STATE_TEXT = "ログインをやり直してください";
const FAILED_TEXT = "ログインに失敗しました。もう一度お試しください";
const LOGOUT_FAILED_TEXT = "ログアウトに失敗しました。もう一度お試しください";
const READ_ONLY_LABEL = "閲覧のみ";

function renderGate(options: Parameters<typeof renderWithProviders>[1]): void {
  renderWithProviders(
    <AuthGate>
      <p>{CHILD_TEXT}</p>
    </AuthGate>,
    options,
  );
}

describe("AuthGate", () => {
  it("AuthGate は未ログインのときログインボタンだけを出し、子を描画しない", async () => {
    // 条件: me() が 401 になる
    // 内容: /api/auth/login へのリンクだけが出て、子は出ない
    const api = createMemoryWorkspaceApi({ meFailure: "unauthenticated" });

    renderGate({ api });
    const login = await screen.findByRole("link", { name: LOGIN_BUTTON });

    expect({ href: login.getAttribute("href"), child: screen.queryByText(CHILD_TEXT) }).toEqual({ href: LOGIN_PATH, child: null });
  });

  it("AuthGate は login_error=not_member のとき参加者でない理由を出す", async () => {
    // 条件: 未ログインで URL に login_error=not_member がある
    // 内容: 参加者だけが使える旨を出す
    const api = createMemoryWorkspaceApi({ meFailure: "unauthenticated" });

    renderGate({ api, initialPath: "/?login_error=not_member" });

    expect(await screen.findByText(NOT_MEMBER_TEXT)).toBeTruthy();
  });

  it("AuthGate は login_error=state のときやり直しを促す", async () => {
    // 条件: 未ログインで URL に login_error=state がある
    // 内容: ログインをやり直すよう促す
    const api = createMemoryWorkspaceApi({ meFailure: "unauthenticated" });

    renderGate({ api, initialPath: "/?login_error=state" });

    expect(await screen.findByText(STATE_TEXT)).toBeTruthy();
  });

  it("AuthGate は未知の login_error のとき失敗と同じ文を出す", async () => {
    // 条件: 未ログインで URL に未知の login_error がある
    // 内容: failed と同じ一般の失敗文を出す
    const api = createMemoryWorkspaceApi({ meFailure: "unauthenticated" });

    renderGate({ api, initialPath: "/?login_error=something_else" });

    expect(await screen.findByText(FAILED_TEXT)).toBeTruthy();
  });

  it("AuthGate は login_error=failed のとき失敗の文を出す", async () => {
    // 条件: 未ログインで URL に login_error=failed がある
    // 内容: 一般の失敗文を出す
    const api = createMemoryWorkspaceApi({ meFailure: "unauthenticated" });

    renderGate({ api, initialPath: "/?login_error=failed" });

    expect(await screen.findByText(FAILED_TEXT)).toBeTruthy();
  });

  it("AuthGate は 403 not_member のとき参加者でない理由を出し、子を描画しない", async () => {
    // 条件: me() が 403 not_member になる
    // 内容: 参加者だけが使える旨を出し、子は出ない
    const api = createMemoryWorkspaceApi({ meFailure: "not_member" });

    renderGate({ api });
    const message = await screen.findByText(NOT_MEMBER_TEXT);

    expect({ message: message.textContent, child: screen.queryByText(CHILD_TEXT) }).toEqual({ message: NOT_MEMBER_TEXT, child: null });
  });

  it("AuthGate はスタッフでない人に閲覧のみと表示する", async () => {
    // 条件: me() が isStaff=false の利用者を返す
    // 内容: 名前と「閲覧のみ」がヘッダに出て、子も描画される
    const api = createMemoryWorkspaceApi({ me: { userId: "u2", name: "閲覧者", isStaff: false } });

    renderGate({ api });
    await screen.findByText(CHILD_TEXT);

    expect({ name: screen.queryByText("閲覧者") !== null, readOnly: screen.queryByText(READ_ONLY_LABEL) !== null }).toEqual({
      name: true,
      readOnly: true,
    });
  });

  it("AuthGate はスタッフに閲覧のみを表示しない", async () => {
    // 条件: me() が isStaff=true の利用者を返す
    // 内容: 「閲覧のみ」は出ない
    renderGate({});
    await screen.findByText(CHILD_TEXT);

    expect(screen.queryByText(READ_ONLY_LABEL)).toBeNull();
  });

  it("AuthGate はヘッダにページ・表・ゴミ箱へのリンクを出す", async () => {
    // 条件: ログイン済み
    // 内容: ページ(/)、表(/tables)、ゴミ箱(/trash) へのリンクが出る
    renderGate({});
    await screen.findByText(CHILD_TEXT);

    const links = ["ページ", "表", "ゴミ箱"].map((name) => [name, screen.getByRole("link", { name }).getAttribute("href")]);
    expect(links).toEqual([
      ["ページ", "/"],
      ["表", "/tables"],
      ["ゴミ箱", "/trash"],
    ]);
  });

  it("AuthGate はログアウトを押すと未ログインの表示へ戻る", async () => {
    // 条件: ログイン済みでログアウトを押す
    // 内容: ログインボタンが出て、子は消える
    renderGate({});
    await screen.findByText(CHILD_TEXT);

    await userEvent.click(screen.getByRole("button", { name: "ログアウト" }));
    await screen.findByRole("link", { name: LOGIN_BUTTON });

    expect(screen.queryByText(CHILD_TEXT)).toBeNull();
  });

  it("AuthGate はログアウトに失敗したとき失敗の文を出し、ログイン中の表示を保つ", async () => {
    // 条件: ログイン済みで logout() が失敗する
    // 内容: 失敗の文が出て、子とログアウトボタンは残り、ログインボタンは出ない
    const api = createMemoryWorkspaceApi({ logoutFailure: true });
    renderGate({ api });
    await screen.findByText(CHILD_TEXT);

    await userEvent.click(screen.getByRole("button", { name: "ログアウト" }));
    await screen.findByText(LOGOUT_FAILED_TEXT);

    expect({
      child: screen.queryByText(CHILD_TEXT) !== null,
      logout: screen.queryByRole("button", { name: "ログアウト" }) !== null,
      login: screen.queryByRole("link", { name: LOGIN_BUTTON }) !== null,
    }).toEqual({ child: true, logout: true, login: false });
  });
});
