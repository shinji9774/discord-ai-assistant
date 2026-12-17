import { generateKeyBetween } from "fractional-indexing";

// orders（昇順）の fromIndex の要素を toIndex の位置へ動かしたあとの、その要素の新しい order を返す。
// toIndex は、動かしたあとの並びでの位置。
export function orderAfterMove(orders: string[], fromIndex: number, toIndex: number): string {
  const rest = orders.filter((_, index) => index !== fromIndex);
  const before = toIndex > 0 ? rest[toIndex - 1] : null;
  const after = toIndex < rest.length ? rest[toIndex] : null;
  return generateKeyBetween(before, after);
}
