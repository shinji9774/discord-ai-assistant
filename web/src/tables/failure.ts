import { ApiError } from "../api/types";

export type FailureKind = "permissionLost" | "rowLimit" | "other";

// S6・S24: ApiError の code で分ける。forbidden と not_member は、編集の権限がなくなったものとして扱う。
export function classifyFailure(error: unknown): FailureKind {
  if (!(error instanceof ApiError)) return "other";
  switch (error.body.code) {
    case "forbidden":
    case "not_member":
      return "permissionLost";
    case "row_limit":
      return "rowLimit";
    default:
      return "other";
  }
}
