// 複数の画面で共有する利用者向けの文言。
export const TEXT_LOADING = "読み込み中";
export const TEXT_LOAD_ERROR = "読み込みに失敗しました";
export const TEXT_ACTION_FAILED = "操作に失敗しました。もう一度お試しください";
export const TEXT_PERMISSION_LOST = "操作する権限がありません。閲覧のみ可能です";
export const TEXT_UNTITLED = "無題";
export const TEXT_APP_NAME = "ワークスペース";
export const TEXT_MAIN_NAV = "メイン";
export const TEXT_NAV_PAGES = "ページ";
export const TEXT_NAV_TABLES = "表";
export const TEXT_NAV_TRASH = "ゴミ箱";

export function titleOrUntitled(title: string): string {
  return title === "" ? TEXT_UNTITLED : title;
}
