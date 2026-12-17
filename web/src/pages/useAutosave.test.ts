import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import { ApiError } from "../api/types";
import type { ApiErrorBody, Page } from "../api/types";
import type { WorkspaceApi } from "../api/workspaceApi";
import { AUTOSAVE_DELAY_MS } from "../limits";
import { useAutosave } from "./useAutosave";
import type { Snapshot } from "./useAutosave";

const PAGE_ID = "p1";
const STATUS_FORBIDDEN = 403;
const STATUS_CONFLICT = 409;
const STATUS_TOO_LARGE = 413;
const STATUS_INTERNAL = 500;
const JUST_BEFORE_DELAY_MS = AUTOSAVE_DELAY_MS - 1;

const SEED_PAGE: Page = { id: PAGE_ID, title: "", order: "a0", content: [], version: 1, inTrash: false };

function snapshot(title: string): Snapshot {
  return { title, content: [] };
}

// fake の savePage を包み、呼ばれた内容を記録する。failWith を渡すとその ApiError で失敗する。
function recordingSave(api: WorkspaceApi, failWith?: ApiError) {
  const calls: Snapshot[] = [];
  const save = async (input: Snapshot): Promise<Page> => {
    calls.push(input);
    if (failWith !== undefined) {
      throw failWith;
    }
    return api.savePage(PAGE_ID, { ...input, baseVersion: SEED_PAGE.version + calls.length - 1 });
  };
  return { save, calls };
}

function failure(status: number, body: ApiErrorBody): ApiError {
  return new ApiError(status, body);
}

describe("useAutosave", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("useAutosave は最後の入力から 2 秒後に 1 回だけ保存する", async () => {
    // 条件: 入力を 2 回続け、最後の入力から AUTOSAVE_DELAY_MS - 1 ms 経った時点と、AUTOSAVE_DELAY_MS 経った時点を見る
    // 内容: 前者ではまだ保存せず、後者で最後の入力だけを 1 回保存して saved になる
    const { save, calls } = recordingSave(createMemoryWorkspaceApi({ pages: [SEED_PAGE] }));
    const { result } = renderHook(() => useAutosave({ save }));
    act(() => result.current.change(snapshot("一")));
    await act(() => vi.advanceTimersByTimeAsync(JUST_BEFORE_DELAY_MS));
    act(() => result.current.change(snapshot("二")));
    await act(() => vi.advanceTimersByTimeAsync(JUST_BEFORE_DELAY_MS));
    const callsBeforeDelay = [...calls];

    await act(() => vi.advanceTimersByTimeAsync(1));

    expect({ before: callsBeforeDelay, after: calls, state: result.current.state }).toEqual({
      before: [],
      after: [snapshot("二")],
      state: "saved",
    });
  });

  it("useAutosave は保存中の入力を完了後にもう一度保存する", async () => {
    // 条件: 保存が終わらないうちに 2 回目の入力をし、その後に保存を完了させる
    // 内容: 2 回目の入力の内容で、もう一度保存し、最後に saved になる
    const api = createMemoryWorkspaceApi({ pages: [SEED_PAGE] });
    const calls: Snapshot[] = [];
    let release: () => void = () => undefined;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const save = async (input: Snapshot): Promise<Page> => {
      calls.push(input);
      if (calls.length === 1) {
        await gate;
      }
      return api.savePage(PAGE_ID, { ...input, baseVersion: SEED_PAGE.version + calls.length - 1 });
    };
    const { result } = renderHook(() => useAutosave({ save }));
    act(() => result.current.change(snapshot("一")));
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));
    act(() => result.current.change(snapshot("二")));

    await act(async () => release());

    expect({ calls, state: result.current.state, version: result.current.latest?.version }).toEqual({
      calls: [snapshot("一"), snapshot("二")],
      state: "saved",
      version: SEED_PAGE.version + 2,
    });
  });

  it("useAutosave は 409 で conflict になり以後保存しない", async () => {
    // 条件: 保存が 409 conflict（latest 付き）で失敗した後、もう一度入力する
    // 内容: conflict になり latest に相手の最新を持ち、2 回目の入力は保存しない
    const latest: Page = { ...SEED_PAGE, title: "相手", version: 2 };
    const { save, calls } = recordingSave(
      createMemoryWorkspaceApi(),
      failure(STATUS_CONFLICT, { code: "conflict", message: "衝突", latest }),
    );
    const { result } = renderHook(() => useAutosave({ save }));
    act(() => result.current.change(snapshot("一")));
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));

    act(() => result.current.change(snapshot("二")));
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));

    expect({ calls, state: result.current.state, latest: result.current.latest }).toEqual({
      calls: [snapshot("一")],
      state: "conflict",
      latest,
    });
  });

  it("useAutosave は 403 で forbidden になり以後保存しない", async () => {
    // 条件: 保存が 403 forbidden で失敗した後、もう一度入力する
    // 内容: forbidden になり、2 回目の入力は保存しない
    const { save, calls } = recordingSave(
      createMemoryWorkspaceApi(),
      failure(STATUS_FORBIDDEN, { code: "forbidden", message: "権限なし" }),
    );
    const { result } = renderHook(() => useAutosave({ save }));
    act(() => result.current.change(snapshot("一")));
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));

    act(() => result.current.change(snapshot("二")));
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));

    expect({ calls, state: result.current.state }).toEqual({ calls: [snapshot("一")], state: "forbidden" });
  });

  it("useAutosave は 413 で tooLarge、その他の失敗で error になり、次の入力で再び保存する", async () => {
    // 条件: 1 回目の保存が 413 too_large で失敗し、次の入力の保存が 500 internal で失敗し、さらに次の入力をする
    // 内容: 状態は tooLarge、error の順になり、どちらの後も次の入力は保存を試みる（3 回保存を試みる）
    const states: string[] = [];
    const calls: Snapshot[] = [];
    const errors = [
      failure(STATUS_TOO_LARGE, { code: "too_large", message: "大きすぎ" }),
      failure(STATUS_INTERNAL, { code: "internal", message: "内部エラー" }),
    ];
    const save = async (input: Snapshot): Promise<Page> => {
      calls.push(input);
      throw errors[calls.length - 1] ?? new Error("想定外の呼び出し");
    };
    const { result } = renderHook(() => useAutosave({ save }));
    for (const title of ["一", "二"]) {
      act(() => result.current.change(snapshot(title)));
      await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));
      states.push(result.current.state);
    }

    act(() => result.current.change(snapshot("三")));
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));

    expect({ states, calls }).toEqual({
      states: ["tooLarge", "error"],
      calls: [snapshot("一"), snapshot("二"), snapshot("三")],
    });
  });

  it("useAutosave はアンマウント時に待っている変更をすぐ保存する", async () => {
    // 条件: 入力の直後（時間を進めない）にアンマウントする
    // 内容: 待たずに保存が 1 回呼ばれ、最後の入力の内容が渡る
    const { save, calls } = recordingSave(createMemoryWorkspaceApi({ pages: [SEED_PAGE] }));
    const { result, unmount } = renderHook(() => useAutosave({ save }));
    act(() => result.current.change(snapshot("一")));
    act(() => result.current.change(snapshot("二")));

    unmount();

    expect(calls).toEqual([snapshot("二")]);
  });

  it("useAutosave は未保存の変更がある間だけ beforeunload で警告する", async () => {
    // 条件: 入力して dirty の間と、保存が終わって saved の後に beforeunload を発火する
    // 内容: dirty の間は defaultPrevented が true、saved の後は false
    const { save } = recordingSave(createMemoryWorkspaceApi({ pages: [SEED_PAGE] }));
    const { result } = renderHook(() => useAutosave({ save }));
    const fire = (): boolean => {
      const event = new Event("beforeunload", { cancelable: true });
      window.dispatchEvent(event);
      return event.defaultPrevented;
    };
    act(() => result.current.change(snapshot("一")));
    const whileDirty = fire();
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));

    const whileSaved = fire();

    expect({ whileDirty, whileSaved, state: result.current.state }).toEqual({
      whileDirty: true,
      whileSaved: false,
      state: "saved",
    });
  });

  it("useAutosave は 403 not_member でも forbidden になり以後保存しない", async () => {
    // 条件: 保存が 403 not_member（保存の途中でサーバの参加者でなくなった）で失敗した後、もう一度入力する
    // 内容: forbidden になり、2 回目の入力は保存しない
    const { save, calls } = recordingSave(
      createMemoryWorkspaceApi(),
      failure(STATUS_FORBIDDEN, { code: "not_member", message: "参加者でない" }),
    );
    const { result } = renderHook(() => useAutosave({ save }));
    act(() => result.current.change(snapshot("一")));
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));

    act(() => result.current.change(snapshot("二")));
    await act(() => vi.advanceTimersByTimeAsync(AUTOSAVE_DELAY_MS));

    expect({ calls, state: result.current.state }).toEqual({ calls: [snapshot("一")], state: "forbidden" });
  });
});
