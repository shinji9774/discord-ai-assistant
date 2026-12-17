import type { PartialBlock } from "@blocknote/core";

// BlockNote は空の配列を初期内容として受け付けない。
export function initialBlocks(content: unknown): PartialBlock[] | undefined {
  if (!Array.isArray(content) || content.length === 0) {
    return undefined;
  }
  return content as PartialBlock[];
}
