import type { Theme } from "@glideapps/glide-data-grid";

// Glide は canvas に描くので CSS 変数を読めない。値は styles/tokens.css と揃える。
const COLOR_SURFACE = "#ffffff";
const COLOR_CANVAS = "#f5f6f8";
export const COLOR_INK = "#1b2230";
const COLOR_INK_MUTED = "#687083";
const COLOR_LINE = "#e1e4ea";
export const COLOR_ACCENT = "#2f45c4";
const COLOR_ACCENT_SELECTION = "rgba(47, 69, 196, 0.08)";
export const COLOR_ON_ACCENT = "#ffffff";
export const FONT_UI = '"Inter", "Hiragino Sans", "Hiragino Kaku Gothic ProN", "Noto Sans JP", "Yu Gothic UI", system-ui, sans-serif';

export const gridTheme: Partial<Theme> = {
  accentColor: COLOR_ACCENT,
  accentLight: COLOR_ACCENT_SELECTION,
  textDark: COLOR_INK,
  textMedium: COLOR_INK_MUTED,
  textLight: COLOR_INK_MUTED,
  textHeader: COLOR_INK_MUTED,
  borderColor: COLOR_LINE,
  horizontalBorderColor: COLOR_LINE,
  bgCell: COLOR_SURFACE,
  bgHeader: COLOR_SURFACE,
  bgHeaderHovered: COLOR_CANVAS,
  fontFamily: FONT_UI,
  headerFontStyle: "400 13px",
  baseFontStyle: "14px",
};

export const GRID_ROW_HEIGHT_PX = 44;
export const GRID_HEADER_HEIGHT_PX = 36;
