const ELLIPSIS = "…";

// maxWidth に収まるまで末尾を削り、省略記号を付ける。収まるならそのまま返す。
export function fitText(text: string, maxWidth: number, measure: (text: string) => number): string {
  if (measure(text) <= maxWidth) return text;
  const chars = Array.from(text);
  while (chars.length > 0) {
    chars.pop();
    const candidate = chars.join("") + ELLIPSIS;
    if (measure(candidate) <= maxWidth) return candidate;
  }
  return ELLIPSIS;
}
