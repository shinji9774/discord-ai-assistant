import type { DrawCellCallback } from "@glideapps/glide-data-grid";
import type { CellValue, Column, Person, Row } from "../../api/types";
import { fitText } from "./fitText";
import { labelColors } from "./optionPalette";
import { COLOR_ACCENT, COLOR_INK, COLOR_ON_ACCENT, FONT_UI } from "./gridTheme";

const LABEL_HEIGHT_PX = 22;
const LABEL_RADIUS_PX = 4;
const LABEL_PADDING_X_PX = 6;
const LABEL_GAP_PX = 4;
const LABEL_FONT = `12px ${FONT_UI}`;

const AVATAR_DIAMETER_PX = 20;
const AVATAR_NAME_GAP_PX = 6;
const AVATAR_GAP_PX = 10;
const AVATAR_INITIAL_FONT = `11px ${FONT_UI}`;
const PERSON_NAME_FONT = `14px ${FONT_UI}`;

type Ctx = CanvasRenderingContext2D;

function labelsOf(value: CellValue): string[] {
  if (typeof value === "string") return [value];
  return Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : [];
}

function peopleOf(value: CellValue): Person[] {
  return Array.isArray(value) ? value.filter((v): v is Person => typeof v !== "string") : [];
}

function drawLabels(ctx: Ctx, column: Column, labels: string[], left: number, right: number, centerY: number): void {
  ctx.font = LABEL_FONT;
  const measure = (text: string): number => ctx.measureText(text).width;
  let x = left;
  for (const [index, source] of labels.entries()) {
    // 先頭の 1 件は幅に合わせて切り詰めて必ず描く。2 件目以降は収まらなければ描かない。
    const label = index === 0 ? fitText(source, right - left - LABEL_PADDING_X_PX * 2, measure) : source;
    const width = measure(label) + LABEL_PADDING_X_PX * 2;
    if (x + width > right) return;
    const colors = labelColors(column, label);
    ctx.fillStyle = colors.background;
    ctx.beginPath();
    ctx.roundRect(x, centerY - LABEL_HEIGHT_PX / 2, width, LABEL_HEIGHT_PX, LABEL_RADIUS_PX);
    ctx.fill();
    ctx.fillStyle = colors.text;
    ctx.textBaseline = "middle";
    ctx.fillText(label, x + LABEL_PADDING_X_PX, centerY);
    x += width + LABEL_GAP_PX;
  }
}

function drawPeople(ctx: Ctx, people: Person[], left: number, right: number, centerY: number): void {
  const measure = (text: string): number => ctx.measureText(text).width;
  let x = left;
  for (const [index, person] of people.entries()) {
    ctx.font = PERSON_NAME_FONT;
    // 先頭の 1 件は名前を切り詰めて必ず描く。2 件目以降は収まらなければ描かない。
    const name = index === 0 ? fitText(person.name, right - left - AVATAR_DIAMETER_PX - AVATAR_NAME_GAP_PX, measure) : person.name;
    const nameWidth = measure(name);
    const width = AVATAR_DIAMETER_PX + AVATAR_NAME_GAP_PX + nameWidth;
    if (x + width > right) return;
    const radius = AVATAR_DIAMETER_PX / 2;
    ctx.fillStyle = COLOR_ACCENT;
    ctx.beginPath();
    ctx.arc(x + radius, centerY, radius, 0, Math.PI * 2);
    ctx.fill();
    ctx.textBaseline = "middle";
    ctx.textAlign = "center";
    ctx.font = AVATAR_INITIAL_FONT;
    ctx.fillStyle = COLOR_ON_ACCENT;
    ctx.fillText(Array.from(person.name)[0] ?? "", x + radius, centerY);
    ctx.textAlign = "left";
    ctx.font = PERSON_NAME_FONT;
    ctx.fillStyle = COLOR_INK;
    ctx.fillText(name, x + AVATAR_DIAMETER_PX + AVATAR_NAME_GAP_PX, centerY);
    x += width + AVATAR_GAP_PX;
  }
}

// 選択・複数選択・人物のセルだけ描き替える。それ以外は既定の描画（テーマの色）に任せる。
export function createDrawCell(columns: Column[], rows: Row[]): DrawCellCallback {
  return ({ ctx, theme, rect, col, row }, drawContent) => {
    const column = columns[col];
    const target = rows[row];
    const isCustom = column?.type === "select" || column?.type === "multiSelect" || column?.type === "person";
    if (column === undefined || target === undefined || !isCustom) {
      drawContent();
      return;
    }
    const value = target.cells[column.id]?.value ?? null;
    const left = rect.x + theme.cellHorizontalPadding;
    const right = rect.x + rect.width - theme.cellHorizontalPadding;
    const centerY = rect.y + rect.height / 2;
    ctx.save();
    ctx.textAlign = "left";
    if (column.type === "person") drawPeople(ctx, peopleOf(value), left, right, centerY);
    else drawLabels(ctx, column, labelsOf(value), left, right, centerY);
    ctx.restore();
  };
}
