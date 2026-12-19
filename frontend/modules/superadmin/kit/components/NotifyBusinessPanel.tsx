import { useCallback, useEffect, useState } from "react";
import { Seg } from "./Seg";
import { Stat } from "./Stat";
import { TablePager } from "./TablePager";
import { ConsoleModal, ModalFoot } from "./ConsoleModal";
import { ReasonField } from "./ReasonField";
import { WaPeriodPicker } from "./WhatsAppUsage";
import { MONTHS, count, eventLabel, inr, periodLabel, thisMonth } from "../common/whatsapp";
import { CHANNELS, channelLabel, shortDate, statusLabel } from "../common/notify";
import type { WaPeriod } from "../types/whatsapp-types";
import type { NotifyAdapter, NtBusiness, NtBusinessRate, NtChannel, NtGroup, NtLogPage, NtRate } from "../types/notify-types";
import "../styles/whatsapp.css";
import "../styles/notify.css";

/* One business's messaging in the console: the channels it may use per message type (allowed by super admin, on by
 * the business), what it sent this period on each channel, its own SMS / email rates, usage by type and by month, and
 * its SMS and email log. */

type Props = {
  adapter: NotifyAdapter;
  businessId: number;
  name: string;
};

const errText = (err: unknown) => (err instanceof Error ? err.message : "Something went wrong.");

const statusChip = (s: string) =>
  s === "sent" ? "sa-wa-chip-ok" : s === "failed" ? "sa-wa-chip-bad" : s === "queued" || s === "sending" ? "sa-wa-chip-warn" : "tag";

export function NotifyBusinessPanel({ adapter, businessId, name }: Props) {
  const [period, setPeriod] = useState<WaPeriod>(thisMonth);
  const [data, setData] = useState<NtBusiness | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [editChannels, setEditChannels] = useState(false);
  const [editRate, setEditRate] = useState<"sms" | "email" | null>(null);
  const [detail, setDetail] = useState<"sms" | "email">("sms");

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

  const { usage } = data;
  const wa = usage.whatsapp;
  const total = (wa?.amount ?? 0) + (usage.sms?.amount ?? 0) + (usage.email?.amount ?? 0);
  const d = usage[detail];
  const maxType = Math.max(1, ...(d?.by_type ?? []).map((t) => t.sent));

  return (
    <div className="sa-wa">
      {error && <p className="sa-error">{error}</p>}

      <div className="sa-wa-bar">
        <WaPeriodPicker value={period} onChange={setPeriod} />
      </div>

      <div className="sa-cards">
        <Stat label={`WhatsApp sent · ${periodLabel(period)}`} value={count(wa?.sent ?? 0)} />
        <Stat label="SMS sent" value={count(usage.sms?.sent ?? 0)} sub={usage.sms ? `${count(usage.sms.units)} parts` : undefined} />
        <Stat label="Emails sent" value={count(usage.email?.sent ?? 0)} />
        <Stat label="To invoice" value={inr(total)} />
      </div>

      <div className="sa-panel">
        <div className="sa-panel-head">
          <h3>Channels</h3>
          {adapter.canEditBusiness && (
            <button type="button" className="sa-btn" onClick={() => setEditChannels(true)}>
              Edit
            </button>
          )}
        </div>
        <table className="sa-table sa-table-compact sa-nt-grid">
          <thead>
            <tr>
              <th>Message</th>
              {CHANNELS.map((c) => (
                <th key={c} className="ch">{channelLabel(c)}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {data.groups.map((g) => (
              <tr key={g.key}>
                <td>{g.label}</td>
                {CHANNELS.map((c) => (
                  <td key={c} className="ch">
                    {!g.allowed.includes(c) ? (
                      <span className="sa-nt-off">—</span>
                    ) : g.enabled.includes(c) ? (
                      <span className="sa-chip sa-wa-chip-ok">On</span>
                    ) : (
                      <span className="sa-chip tag">Off</span>
                    )}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="sa-detail-grid">
        {(["sms", "email"] as const).map((ch) => (
          <RatePanel
            key={ch}
            channel={ch}
            rate={data.rates[ch]}
            fallback={data.default_rates[ch]}
            canEdit={adapter.canEditBusiness}
            onEdit={() => setEditRate(ch)}
            usage={usage[ch]}
            period={period}
          />
        ))}
      </div>

      <div className="sa-wa-bar">
        <Seg value={detail} options={[["sms", "SMS"], ["email", "Email"]]} onChange={(v) => setDetail(v as "sms" | "email")} />
      </div>
      <div className="sa-detail-grid">
        <div className="sa-panel">
          <h3>By message type · {periodLabel(period)}</h3>
          {!d || d.by_type.length === 0 ? (
            <p className="sa-empty">No messages.</p>
          ) : (
            <div className="sa-wa-bars">
              {d.by_type.map((t) => (
                <BarRow key={t.event || "other"} label={eventLabel(t.event)} width={(t.sent / maxType) * 100} value={count(t.sent)} />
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
              {(d?.by_month ?? []).map((m) => (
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

      <MessageLog adapter={adapter} businessId={businessId} />

      {editChannels && (
        <ChannelsModal
          name={name}
          groups={data.groups}
          save={async (allowed, reason) => setData(await adapter.saveAllowed(businessId, allowed, reason))}
          onClose={() => setEditChannels(false)}
        />
      )}
      {editRate && (
        <RateModal
          name={name}
          channel={editRate}
          rate={data.rates[editRate]}
          fallback={data.default_rates[editRate]}
          save={async (r, reason) => setData(await adapter.saveBusinessRate(businessId, r, reason))}
          onClose={() => setEditRate(null)}
        />
      )}
    </div>
  );
}

function BarRow({ label, width, value }: { label: string; width: number; value: string }) {
  return (
    <>
      <span>{label}</span>
      <i style={{ width: `${width}%` }} />
      <span className="num">{value}</span>
    </>
  );
}

function RatePanel({
  channel,
  rate,
  fallback,
  canEdit,
  onEdit,
  usage,
  period,
}: {
  channel: "sms" | "email";
  rate: NtBusinessRate | undefined;
  fallback: NtRate;
  canEdit: boolean;
  onEdit: () => void;
  usage: NtBusiness["usage"]["sms"];
  period: WaPeriod;
}) {
  const free = rate?.free_per_month ?? null;
  const price = rate?.price ?? null;
  return (
    <div className="sa-panel">
      <div className="sa-panel-head">
        <h3>{channelLabel(channel)}</h3>
        {canEdit && (
          <button type="button" className="sa-btn" onClick={onEdit}>
            Edit
          </button>
        )}
      </div>
      <dl className="sa-kv">
        <dt>Free a month</dt>
        <dd>
          {count(free ?? fallback.free_per_month)}
          {free === null ? " (default)" : ""}
        </dd>
        <dt>{channel === "sms" ? "Price per part" : "Price per email"}</dt>
        <dd>
          {inr(price ?? fallback.price)}
          {price === null ? " (default)" : ""}
        </dd>
        <dt>Sent · {periodLabel(period)}</dt>
        <dd>
          {count(usage?.sent ?? 0)}
          {channel === "sms" && usage ? ` · ${count(usage.units)} parts` : ""}
        </dd>
        <dt>Free used</dt>
        <dd>{count(usage?.free ?? 0)}</dd>
        <dt>To invoice</dt>
        <dd>
          {count(usage?.to_invoice ?? 0)} · {inr(usage?.amount ?? 0)}
        </dd>
        <dt>Failed</dt>
        <dd>{count(usage?.failed ?? 0)}</dd>
      </dl>
    </div>
  );
}

function MessageLog({ adapter, businessId }: { adapter: NotifyAdapter; businessId: number }) {
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(20);
  const [channel, setChannel] = useState("");
  const [status, setStatus] = useState("");
  const [search, setSearch] = useState("");
  const [log, setLog] = useState<NtLogPage | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let live = true;
    const t = setTimeout(() => {
      adapter
        .messages(businessId, { page, size, channel, status, search: search.trim() })
        .then((r) => live && setLog(r))
        .catch((err) => live && setError(errText(err)));
    }, 250);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [adapter, businessId, page, size, channel, status, search]);

  return (
    <div className="sa-panel">
      <h3>SMS and email log</h3>
      <div className="sa-wa-filters">
        <Seg value={channel} options={[["", "All"], ["sms", "SMS"], ["email", "Email"]]} onChange={(v) => { setChannel(v); setPage(1); }} />
        <Seg value={status} options={[["", "Any"], ["sent", "Sent"], ["failed", "Failed"], ["queued", "Queued"], ["skipped", "Skipped"]]} onChange={(v) => { setStatus(v); setPage(1); }} />
        <input type="search" placeholder="Phone or email" aria-label="Phone or email" value={search} onChange={(e) => { setSearch(e.target.value); setPage(1); }} />
      </div>
      {error && <p className="sa-error">{error}</p>}
      <div className="sa-table-wrap sa-table-wrap-fit" style={{ maxHeight: "none" }}>
        <table className="sa-table sa-table-compact">
          <thead>
            <tr>
              <th>When</th>
              <th>Channel</th>
              <th>To</th>
              <th>Type</th>
              <th>Message</th>
              <th>Status</th>
              <th className="num">Cost</th>
            </tr>
          </thead>
          <tbody>
            {!log ? (
              <tr>
                <td colSpan={7} className="sa-empty">Loading…</td>
              </tr>
            ) : log.items.length === 0 ? (
              <tr>
                <td colSpan={7} className="sa-empty">No messages.</td>
              </tr>
            ) : (
              log.items.map((m) => (
                <tr key={m.id}>
                  <td>{shortDate(m.sent_at || m.created_at)}</td>
                  <td>{channelLabel(m.channel)}</td>
                  <td>
                    {m.recipient_name ? `${m.recipient_name} · ` : ""}
                    {m.recipient}
                  </td>
                  <td>{eventLabel(m.event)}</td>
                  <td>
                    <div className="sa-wa-body">{m.channel === "email" ? m.subject : m.body || "—"}</div>
                  </td>
                  <td>
                    <span className={`sa-chip ${statusChip(m.status)}`} title={m.error || undefined}>
                      {statusLabel(m.status)}
                    </span>
                  </td>
                  <td className="num">{m.cost ? inr(m.cost) : "—"}</td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
      {log && <TablePager page={page} pageSize={size} total={log.total} onPage={setPage} onPageSize={(n) => { setSize(n); setPage(1); }} />}
    </div>
  );
}

function ChannelsModal({
  name,
  groups,
  save,
  onClose,
}: {
  name: string;
  groups: NtGroup[];
  save: (allowed: Record<string, NtChannel[]>, reason: string) => Promise<unknown>;
  onClose: () => void;
}) {
  const [allowed, setAllowed] = useState<Record<string, NtChannel[]>>(() => Object.fromEntries(groups.map((g) => [g.key, [...g.allowed]])));
  const [reason, setReason] = useState("");
  const [reasonError, setReasonError] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const toggle = (key: string, c: NtChannel) =>
    setAllowed((a) => {
      const cur = a[key] ?? [];
      return { ...a, [key]: cur.includes(c) ? cur.filter((x) => x !== c) : CHANNELS.filter((x) => x === c || cur.includes(x)) };
    });

  const changed = groups.filter((g) => [...g.allowed].sort().join() !== [...(allowed[g.key] ?? [])].sort().join());

  async function submit() {
    setError(null);
    if (changed.length === 0) return onClose();
    if (!reason.trim()) return setReasonError("A reason is required.");
    setPending(true);
    try {
      await save(Object.fromEntries(changed.map((g) => [g.key, allowed[g.key] ?? []])), reason.trim());
      onClose();
    } catch (err) {
      setError(errText(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <ConsoleModal title={`Channels — ${name}`} wide onClose={onClose} onSubmit={submit} foot={<ModalFoot onCancel={onClose} label="Save" pending={pending} />}>
      <div className="sa-modal-body">
        <table className="sa-table sa-table-compact sa-nt-grid">
          <thead>
            <tr>
              <th>Message</th>
              {CHANNELS.map((c) => (
                <th key={c} className="ch">{channelLabel(c)}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {groups.map((g) => (
              <tr key={g.key}>
                <td>{g.label}</td>
                {CHANNELS.map((c) => (
                  <td key={c} className="ch">
                    <input
                      type="checkbox"
                      aria-label={`${g.label} · ${channelLabel(c)}`}
                      checked={(allowed[g.key] ?? []).includes(c)}
                      onChange={() => toggle(g.key, c)}
                    />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
        <ReasonField value={reason} onChange={(v) => { setReason(v); setReasonError(""); }} required error={reasonError} />
        {error && <p className="sa-error">{error}</p>}
      </div>
    </ConsoleModal>
  );
}

function RateModal({
  name,
  channel,
  rate,
  fallback,
  save,
  onClose,
}: {
  name: string;
  channel: "sms" | "email";
  rate: NtBusinessRate | undefined;
  fallback: NtRate;
  save: (r: { channel: string; free_per_month: number | null; price: number | null }, reason: string) => Promise<unknown>;
  onClose: () => void;
}) {
  const savedFree = rate?.free_per_month ?? null;
  const savedPrice = rate?.price ?? null;
  const [freeDefault, setFreeDefault] = useState(savedFree === null);
  const [free, setFree] = useState(String(savedFree ?? fallback.free_per_month));
  const [priceDefault, setPriceDefault] = useState(savedPrice === null);
  const [price, setPrice] = useState(String(savedPrice ?? fallback.price));
  const [reason, setReason] = useState("");
  const [reasonError, setReasonError] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function submit() {
    setError(null);
    let f: number | null = null;
    let p: number | null = null;
    if (!freeDefault) {
      f = Number(free);
      if (free.trim() === "" || !Number.isInteger(f) || f < 0) return setError("Free a month: enter a whole number.");
    }
    if (!priceDefault) {
      p = Number(price);
      if (price.trim() === "" || !Number.isFinite(p) || p < 0) return setError("Price: enter a valid amount.");
    }
    if (f === savedFree && p === savedPrice) return onClose();
    if (!reason.trim()) return setReasonError("A reason is required.");
    setPending(true);
    try {
      await save({ channel, free_per_month: f, price: p }, reason.trim());
      onClose();
    } catch (err) {
      setError(errText(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <ConsoleModal title={`${channelLabel(channel)} — ${name}`} onClose={onClose} onSubmit={submit} foot={<ModalFoot onCancel={onClose} label="Save" pending={pending} />}>
      <div className="sa-modal-body">
        <div className="sa-field">
          <label htmlFor="nt-free">Free a month</label>
          <label className="sa-check">
            <input type="checkbox" checked={freeDefault} onChange={(e) => setFreeDefault(e.target.checked)} />
            <span>Use the product default</span>
          </label>
          {!freeDefault && <input id="nt-free" type="number" inputMode="numeric" min={0} step="1" value={free} onChange={(e) => setFree(e.target.value)} />}
        </div>
        <div className="sa-field">
          <label htmlFor="nt-price">{channel === "sms" ? "Price per part (₹)" : "Price per email (₹)"}</label>
          <label className="sa-check">
            <input type="checkbox" checked={priceDefault} onChange={(e) => setPriceDefault(e.target.checked)} />
            <span>Use the product default</span>
          </label>
          {!priceDefault && <input id="nt-price" type="number" inputMode="decimal" min={0} step="0.0001" value={price} onChange={(e) => setPrice(e.target.value)} />}
        </div>
        <ReasonField value={reason} onChange={(v) => { setReason(v); setReasonError(""); }} required error={reasonError} />
        {error && <p className="sa-error">{error}</p>}
      </div>
    </ConsoleModal>
  );
}
