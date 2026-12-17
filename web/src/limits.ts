// 要件の固定値。設定にはしない。Go 側の internal/workspace/limits.go と値をそろえる。
export const MAX_ROWS = 1000;
export const MAX_PAGE_CONTENT_BYTES = 350 * 1024;
export const PAGE_CONTENT_WARN_RATIO = 0.8;
export const MAX_CELL_CHANGES = 500;
export const MAX_TEXT_LENGTH = 10000;
export const AUTOSAVE_DELAY_MS = 2000;
export const MEMBER_SEARCH_LIMIT = 10;
export const MEMBER_SEARCH_DEBOUNCE_MS = 300;
