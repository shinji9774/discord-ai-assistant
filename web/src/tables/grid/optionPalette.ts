import type { Column } from "../../api/types";

export interface LabelColors {
  background: string;
  text: string;
}

interface PaletteEntry extends LabelColors {
  name: string;
}

// 選択肢ラベルの配色。バックエンドの色名（internal/workspace/values.go の OptionColors）と同じ並びで、色名が不明な選択肢には位置で割り当てる。
export const OPTION_PALETTE: readonly PaletteEntry[] = [
  { name: "gray", background: "#edeef1", text: "#464c5a" },
  { name: "brown", background: "#f1e7df", text: "#6e4a2e" },
  { name: "orange", background: "#fde6d5", text: "#8a4513" },
  { name: "yellow", background: "#fbf0c8", text: "#7a5b0e" },
  { name: "green", background: "#dbf2e3", text: "#1e6b3f" },
  { name: "blue", background: "#ddebfa", text: "#1f5a9e" },
  { name: "purple", background: "#eae4fa", text: "#5b3fa8" },
  { name: "pink", background: "#f9e1ef", text: "#9a2f6b" },
  { name: "red", background: "#fbe0e3", text: "#a12e3d" },
];

const FALLBACK_COLORS: PaletteEntry = OPTION_PALETTE[0] as PaletteEntry;

// 選択肢の color がパレットの色名ならそれを使い、無ければ列の選択肢一覧での位置で循環させる。一覧に無い値は gray。
export function labelColors(column: Column, label: string): LabelColors {
  const index = column.options.findIndex((o) => o.label === label);
  const option = column.options[index];
  if (option === undefined) return FALLBACK_COLORS;
  const named = OPTION_PALETTE.find((p) => p.name === option.color);
  return named ?? OPTION_PALETTE[index % OPTION_PALETTE.length] ?? FALLBACK_COLORS;
}
