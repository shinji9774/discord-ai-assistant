import { useParams } from "react-router";
import { TableViews } from "./TableViews";

export function TablePage(): React.JSX.Element {
  const { id = "" } = useParams();
  return <TableViews key={id} tableId={id} />;
}
