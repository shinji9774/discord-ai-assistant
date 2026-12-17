import { ApiError } from "./types";

export const MAX_QUERY_RETRIES = 3;
const STATUS_CLIENT_ERROR_MIN = 400;
const STATUS_CLIENT_ERROR_MAX = 499;

// 4xx は再試行しても結果が変わらないので、すぐに失敗として扱う。
export function shouldRetryQuery(failureCount: number, error: unknown): boolean {
  if (error instanceof ApiError && error.status >= STATUS_CLIENT_ERROR_MIN && error.status <= STATUS_CLIENT_ERROR_MAX) {
    return false;
  }
  return failureCount < MAX_QUERY_RETRIES;
}
