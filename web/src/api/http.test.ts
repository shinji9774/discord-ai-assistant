import { describe, expect, it } from "vitest";
import { ApiError } from "./types";
import type { ApiErrorBody } from "./types";
import { request } from "./http";

const BODY_JSON = '{"a":1}';
// printf '%s' '{"a":1}' | sha256sum の値
const BODY_SHA256 = "015abd7f5cc57a2dd94b7590f04ad8084273905ee33ec5cebeae62276a97f862";
// 空文字列の SHA-256（本文なしの書き込み）
const EMPTY_SHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855";
const STATUS_OK = 200;
const STATUS_NO_CONTENT = 204;
const STATUS_CONFLICT = 409;

type RecordedCall = { url: string; init: RequestInit };

// 渡された応答を返し、受けた要求を記録する fetch の fake
function fakeFetch(response: Response): { fetchImpl: typeof fetch; calls: RecordedCall[] } {
  const calls: RecordedCall[] = [];
  const fetchImpl: typeof fetch = async (input, init) => {
    calls.push({ url: String(input), init: init ?? {} });
    return response;
  };
  return { fetchImpl, calls };
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
}

describe("request", () => {
  // 条件: POST で本文 {"a":1} を送る
  // 内容: x-amz-content-sha256 に本文の SHA-256（hex）が入り、同一オリジンの資格情報つきで送られる
  it("request_POSTの本文あり_本文のSHA256をヘッダに入れる", async () => {
    const { fetchImpl, calls } = fakeFetch(jsonResponse(STATUS_OK, {}));

    await request("POST", "/api/x", { a: 1 }, fetchImpl);

    expect(calls).toEqual([
      {
        url: "/api/x",
        init: {
          method: "POST",
          credentials: "same-origin",
          headers: { "content-type": "application/json", "x-amz-content-sha256": BODY_SHA256 },
          body: BODY_JSON,
        },
      },
    ]);
  });

  // 条件: DELETE で本文を送らない
  // 内容: 本文なしの書き込みは、空文字列の SHA-256 をヘッダに入れ、content-type は付けない
  it("request_DELETEで本文なし_空文字列のSHA256をヘッダに入れる", async () => {
    const { fetchImpl, calls } = fakeFetch(new Response(null, { status: STATUS_NO_CONTENT }));

    await request("DELETE", "/api/x", undefined, fetchImpl);

    expect(calls).toEqual([
      {
        url: "/api/x",
        init: {
          method: "DELETE",
          credentials: "same-origin",
          headers: { "x-amz-content-sha256": EMPTY_SHA256 },
        },
      },
    ]);
  });

  // 条件: GET を送る
  // 内容: x-amz-content-sha256 は付けない
  it("request_GET_x-amz-content-sha256を付けない", async () => {
    const { fetchImpl, calls } = fakeFetch(jsonResponse(STATUS_OK, {}));

    await request("GET", "/api/x", undefined, fetchImpl);

    expect(calls).toEqual([
      { url: "/api/x", init: { method: "GET", credentials: "same-origin", headers: {} } },
    ]);
  });

  // 条件: サーバが 200 で JSON を返す
  // 内容: 本文を JSON として読んで返す
  it("request_200_本文のJSONを返す", async () => {
    const { fetchImpl } = fakeFetch(jsonResponse(STATUS_OK, { id: "p1" }));

    const result = await request<{ id: string }>("GET", "/api/x", undefined, fetchImpl);

    expect(result).toEqual({ id: "p1" });
  });

  // 条件: サーバが 204（本文なし）を返す
  // 内容: 本文を読まずに undefined を返す（空の本文を JSON として読むと失敗するため）
  it("request_204_本文を読まずにundefinedを返す", async () => {
    const { fetchImpl } = fakeFetch(new Response(null, { status: STATUS_NO_CONTENT }));

    const result = await request<void>("DELETE", "/api/x", undefined, fetchImpl);

    expect(result).toBeUndefined();
  });

  // 条件: サーバが 409 と ApiError の本文を返す
  // 内容: ステータスと本文（code・message）を持つ ApiError を投げる
  it("request_409_本文をApiErrorのbodyに入れて投げる", async () => {
    const errorBody: ApiErrorBody = { code: "row_limit", message: "行数の上限に達しています。" };
    const { fetchImpl } = fakeFetch(jsonResponse(STATUS_CONFLICT, errorBody));

    const error = await request("POST", "/api/x", {}, fetchImpl).catch((e: unknown) => e);

    expect(error).toEqual(new ApiError(STATUS_CONFLICT, errorBody));
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(STATUS_CONFLICT);
    expect((error as ApiError).body).toEqual(errorBody);
  });
});
