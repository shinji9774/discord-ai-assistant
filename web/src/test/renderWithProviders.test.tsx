import { useQuery } from "@tanstack/react-query";
import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import { createMemoryWorkspaceApi } from "../api/memoryWorkspaceApi";
import { renderWithProviders } from "./renderWithProviders";

const ME = { userId: "user-9", name: "花子", isStaff: false };

function MeName(): React.JSX.Element {
  const api = useWorkspaceApi();
  const { data } = useQuery({ queryKey: ["me"], queryFn: () => api.me() });
  return <p>{data?.name ?? "読み込み中"}</p>;
}

describe("renderWithProviders", () => {
  // 条件: 指定した fake の API で、useWorkspaceApi と useQuery を使う画面を描画する
  // 内容: fake の me が画面に出る（Provider 3 種で包まれている）
  it("renderWithProviders_fakeのAPIを渡す_画面がfakeの値を表示する", async () => {
    const api = createMemoryWorkspaceApi({ me: ME });

    renderWithProviders(<MeName />, { api });

    expect(await screen.findByText("花子")).toBeTruthy();
  });
});
