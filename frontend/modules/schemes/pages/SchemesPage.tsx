"use client";

import { usePersistedState } from "@/common/hooks/use-persisted-state";
import { useErrorToast } from "@/common/hooks/use-error-toast";
import { useCallback, useEffect, useRef, useState } from "react";
import { useModal } from "@/common/components/ModalProvider";
import { useToast } from "@/common/components/ToastProvider";
import { Icon } from "@/common/components/Icon";
import { TableSearch } from "@/common/components/ui/TableSearch";
import { SchemeModalContent, SCHEME_METHODS } from "@/modules/schemes/components/SchemeModalContent";
import { SchemeStatementModalContent } from "@/modules/schemes/components/SchemeStatementModalContent";
import { ConfirmModalContent } from "@/common/components/modals/ConfirmModalContent";
import { FilterPanel, type FilterCategory, type FilterValue } from "@/common/components/ui/FilterPanel";
import { deleteScheme, listSchemesPage } from "@/modules/schemes/services/schemeService";
import { type SchemeView } from "@/modules/schemes/types/scheme-types";
import { useAuth } from "@/common/providers/AuthProvider";
import { useIsSmallScreen } from "@/common/utils/responsive";

// Schemes per request; scrolling to the end of the grid fetches the next batch.
const SCHEMES_PAGE_SIZE = 10;

/* Ported from legacy/app.js's `renderSchemes()` (legacy/app.js:1222-1244).
 * Loads real data from the Go backend (`GET /api/v1/schemes`) instead of
 * the localStorage mock store. */
export function SchemesPage() {
  const { openModal } = useModal();
  // Every action here is hidden, not disabled, when the role lacks its
  // permission — see Customers.tsx.
  const { can } = useAuth();
  const smallScreen = useIsSmallScreen();
  const canCreateSchemes = can("Scheme_Management", "can_create_scheme");
  const canUpdateSchemes = can("Scheme_Management", "can_update_scheme");
  const canDeleteSchemes = can("Scheme_Management", "can_delete_scheme");
  const toast = useToast();
  // The statement lists the scheme's loans and is a download.
  const canDownloadStatement = can("Loan_Management", "can_view_loan_module") && can("Ledger_Export", "can_export_ledger");
  const [schemes, setSchemes] = useState<SchemeView[] | null>(null);
  const [error, setError] = useState("");

  const [q, setQ] = usePersistedState("schemes:q", "");
  const [methods, setMethods] = usePersistedState<string[]>("schemes:methods", []);
  const [statuses, setStatuses] = usePersistedState<string[]>("schemes:status", []);
  // Both Active and Inactive picked is the same as no status filter.
  const status = statuses.length === 1 ? statuses[0] : undefined;

  const filterCategories: FilterCategory[] = [
    {
      key: "method", label: "Interest Method", kind: "static", searchHint: "Searches: interest calculation method",
      options: SCHEME_METHODS.map((m) => ({ value: m, label: m })),
    },
    {
      key: "status", label: "Status", kind: "static",
      options: [{ value: "Active", label: "Active" }, { value: "Inactive", label: "Inactive" }],
    },
  ];
  const filterValue: FilterValue = { method: methods, status: statuses };

  // Backend search: re-queried (debounced) on every search/filter change, and
  // paged — the next batch loads as the grid is scrolled to its end. A stale
  // response never overwrites a newer one.
  const loadSeq = useRef(0);
  const pageRef = useRef(0);
  const [hasMore, setHasMore] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const sentinelRef = useRef<HTMLDivElement>(null);

  const load = useCallback(async () => {
    const seq = ++loadSeq.current;
    try {
      const res = await listSchemesPage({ q: q.trim() || undefined, methods, status }, 0, SCHEMES_PAGE_SIZE);
      if (seq !== loadSeq.current) return;
      pageRef.current = 0;
      setSchemes(res.items);
      setHasMore(res.hasMore);
      setError("");
    } catch (e) {
      if (seq !== loadSeq.current) return;
      setError(e instanceof Error ? e.message : "Failed to load schemes.");
    }
  }, [q, methods, status]);

  const loadMore = useCallback(async () => {
    const seq = loadSeq.current;
    setLoadingMore(true);
    try {
      const res = await listSchemesPage({ q: q.trim() || undefined, methods, status }, pageRef.current + 1, SCHEMES_PAGE_SIZE);
      if (seq !== loadSeq.current) return;
      pageRef.current += 1;
      setSchemes((prev) => [...(prev || []), ...res.items]);
      setHasMore(res.hasMore);
    } catch {
      if (seq === loadSeq.current) setHasMore(false);
    } finally {
      setLoadingMore(false);
    }
  }, [q, methods, status]);

  useEffect(() => {
    const handle = setTimeout(load, 300);
    return () => clearTimeout(handle);
  }, [load]);

  useEffect(() => {
    const el = sentinelRef.current;
    if (!el || !hasMore || loadingMore) return;
    const obs = new IntersectionObserver((entries) => { if (entries[0]?.isIntersecting) loadMore(); }, { rootMargin: "200px" });
    obs.observe(el);
    return () => obs.disconnect();
  }, [hasMore, loadingMore, loadMore, schemes]);

  function onSaved() {
    load();
  }

  // Permanent delete — the backend refuses (409) while any loan or loan
  // draft still uses the scheme, and that message shows inside the modal.
  function onDelete(s: SchemeView) {
    openModal(
      <ConfirmModalContent
        title="Delete Scheme"
        confirmLabel="Delete"
        busyLabel="Deleting…"
        onConfirm={async () => {
          await deleteScheme(s.id);
          toast(`Scheme "${s.name}" deleted`);
          load();
        }}
      >
        <p style={{ fontSize: 13.5, margin: 0 }}>
          Permanently delete scheme &quot;{s.name}&quot; ({s.code})? This cannot be undone.
        </p>
      </ConfirmModalContent>
    );
  }

  useErrorToast(error);
  return (
    <>
      <div className="page-h" >
        <div><h1>Loan Schemes</h1><p>Interest rates, tenure, LTV and calculation rules per scheme</p></div>
        <div className="sp" />
        <TableSearch value={q} onChange={setQ} placeholder="Search scheme, rate, LTV, duration…" searches="scheme name, scheme code, interest rate %, LTV %, duration (months)" />
        {canCreateSchemes && <button className="btn" onClick={() => openModal(<SchemeModalContent onSaved={onSaved} />)}><Icon name="plus" /> New Scheme</button>}
      </div>
      {/* Explicit small-screen margin (matches Loans.tsx's own hr override)
       * — .page-h's negative marginTop above pulls the header block up
       * toward the top of the page on small/short (useIsSmallScreen)
       * windows, which was leaving this rule reading as missing since it
       * collapsed almost flush against the header instead of showing as a
       * clearly separate divider line. */}
      <hr className="gold-rule" style={smallScreen ? { margin: "4px 0 18px" } : undefined} />
      {/* Schemes are cards, not a table, so the filter sits in a toolbar row
       * directly above the card grid rather than in the page title. */}
      <div className="filter-row-right" style={{ marginBottom: 14 }}>
        <FilterPanel
          categories={filterCategories}
          value={filterValue}
          onChange={(next) => {
            setMethods(Array.isArray(next.method) ? next.method : []);
            setStatuses(Array.isArray(next.status) ? next.status : []);
          }}
          hideChips
          hideClearAll
          size="md"
        />
      </div>
      {!error && schemes === null && (
        <p style={{ color: "var(--muted)", fontSize: 13.5 }}>Loading schemes…</p>
      )}
      {schemes !== null && schemes.length === 0 && !error && (
        <p style={{ color: "var(--muted)", fontSize: 13.5 }}>
          {q.trim() || methods.length || statuses.length ? "No schemes match your search." : "No loan schemes yet. Click \"New Scheme\" to create one."}
        </p>
      )}
      {/* Fixed 300px columns (auto-fill, not auto-fill/minmax's usual
       * "stretch to fill" 1fr) — a hardcoded repeat(5,...) never reflowed
       * at any width, so on anything narrower than a very wide desktop the
       * cards just kept shrinking (and their fixed-height/overflow:hidden
       * content clipping) instead of wrapping to fewer per row. A plain
       * 1fr fixed that but let each card's own width still stretch/shrink
       * with the container, changing size across screens instead of
       * staying constant. A flat 300px column, repeated with auto-fill,
       * keeps every card exactly the same size everywhere — 300px is
       * simply as many columns as actually fit, wrapping the rest onto the
       * next row instead of resizing anything (same pattern used on the
       * Roles & Permissions grid, so both pages' cards match). */}
      <div className="grid schemes-grid" style={{ gridTemplateColumns: smallScreen ? "repeat(4, 1fr)" : "repeat(auto-fill,minmax(300px,1fr))" }}>
        {(schemes || []).map((s) => (
          <div className="card gtop" key={s.id} style={{ minHeight: smallScreen ? 190 : 300 }}>
            <div className="hd" style={smallScreen ? { padding: "8px 12px 6px" } : undefined}>
              <div>
                <h3>{s.name}</h3>
                <span style={{ fontSize: 11.5, color: "var(--muted)" }}>{s.code}</span>
              </div>
              <div className="sp" />
              {s.active ? <span className="chip green">Active</span> : <span className="chip gray">Inactive</span>}
            </div>
            <div className="bd" style={smallScreen ? { padding: "8px 12px" } : undefined}>
              <div className="kv scheme-kv" style={{ gridTemplateColumns: "1fr 1fr", gap: smallScreen ? "6px 12px" : undefined }}>
                <div className="i"><div className="k">Interest</div><div className="v" style={{ color: "var(--gold-deep)", fontWeight: 600 }}>{s.rateTiers.length > 1 ? `${s.rateTiers[0].rate}% → ${s.rateTiers[s.rateTiers.length - 1].rate}% p.a.` : `${s.rate}% p.a.`}</div></div>
                <div className="i"><div className="k">Duration</div><div className="v">{s.durationMonths} months</div></div>
                {s.eligibilityMethod === "fixed_amount"
                  ? <div className="i"><div className="k">Fixed rate</div><div className="v">₹{s.fixedRatePerGram.toLocaleString("en-IN")} / g</div></div>
                  : <div className="i"><div className="k">LTV</div><div className="v">{s.ltvBased ? `${s.ltv}%` : "Not based on LTV"}</div></div>}
                <div className="i"><div className="k">Method</div><div className="v">{s.method || "—"}</div></div>
                <div className="i"><div className="k">Penal Charges</div><div className="v" style={{ color: "var(--red)", fontWeight: 600 }}>{s.penal}% p.a.</div></div>
                {(() => {
                  // A scheme saved before Additional Charges existed may still carry its old single Service
                  // Charge in the legacy fields (until its own business re-saves it) — fold it in here too, so
                  // the card always shows one unified "Additional Charges" line.
                  const legacy = s.serviceChargeType && s.serviceChargeType !== "None"
                    ? [{ label: "Service Charge", type: s.serviceChargeType, value: s.serviceChargeValue, mode: s.serviceChargeMode }]
                    : [];
                  const charges = [...legacy, ...(s.additionalCharges || [])];
                  if (!charges.length) return null;
                  const detail = charges.map((c) => `${c.label}: ${c.type === "Flat" ? `₹${c.value}` : `${c.value}%`} (${c.mode === "AddedToPrincipal" ? "added to principal" : "withheld"})`).join("; ");
                  return (
                    <div className="i" title={detail}><div className="k">Additional Charges</div><div className="v">
                      {charges.length} charge{charges.length > 1 ? "s" : ""}
                    </div></div>
                  );
                })()}
              </div>
              <p title={s.cond || undefined} style={{ fontSize: 12.5, color: "var(--muted)", marginTop: smallScreen ? 4 : 12, borderTop: "1px dashed var(--line)", paddingTop: smallScreen ? 4 : 10, height: smallScreen ? 28 : 60, overflow: "hidden", overflowWrap: "anywhere", cursor: s.cond ? "help" : undefined, display: "-webkit-box", WebkitBoxOrient: "vertical", WebkitLineClamp: smallScreen ? 1 : 3 }}>{s.cond || "—"}</p>
            </div>
            <div className="ft" style={{ display: "flex", gap: 8, padding: smallScreen ? "6px 12px" : undefined }}>
              {canDownloadStatement && <a href="#" onClick={(e) => { e.preventDefault(); openModal(<SchemeStatementModalContent scheme={s} />, true); }}>Download Statement</a>}
              <span style={{ flex: 1 }} />
              {canUpdateSchemes && <a href="#" onClick={(e) => { e.preventDefault(); openModal(<SchemeModalContent scheme={s} onSaved={onSaved} />); }}>Edit</a>}
              {canDeleteSchemes && <a href="#" style={{ color: "var(--red)" }} onClick={(e) => { e.preventDefault(); onDelete(s); }}>Delete</a>}
            </div>
          </div>
        ))}
      </div>
      <div ref={sentinelRef} style={{ minHeight: 1 }} />
      {loadingMore && <p style={{ color: "var(--muted)", fontSize: 13, textAlign: "center" }}>Loading more schemes…</p>}
    </>
  );
}
