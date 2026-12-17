import { MAX_PAGE_CONTENT_BYTES, PAGE_CONTENT_WARN_RATIO } from "../limits";

// Go 側の上限の判定（len(in.Content)）と同じく、本文の JSON の UTF-8 のバイト数を数える。
export function contentBytes(content: unknown): number {
  return new TextEncoder().encode(JSON.stringify(content)).length;
}

export function isNearContentLimit(content: unknown): boolean {
  return contentBytes(content) >= MAX_PAGE_CONTENT_BYTES * PAGE_CONTENT_WARN_RATIO;
}
