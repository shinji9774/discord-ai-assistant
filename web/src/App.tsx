import { Route, Routes } from "react-router";
import { AuthGate } from "./auth/AuthGate";
import { AppLayout } from "./layout/AppLayout";
import { PageEditor } from "./pages/PageEditor";
import { PageList } from "./pages/PageList";
import { TablePage } from "./tables/TablePage";
import { TablesPage } from "./tables/TablesPage";
import { TrashPage } from "./trash/TrashPage";

export function App(): React.JSX.Element {
  return (
    <AuthGate>
      <Routes>
        <Route element={<AppLayout />}>
          <Route path="/" element={<PageList />} />
          <Route path="/pages/:id" element={<PageEditor />} />
          <Route path="/tables" element={<TablesPage />} />
          <Route path="/tables/:id" element={<TablePage />} />
          <Route path="/trash" element={<TrashPage />} />
        </Route>
      </Routes>
    </AuthGate>
  );
}
