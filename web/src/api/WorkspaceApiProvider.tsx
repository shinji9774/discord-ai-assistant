import { createContext, useContext } from "react";
import type { ReactNode } from "react";
import type { WorkspaceApi } from "./workspaceApi";

const WorkspaceApiContext = createContext<WorkspaceApi | null>(null);

export function WorkspaceApiProvider(props: { api: WorkspaceApi; children: ReactNode }): React.JSX.Element {
  return <WorkspaceApiContext.Provider value={props.api}>{props.children}</WorkspaceApiContext.Provider>;
}

export function useWorkspaceApi(): WorkspaceApi {
  const api = useContext(WorkspaceApiContext);
  if (api === null) {
    throw new Error("WorkspaceApiProvider の内側で使ってください");
  }
  return api;
}
