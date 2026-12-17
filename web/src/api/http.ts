import { ApiError } from "./types";
import type { ApiErrorBody } from "./types";

export type HttpMethod = "GET" | "POST" | "PUT" | "PATCH" | "DELETE";

const STATUS_NO_CONTENT = 204;
const HEADER_CONTENT_TYPE = "content-type";
const HEADER_CONTENT_SHA256 = "x-amz-content-sha256";
const CONTENT_TYPE_JSON = "application/json";
const HEX_RADIX = 16;
const HEX_BYTE_WIDTH = 2;

async function sha256Hex(text: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return Array.from(new Uint8Array(digest), (b) => b.toString(HEX_RADIX).padStart(HEX_BYTE_WIDTH, "0")).join("");
}

// fetchImpl はテストで fake を渡すための差し替え口。
// GET 以外は、Lambda の署名検証のため本文（なければ空文字列）の SHA-256 を付ける。
export async function request<T>(
  method: HttpMethod,
  path: string,
  body?: unknown,
  fetchImpl: typeof fetch = (input, init) => fetch(input, init),
): Promise<T> {
  const headers: Record<string, string> = {};
  const text = body === undefined ? undefined : JSON.stringify(body);
  if (text !== undefined) {
    headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_JSON;
  }
  if (method !== "GET") {
    headers[HEADER_CONTENT_SHA256] = await sha256Hex(text ?? "");
  }
  const init: RequestInit = { method, credentials: "same-origin", headers };
  if (text !== undefined) {
    init.body = text;
  }

  const response = await fetchImpl(path, init);
  if (!response.ok) {
    throw new ApiError(response.status, (await response.json()) as ApiErrorBody);
  }
  if (response.status === STATUS_NO_CONTENT) {
    return undefined as T;
  }
  return (await response.json()) as T;
}
