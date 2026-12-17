import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import type { RenderResult } from "@testing-library/react";
import type { ReactElement } from "react";
import { MemoryRouter } from "react-router";
import { WorkspaceApiProvider } from "../api/WorkspaceApiProvider";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import type { WorkspaceApi } from "../api/workspaceApi";

export interface RenderOptions {
  api?: WorkspaceApi;
  initialPath?: string;
}

// 画面のテスト用。QueryClient はテストごとに作り直し、失敗時の再試行はしない。
export function renderWithProviders(ui: ReactElement, options: RenderOptions = {}): RenderResult {
  const api = options.api ?? createMemoryWorkspaceApi();
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={queryClient}>
      <WorkspaceApiProvider api={api}>
        <MemoryRouter initialEntries={[options.initialPath ?? "/"]}>{ui}</MemoryRouter>
      </WorkspaceApiProvider>
    </QueryClientProvider>,
  );
}
