import type { SaveState } from "./useAutosave";

// 閲覧専用の理由。null なら編集できる。
export type ReadOnlyReason = "notStaff" | "inTrash" | "forbidden";

// 優先順: スタッフでない人（1.3）、ゴミ箱のページ、保存中に権限を失った場合。
export function readOnlyReason(input: { canEdit: boolean; inTrash: boolean; saveState: SaveState }): ReadOnlyReason | null {
  if (!input.canEdit) {
    return "notStaff";
  }
  if (input.inTrash) {
    return "inTrash";
  }
  if (input.saveState === "forbidden") {
    return "forbidden";
  }
  return null;
}
