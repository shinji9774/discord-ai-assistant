import { useQuery } from "@tanstack/react-query";
import type { UseQueryResult } from "@tanstack/react-query";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import type { TableSummary } from "../api/types";

export const tableListQueryKey: readonly string[] = ["tables"];

// 表の一覧（ゴミ箱の表を除く）。ページに表のビューを置くとき、置く表を選ぶのに使う。
export function useTableList(): UseQueryResult<TableSummary[]> {
  const api = useWorkspaceApi();
  return useQuery({ queryKey: tableListQueryKey, queryFn: () => api.listTables() });
}
