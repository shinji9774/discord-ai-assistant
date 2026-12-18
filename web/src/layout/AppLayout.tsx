import { Link, Outlet, useLocation } from "react-router";
import { TEXT_APP_NAME, TEXT_MAIN_NAV, TEXT_NAV_PAGES, TEXT_NAV_TABLES, TEXT_NAV_TRASH } from "../text";
import "./AppLayout.css";

interface NavItem {
  label: string;
  to: string;
  isActive: (pathname: string) => boolean;
}

function isUnder(pathname: string, base: string): boolean {
  return pathname === base || pathname.startsWith(`${base}/`);
}

// "/" は全ルートの接頭辞になるため、ページ一覧とページ編集を明示して判定する。
const NAV_ITEMS: NavItem[] = [
  { label: TEXT_NAV_PAGES, to: "/", isActive: (pathname) => pathname === "/" || isUnder(pathname, "/pages") },
  { label: TEXT_NAV_TABLES, to: "/tables", isActive: (pathname) => isUnder(pathname, "/tables") },
  { label: TEXT_NAV_TRASH, to: "/trash", isActive: (pathname) => isUnder(pathname, "/trash") },
];

export function AppLayout(): React.JSX.Element {
  const { pathname } = useLocation();
  return (
    <div className="app-layout">
      <aside className="app-sidebar">
        <p className="app-name">{TEXT_APP_NAME}</p>
        <nav className="app-nav" aria-label={TEXT_MAIN_NAV}>
          {NAV_ITEMS.map((item) => (
            <Link
              key={item.to}
              to={item.to}
              className="app-nav-link"
              aria-current={item.isActive(pathname) ? "page" : undefined}
            >
              <span className="app-nav-label">{item.label}</span>
            </Link>
          ))}
        </nav>
      </aside>
      <div className="app-main">
        <div className="app-main-content">
          <Outlet />
        </div>
      </div>
    </div>
  );
}
