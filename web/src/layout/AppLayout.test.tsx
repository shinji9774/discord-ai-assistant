import { screen, within } from "@testing-library/react";
import { Route, Routes } from "react-router";
import { describe, expect, it } from "vitest";
import { TEXT_MAIN_NAV, TEXT_NAV_PAGES, TEXT_NAV_TABLES, TEXT_NAV_TRASH } from "../text";
import { renderWithProviders } from "../test/renderWithProviders";
import { AppLayout } from "./AppLayout";

describe("AppLayout", () => {
  // 条件: /pages/xxx を表示している
  // 内容: ナビの「ページ」だけが aria-current=page になり、「表」はならない
  it("AppLayout_ページ編集画面にいる_ナビのページが現在地になる", () => {
    renderWithProviders(
      <Routes>
        <Route element={<AppLayout />}>
          <Route path="/pages/:id" element={<p>editor</p>} />
        </Route>
      </Routes>,
      { initialPath: "/pages/xxx" },
    );

    const pagesLink = screen.getByRole("link", { name: TEXT_NAV_PAGES });
    const tablesLink = screen.getByRole("link", { name: TEXT_NAV_TABLES });

    expect([pagesLink.getAttribute("aria-current"), tablesLink.getAttribute("aria-current")]).toEqual(["page", null]);
  });

  // 条件: AppLayout を表示している
  // 内容: サイドバーのナビに「ページ→/」「表→/tables」「ゴミ箱→/trash」の 3 リンクがこの順で並ぶ
  it("AppLayout_表示した_ナビにページ・表・ゴミ箱のリンクがこの順で並ぶ", () => {
    renderWithProviders(
      <Routes>
        <Route element={<AppLayout />}>
          <Route path="/" element={<p>list</p>} />
        </Route>
      </Routes>,
    );

    const links = within(screen.getByRole("navigation", { name: TEXT_MAIN_NAV })).getAllByRole("link");

    expect(links.map((link) => [link.textContent, link.getAttribute("href")])).toEqual([
      [TEXT_NAV_PAGES, "/"],
      [TEXT_NAV_TABLES, "/tables"],
      [TEXT_NAV_TRASH, "/trash"],
    ]);
  });
});
