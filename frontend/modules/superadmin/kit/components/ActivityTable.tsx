import { useState } from "react";
import "../styles/parts.css";
import { TablePager } from "./TablePager";
import { TruncText } from "./TruncText";

/** One console action as the activity log shows it. */
export type ActivityRow = {
  id: number | string;
  createdAt: string;
  actor: string;
  action: string;
  /** Shown only when the table lists several businesses. */
  business?: string | undefined;
  detail: string;
  reason?: string | undefined;
};

/** The console's activity / audit log table, the same in every console: when, who, what, (which business), detail,
 * why. It sits in a box with a minimum and maximum height (the rows scroll inside, under a fixed heading) and ends
 * with the same footer as every other list. */
export function ActivityTable({ rows, showBusiness, emptyText }: { rows: ActivityRow[]; showBusiness?: boolean | undefined; emptyText: string }) {
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const cols = showBusiness ? 6 : 5;
  const pages = Math.max(1, Math.ceil(rows.length / pageSize));
  const current = Math.min(page, pages);
  const shown = rows.slice((current - 1) * pageSize, current * pageSize);

  return (
    <div className="sa-list-box">
      <div className="sa-list-scroll">
        <table className="sa-table">
          <thead>
            <tr>
              <th>When</th>
              <th>Actor</th>
              <th>Action</th>
              {showBusiness && <th>Business</th>}
              <th>Detail</th>
              <th>Reason</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((r) => (
              <tr key={r.id}>
                <td>{new Date(r.createdAt).toLocaleString()}</td>
                <td>{r.actor}</td>
                <td>{r.action.replace(/_/g, " ")}</td>
                {showBusiness && <td>{r.business || "—"}</td>}
                <td>{r.detail}</td>
                <td>
                  <TruncText text={r.reason} />
                </td>
              </tr>
            ))}
            {rows.length === 0 && (
              <tr>
                <td colSpan={cols} className="sa-empty">
                  {emptyText}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      <TablePager
        page={current}
        pageSize={pageSize}
        total={rows.length}
        onPage={setPage}
        onPageSize={(size) => {
          setPageSize(size);
          setPage(1);
        }}
      />
    </div>
  );
}
