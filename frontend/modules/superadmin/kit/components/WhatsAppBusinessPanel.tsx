import { useCallback, useEffect, useState } from "react";
import { Seg } from "./Seg";
import { Stat } from "./Stat";
import { TablePager } from "./TablePager";
import { ConsoleModal, ModalFoot } from "./ConsoleModal";
import { ReasonField } from "./ReasonField";
import { WaPeriodPicker } from "./WhatsAppUsage";
import { MONTHS, count, eventLabel, inr, modeLabel, periodLabel, sendViaLabel, thisMonth } from "../common/whatsapp";
import type { WaBusiness, WaLogPage, WaPeriod, WaSettings, WaSettingsInput, WhatsAppAdapter } from "../types/whatsapp-types";
import "../styles/whatsapp.css";

/* One business's WhatsApp in the console: how it sends (number, quality, daily limit, queue), what super admin set
 * for it (own number allowed, free messages, price, fee, Meta or QR), its usage by type and by month, its templates
 * and its message log. */

type Props = {
  adapter: WhatsAppAdapter;
  businessId: number;
  name: string;
};

const errText = (err: unknown) => (err instanceof Error ? err.message : "Something went wrong.");

const qualityChip = (q: string) => {
  const v = (q || "").toUpperCase();
  if (v === "GREEN" || v === "HIGH") return "sa-wa-chip-ok";
  if (v === "YELLOW" || v === "MEDIUM") return "sa-wa-chip-warn";
  if (v === "RED" || v === "LOW") return "sa-wa-chip-bad";
  return "tag";
};

const statusChip = (s: string) => {
  const v = (s || "").toLowerCase();
  if (v === "approved" || v === "delivered" || v === "read" || v === "sent" || v === "received") return "sa-wa-chip-ok";
  if (v === "pending" || v === "queued" || v === "held" || v === "sending" || v === "in_appeal") return "sa-wa-chip-warn";
  if (v === "rejected" || v === "failed" || v === "paused" || v === "disabled") return "sa-wa-chip-bad";
  return "tag";
};

const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" }) : "—");

export function WhatsAppBusinessPanel({ adapter, businessId, name }: Props) {
  const [period, setPeriod] = useState<WaPeriod>(thisMonth);
  const [data, setData] = useState<WaBusiness | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);

  const load = useCallback(async () => {
    setError(null);
    try {
      setData(await adapter.business(businessId, period));
    } catch (err) {
      setError(errText(err));
    }
  }, [adapter, businessId, period]);

  useEffect(() => {
    load();
  }, [load]);

  if (error && !data) return <p className="sa-error">{error}</p>;
  if (!data) return <p className="sa-empty">Loading…</p>;

  const o = data.overview;
  const u = data.usage;
  const st = o.settings;
  const own = o.number.mode === "own";
  const maxType = Math.max(1, ...u.by_type.map((t) => t.sent));

  return (
    <div className="sa-wa">
      {error && <p className="sa-error">{error}</p>}

      <div className="sa-wa-bar">
        <WaPeriodPicker value={period} onChange={setPeriod} />
      </div>

      <div className="sa-cards">
        <Stat label={`Messages sent · ${periodLabel(period)}`} value={count(u.sent)} />
        <Stat label="Free used" value={count(u.free)} sub={period.period === "month" ? `of ${count(u.free_per_month)} a month` : undefined} />
        <Stat label="Messages to invoice" value={count(u.to_invoice)} />
        <Stat label="To invoice" value={inr(u.amount)} />
      </div>

      <div className="sa-detail-grid">
        <div className="sa-panel">
          <h3>Sending</h3>
          <dl className="sa-kv">
            <dt>Sends through</dt>
            <dd>{o.send_on ? sendViaLabel(o.send_via) : "QR (Meta switched off for this product)"}</dd>
            <dt>Number</dt>
            <dd>
              {modeLabel(o.number.mode)}
              {o.number.display_phone ? ` · ${o.number.display_phone}` : ""}
            </dd>
            {own && (
              <>
                <dt>Display name</dt>
                <dd>
                  {o.number.display_name || "—"} {o.number.name_status && <span className={`sa-chip ${statusChip(o.number.name_status)}`}>{o.number.name_status.toLowerCase()}</span>}
                </dd>
              </>
            )}
            <dt>Quality</dt>
            <dd>{o.number.quality ? <span className={`sa-chip ${qualityChip(o.number.quality)}`}>{o.number.quality.toLowerCase()}</span> : "—"}</dd>
            <dt>Daily limit</dt>
            <dd>
              {count(o.number.used_today)} of {o.number.daily_limit ? count(o.number.daily_limit) : "unlimited"} customers today
            </dd>
            <dt>Waiting</dt>
            <dd>
              {count(o.queued)} queued · {count(o.held)} held for a reply
            </dd>
          </dl>
        </div>

        <div className="sa-panel">
          <div className="sa-panel-head">
            <h3>Settings</h3>
            {adapter.canEditBusiness && (
              <button type="button" className="sa-btn" onClick={() => setEditing(true)}>
                Edit
              </button>
            )}
          </div>
          <dl className="sa-kv">
            <dt>Own number</dt>
            <dd>{st.own_number_allowed ? "Allowed" : "Not allowed"}</dd>
            <dt>Free messages a month</dt>
            <dd>
              {count(st.free_per_month)}
              {st.free_default ? " (default)" : ""}
            </dd>
            <dt>Price per message</dt>
            <dd>
              {inr(u.price)}
              {st.price === null ? " (default)" : ""}
            </dd>
            <dt>Fee per message, own number</dt>
            <dd>
              {inr(u.fee)}
              {st.fee === null ? " (default)" : ""}
            </dd>
            <dt>Send through</dt>
            <dd>{sendViaLabel(st.send_via)}</dd>
          </dl>
        </div>
      </div>

      <div className="sa-detail-grid">
        <div className="sa-panel">
          <h3>By message type · {periodLabel(period)}</h3>
          {u.by_type.length === 0 ? (
            <p className="sa-empty">No messages.</p>
          ) : (
            <div className="sa-wa-bars">
              {u.by_type.map((t) => (
                <FragmentRow key={t.event || "other"} label={eventLabel(t.event)} width={(t.sent / maxType) * 100} value={count(t.sent)} />
              ))}
            </div>
          )}
        </div>

        <div className="sa-panel">
          <h3>By month · {period.year}</h3>
          <table className="sa-table sa-table-compact">
            <thead>
              <tr>
                <th>Month</th>
                <th className="num">Sent</th>
                <th className="num">Free</th>
                <th className="num">To invoice</th>
                <th className="num">Amount</th>
              </tr>
            </thead>
            <tbody>
              {u.by_month.map((m) => (
                <tr key={m.month}>
                  <td>{MONTHS[m.month - 1]}</td>
                  <td className="num">{count(m.sent)}</td>
                  <td className="num">{count(m.free)}</td>
                  <td className="num">{count(m.to_invoice)}</td>
                  <td className="num">{inr(m.amount)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="sa-panel">
        <h3>Templates</h3>
        {o.templates.length === 0 ? (
          <p className="sa-empty">No templates yet.</p>
        ) : (
          <table className="sa-table sa-table-compact">
            <thead>
              <tr>
                <th>Message</th>
                <th>Type</th>
                <th>Status</th>
              </tr>
            </thead>
            <tbody>
              {o.templates.map((t) => (
                <tr key={`${t.name}:${t.language}`}>
                  <td>{eventLabel(t.event)}</td>
                  <td>{(t.category || "").toLowerCase()}</td>
                  <td>
                    <span className={`sa-chip ${statusChip(t.status)}`} title={t.reason || undefined}>
                      {(t.status || "").toLowerCase()}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <MessageLog adapter={adapter} businessId={businessId} />

      {editing && (
        <SettingsModal
          name={name}
          settings={st}
          price={u.price}
          fee={u.fee}
          save={async (input, reason) => setData(await adapter.saveBusiness(businessId, input, reason))}
          onClose={() => setEditing(false)}
        />
      )}
    </div>
  );
}

function FragmentRow({ label, width, value }: { label: string; width: number; value: string }) {
  return (
    <>
      <span>{label}</span>
      <i style={{ width: `${width}%` }} />
      <span className="num">{value}</span>
    </>
  );
}

function MessageLog({ adapter, businessId }: { adapter: WhatsAppAdapter; businessId: number }) {
  const [page, setPage] = useState(1);
  const [limit, setLimit] = useState(20);
  const [direction, setDirection] = useState<"" | "in" | "out">("");
  const [phone, setPhone] = useState("");
  const [log, setLog] = useState<WaLogPage | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let live = true;
    const t = setTimeout(() => {
      adapter
        .messages(businessId, { page, limit, direction, phone: phone.trim() })
        .then((r) => live && setLog(r))
        .catch((err) => live && setError(errText(err)));
    }, 250);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [adapter, businessId, page, limit, direction, phone]);

  return (
    <div className="sa-panel">
      <h3>Messages</h3>
      <div className="sa-wa-filters">
        <Seg value={direction} options={[["", "All"], ["out", "Sent"], ["in", "Replies"]]} onChange={(v) => { setDirection(v as typeof direction); setPage(1); }} />
        <input type="search" placeholder="Phone" aria-label="Phone" value={phone} onChange={(e) => { setPhone(e.target.value); setPage(1); }} />
      </div>
      {error && <p className="sa-error">{error}</p>}
      <div className="sa-table-wrap sa-table-wrap-fit" style={{ maxHeight: "none" }}>
        <table className="sa-table sa-table-compact">
          <thead>
            <tr>
              <th>When</th>
              <th>Phone</th>
              <th>Type</th>
              <th>Message</th>
              <th>Status</th>
              <th className="num">Meta cost</th>
            </tr>
          </thead>
          <tbody>
            {!log ? (
              <tr>
                <td colSpan={6} className="sa-empty">Loading…</td>
              </tr>
            ) : log.items.length === 0 ? (
              <tr>
                <td colSpan={6} className="sa-empty">No messages.</td>
              </tr>
            ) : (
              log.items.map((m) => (
                <tr key={m.id}>
                  <td>{when(m.sent_at || m.created_at)}</td>
                  <td>{m.phone}</td>
                  <td>{m.direction === "in" ? "Reply" : eventLabel(m.event)}</td>
                  <td>
                    <div className="sa-wa-body">{m.body || m.template || "—"}</div>
                  </td>
                  <td>
                    <span className={`sa-chip ${statusChip(m.status)}`} title={m.error || undefined}>
                      {m.status}
                    </span>
                  </td>
                  <td className="num">{m.billable ? inr(m.meta_cost) : "—"}</td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
      {log && <TablePager page={page} pageSize={limit} total={log.total} onPage={setPage} onPageSize={(n) => { setLimit(n); setPage(1); }} />}
    </div>
  );
}

type SettingsModalProps = {
  name: string;
  settings: WaSettings;
  price: number;
  fee: number;
  save: (input: WaSettingsInput, reason: string) => Promise<unknown>;
  onClose: () => void;
};

function SettingsModal({ name, settings, price, fee, save, onClose }: SettingsModalProps) {
  const [own, setOwn] = useState(settings.own_number_allowed);
  const [freeDefault, setFreeDefault] = useState(settings.free_default);
  const [free, setFree] = useState(String(settings.free_per_month));
  const [priceDefault, setPriceDefault] = useState(settings.price === null);
  const [priceV, setPriceV] = useState(String(price));
  const [feeDefault, setFeeDefault] = useState(settings.fee === null);
  const [feeV, setFeeV] = useState(String(fee));
  const [via, setVia] = useState<"meta" | "qr" | "auto">(settings.send_via === "meta" ? "meta" : settings.send_via === "qr" ? "qr" : "auto");
  const [reason, setReason] = useState("");
  const [reasonError, setReasonError] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function submit() {
    setError(null);
    const input: WaSettingsInput = {};
    if (own !== settings.own_number_allowed) input.own_number_allowed = own;
    if (freeDefault !== settings.free_default || (!freeDefault && Number(free) !== settings.free_per_month)) {
      const n = Number(free);
      if (!freeDefault && (!Number.isInteger(n) || n < 0)) return setError("Free messages: enter a whole number.");
      input.free_per_month = freeDefault ? -1 : n;
    }
    const money = (isDefault: boolean, raw: string, saved: number | null, label: string): number | undefined | string => {
      if (isDefault) return saved === null ? undefined : -1;
      const n = Number(raw);
      if (raw.trim() === "" || !Number.isFinite(n) || n < 0) return `${label}: enter a valid amount.`;
      return saved !== null && saved === n ? undefined : n;
    };
    const p = money(priceDefault, priceV, settings.price, "Price");
    const f = money(feeDefault, feeV, settings.fee, "Fee");
    if (typeof p === "string") return setError(p);
    if (typeof f === "string") return setError(f);
    if (p !== undefined) input.price = p;
    if (f !== undefined) input.fee = f;
    const savedVia = settings.send_via === "" ? "auto" : settings.send_via;
    if (via !== savedVia) input.send_via = via;
    if (Object.keys(input).length === 0) return onClose();
    if (!reason.trim()) return setReasonError("A reason is required.");
    setPending(true);
    try {
      await save(input, reason.trim());
      onClose();
    } catch (err) {
      setError(errText(err));
    } finally {
      setPending(false);
    }
  }

  const amount = (label: string, isDefault: boolean, setDefault: (v: boolean) => void, value: string, setValue: (v: string) => void, id: string) => (
    <div className="sa-field">
      <label htmlFor={id}>{label}</label>
      <label className="sa-check">
        <input type="checkbox" checked={isDefault} onChange={(e) => setDefault(e.target.checked)} />
        <span>Use the product default</span>
      </label>
      {!isDefault && <input id={id} type="number" inputMode="decimal" min={0} step="0.0001" value={value} onChange={(e) => setValue(e.target.value)} />}
    </div>
  );

  return (
    <ConsoleModal title={`WhatsApp — ${name}`} onClose={onClose} onSubmit={submit} foot={<ModalFoot onCancel={onClose} label="Save" pending={pending} />}>
      <div className="sa-modal-body">
        <label className="sa-check">
          <input type="checkbox" checked={own} onChange={(e) => setOwn(e.target.checked)} />
          <span>Allow its own WhatsApp number</span>
        </label>
        <div className="sa-field">
          <label htmlFor="wa-free">Free messages a month</label>
          <label className="sa-check">
            <input type="checkbox" checked={freeDefault} onChange={(e) => setFreeDefault(e.target.checked)} />
            <span>Use the product default</span>
          </label>
          {!freeDefault && <input id="wa-free" type="number" inputMode="numeric" min={0} step="1" value={free} onChange={(e) => setFree(e.target.value)} />}
        </div>
        {amount("Price per message, shared number (₹)", priceDefault, setPriceDefault, priceV, setPriceV, "wa-price")}
        {amount("Fee per message, own number (₹)", feeDefault, setFeeDefault, feeV, setFeeV, "wa-fee")}
        <div className="sa-field">
          <label>Send WhatsApp through</label>
          <Seg value={via} options={[["meta", "Meta"], ["auto", "Auto"], ["qr", "QR (old)"]]} onChange={(v) => setVia(v as typeof via)} />
        </div>
        <ReasonField value={reason} onChange={(v) => { setReason(v); setReasonError(""); }} required error={reasonError} />
        {error && <p className="sa-error">{error}</p>}
      </div>
    </ConsoleModal>
  );
}
