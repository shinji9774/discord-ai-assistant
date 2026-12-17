import { describe, expect, it } from "vitest";
import { MAX_QUERY_RETRIES, shouldRetryQuery } from "./retryPolicy";
import { ApiError } from "./types";

function apiError(status: number): ApiError {
  return new ApiError(status, { code: "internal", message: "エラー" });
}

describe("shouldRetryQuery", () => {
  it("shouldRetryQuery_エラーの種類と失敗回数を変えた_4xxは再試行せず他は上限まで再試行する", () => {
    // 条件: 401、403、500、ApiError でない Error、上限の手前と上限
    // 内容: ApiError の 4xx は再試行せず、それ以外は MAX_QUERY_RETRIES 回未満のときだけ再試行する
    const cases: Array<[string, number, unknown]> = [
      ["401", 0, apiError(401)],
      ["403", 0, apiError(403)],
      ["500", 0, apiError(500)],
      ["Error", 0, new Error("network")],
      ["500 上限の手前", MAX_QUERY_RETRIES - 1, apiError(500)],
      ["500 上限", MAX_QUERY_RETRIES, apiError(500)],
    ];

    const actual = cases.map(([label, count, error]) => [label, shouldRetryQuery(count, error)]);

    expect(actual).toEqual([
      ["401", false],
      ["403", false],
      ["500", true],
      ["Error", true],
      ["500 上限の手前", true],
      ["500 上限", false],
    ]);
  });
});
