import { Select } from "./Select";
import "../styles/parts.css";

/* The slim footer under every console list, the same as the ERP's list footer:
 * "Rows per page", the range shown and ‹ ›. Nothing is drawn when every row
 * fits on the smallest page. */

export const PAGE_SIZES = [10, 20, 50, 100];

type TablePagerProps = {
  page: number;
  pageSize: number;
  total: number;
  onPage: (page: number) => void;
  onPageSize: (size: number) => void;
};

export function TablePager({ page, pageSize, total, onPage, onPageSize }: TablePagerProps) {
  const pages = Math.max(1, Math.ceil(total / pageSize));
  if (total <= PAGE_SIZES[0]) return null;
  const from = (page - 1) * pageSize + 1;
  const to = Math.min(page * pageSize, total);
  return (
    <div className="sa-pager">
      <div className="sa-pager-size">
        <span>Rows per page</span>
        <Select
          ariaLabel="Rows per page"
          value={String(pageSize)}
          onChange={(v) => onPageSize(Number(v))}
          options={PAGE_SIZES.map((n) => ({ value: String(n), label: String(n) }))}
        />
      </div>
      <div className="sa-pager-nav">
        <span>
          {from}–{to} of {total}
        </span>
        <button type="button" className="sa-pager-btn" disabled={page <= 1} onClick={() => onPage(page - 1)} aria-label="Previous page">
          ‹
        </button>
        <span>
          Page {page} of {pages}
        </span>
        <button type="button" className="sa-pager-btn" disabled={page >= pages} onClick={() => onPage(page + 1)} aria-label="Next page">
          ›
        </button>
      </div>
    </div>
  );
}
