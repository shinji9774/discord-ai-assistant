import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router";
import { shouldRetryQuery } from "./api/retryPolicy";
import { WorkspaceApiProvider } from "./api/WorkspaceApiProvider";
import { httpWorkspaceApi } from "./api/workspaceApi";
import { App } from "./App";
import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/components.css";

const ROOT_ELEMENT_ID = "root";
const queryClient = new QueryClient({ defaultOptions: { queries: { retry: shouldRetryQuery } } });

const rootElement = document.getElementById(ROOT_ELEMENT_ID);
if (rootElement === null) {
  throw new Error("root 要素がありません");
}
createRoot(rootElement).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <WorkspaceApiProvider api={httpWorkspaceApi}>
        <BrowserRouter>
          <App />
        </BrowserRouter>
      </WorkspaceApiProvider>
    </QueryClientProvider>
  </StrictMode>,
);
