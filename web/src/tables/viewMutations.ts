import { useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import type { TableSnapshot, View } from "../api/types";
import { tableQueryKey } from "./useTable";

export interface ViewMutations {
  createView(view: Omit<View, "id">): Promise<View>;
  updateView(view: View): Promise<View>;
}

// ビューの変更を送り、応答で ["table", tableId] のキャッシュの views を更新する（同じ表を読む画面すべてに反映される）。
export function useViewMutations(tableId: string): ViewMutations {
  const api = useWorkspaceApi();
  const queryClient = useQueryClient();
  return useMemo(() => {
    const updateViews = (change: (views: View[]) => View[]): void => {
      queryClient.setQueryData<TableSnapshot>(tableQueryKey(tableId), (old) => (old === undefined ? old : { ...old, views: change(old.views) }));
    };
    return {
      async createView(view) {
        const created = await api.createView(tableId, view);
        updateViews((views) => [...views, created]);
        return created;
      },
      async updateView(view) {
        const updated = await api.updateView(tableId, view);
        updateViews((views) => views.map((v) => (v.id === updated.id ? updated : v)));
        return updated;
      },
    };
  }, [api, queryClient, tableId]);
}
