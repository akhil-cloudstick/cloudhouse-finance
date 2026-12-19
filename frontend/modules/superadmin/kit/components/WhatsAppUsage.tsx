import { useCallback, useEffect, useState } from "react";
import { Seg } from "./Seg";
import { Select } from "./Select";
import { Stat } from "./Stat";
import { ConsoleModal, ModalFoot } from "./ConsoleModal";
import { ReasonField } from "./ReasonField";
import { WhatsAppRatesModal } from "./WhatsAppRatesModal";
import { WhatsAppTemplatesModal } from "./WhatsAppTemplates";
import { MONTHS, count, inr, modeLabel, periodLabel, thisMonth } from "../common/whatsapp";
import type { WaPeriod, WaRates, WaUsageReport, WhatsAppAdapter } from "../types/whatsapp-types";
import "../styles/whatsapp.css";

/* The product's WhatsApp usage: every business's messages for a month or a year — sent, free, to invoice, what we
 * paid Meta and the amount to invoice — with the product's rates and the switch of businesses to Meta. A row opens
 * that business. */

type Props = {
  adapter: WhatsAppAdapter;
  onOpenBusiness?: (businessId: number) => void;
};

const errText = (err: unknown) => (err instanceof Error ? err.message : "Something went wrong.");

/** Month / Year, the month and the year: the period picker every WhatsApp screen uses. */
export function WaPeriodPicker({ value, onChange }: { value: WaPeriod; onChange: (p: WaPeriod) => void }) {
  const now = new Date().getFullYear();
  const years = Array.from({ length: Math.max(1, now - 2025 + 1) }, (_, i) => now - i);
  return (
    <>
      <Seg
        value={value.period}
        options={[["month", "Monthly"], ["year", "Yearly"]]}
        onChange={(v) => onChange({ ...value, period: v as WaPeriod["period"] })}
      />
      {value.period === "month" && (
        <Select
          ariaLabel="Month"
          value={String(value.month)}
          onChange={(v) => onChange({ ...value, month: Number(v) })}
          options={MONTHS.map((m, i) => ({ value: String(i + 1), label: m }))}
        />
      )}
      <Select ariaLabel="Year" value={String(value.year)} onChange={(v) => onChange({ ...value, year: Number(v) })} options={years.map((y) => ({ value: String(y), label: String(y) }))} />
    </>
  );
}

export function WhatsAppUsage({ adapter, onOpenBusiness }: Props) {
  const [period, setPeriod] = useState<WaPeriod>(thisMonth);
  const [report, setReport] = useState<WaUsageReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [rates, setRates] = useState<WaRates | null>(null);
  const [moving, setMoving] = useState(false);
  const [showTemplates, setShowTemplates] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setReport(await adapter.usage(period));
    } catch (err) {
      setError(errText(err));
    } finally {
      setLoading(false);
    }
  }, [adapter, period]);

  useEffect(() => {
    load();
  }, [load]);

  const openRates = async () => {
    try {
      setRates(await adapter.rates());
    } catch (err) {
      setError(errText(err));
    }
  };

  const t = report?.total;
  return (
    <div className="sa-wa">
      <div className="sa-wa-bar">
        <WaPeriodPicker value={period} onChange={setPeriod} />
        <span className="sa-foot-spacer" />
        <button type="button" className="sa-btn" onClick={() => setShowTemplates(true)}>
          Templates
        </button>
        <button type="button" className="sa-btn" onClick={openRates}>
          Rates
        </button>
        {adapter.canManageProduct && (
          <button type="button" className="sa-btn" onClick={() => setMoving(true)}>
            Move businesses to Meta
          </button>
        )}
      </div>

      {error && <p className="sa-error">{error}</p>}

      <div className="sa-cards">
        <Stat label={`Messages sent · ${periodLabel(period)}`} value={count(t?.sent ?? 0)} />
        <Stat label="Free messages given" value={count(t?.free ?? 0)} />
        <Stat label="Messages to invoice" value={count(t?.to_invoice ?? 0)} />
        <Stat label="We paid Meta" value={inr(t?.meta_cost ?? 0)} />
        <Stat label="To invoice" value={inr(t?.amount ?? 0)} />
      </div>

      <div className="sa-table-wrap sa-table-wrap-fit" style={{ maxHeight: "none" }}>
        <table className="sa-table">
          <thead>
            <tr>
              <th>Business</th>
              <th>Number</th>
              <th className="num">Sent</th>
              <th className="num">Free</th>
              <th className="num">To invoice</th>
              <th className="num">We paid Meta</th>
              <th className="num">Amount</th>
              <th className="num">Failed</th>
            </tr>
          </thead>
          <tbody>
            {loading && !report ? (
              <tr>
                <td colSpan={8} className="sa-empty">Loading…</td>
              </tr>
            ) : !report || report.items.length === 0 ? (
              <tr>
                <td colSpan={8} className="sa-empty">No WhatsApp messages in {periodLabel(period)}.</td>
              </tr>
            ) : (
              report.items.map((u) => (
                <tr
                  key={u.business_id}
                  className={onOpenBusiness ? "sa-wa-row" : undefined}
                  tabIndex={onOpenBusiness ? 0 : undefined}
                  onClick={() => onOpenBusiness?.(u.business_id)}
                  onKeyDown={(e) => {
                    if (onOpenBusiness && (e.key === "Enter" || e.key === " ")) {
                      e.preventDefault();
                      onOpenBusiness(u.business_id);
                    }
                  }}
                >
                  <td>{u.name || `#${u.business_id}`}</td>
                  <td>
                    <span className={`sa-chip ${u.mode === "shared" ? "tag" : "sa-wa-chip-warn"}`}>{modeLabel(u.mode)}</span>
                  </td>
                  <td className="num">{count(u.sent)}</td>
                  <td className="num">{count(u.free)}</td>
                  <td className="num">{count(u.to_invoice)}</td>
                  <td className="num">{inr(u.meta_cost)}</td>
                  <td className="num">{inr(u.amount)}</td>
                  <td className="num">{u.failed ? count(u.failed) : "—"}</td>
                </tr>
              ))
            )}
          </tbody>
          {report && report.items.length > 0 && t && (
            <tfoot>
              <tr>
                <td>Total</td>
                <td />
                <td className="num">{count(t.sent)}</td>
                <td className="num">{count(t.free)}</td>
                <td className="num">{count(t.to_invoice)}</td>
                <td className="num">{inr(t.meta_cost)}</td>
                <td className="num">{inr(t.amount)}</td>
                <td className="num">{t.failed ? count(t.failed) : "—"}</td>
              </tr>
            </tfoot>
          )}
        </table>
      </div>

      {rates && (
        <WhatsAppRatesModal rates={rates} canEdit={adapter.canManageProduct} save={adapter.saveRates} onClose={() => setRates(null)} onDone={load} />
      )}
      {showTemplates && <WhatsAppTemplatesModal adapter={adapter} onClose={() => setShowTemplates(false)} />}
      {moving && <MoveToMetaModal adapter={adapter} onClose={() => setMoving(false)} onDone={load} />}
    </div>
  );
}

/** Switches every business to Meta (or back to QR / automatic), in one step. */
function MoveToMetaModal({ adapter, onClose, onDone }: { adapter: WhatsAppAdapter; onClose: () => void; onDone: () => void }) {
  const [via, setVia] = useState<"meta" | "qr" | "auto">("meta");
  const [reason, setReason] = useState("");
  const [reasonError, setReasonError] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<number | null>(null);

  async function submit() {
    if (done !== null) return onClose();
    if (!reason.trim()) return setReasonError("A reason is required.");
    setPending(true);
    setError(null);
    try {
      const r = await adapter.moveToMeta({ all: true, send_via: via }, reason.trim());
      setDone(r.changed);
      onDone();
    } catch (err) {
      setError(errText(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <ConsoleModal
      title="Move businesses to Meta"
      onClose={onClose}
      onSubmit={submit}
      foot={
        done !== null ? (
          <>
            <span className="sa-foot-spacer" />
            <button type="submit" className="sa-btn primary">Close</button>
          </>
        ) : (
          <ModalFoot onCancel={onClose} label="Move all businesses" pending={pending} />
        )
      }
    >
      <div className="sa-modal-body">
        {done !== null ? (
          <p className="sa-modal-note">{count(done)} businesses changed.</p>
        ) : (
          <>
            <div className="sa-field">
              <label>Send WhatsApp through</label>
              <Seg value={via} options={[["meta", "Meta"], ["auto", "Auto"], ["qr", "QR (old)"]]} onChange={(v) => setVia(v as typeof via)} />
            </div>
            <ReasonField value={reason} onChange={(v) => { setReason(v); setReasonError(""); }} required error={reasonError} />
            {error && <p className="sa-error">{error}</p>}
          </>
        )}
      </div>
    </ConsoleModal>
  );
}
