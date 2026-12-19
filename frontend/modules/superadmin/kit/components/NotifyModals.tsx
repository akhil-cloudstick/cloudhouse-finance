import { useEffect, useState } from "react";
import { ConsoleModal, ModalFoot } from "./ConsoleModal";
import { ReasonField } from "./ReasonField";
import { channelLabel } from "../common/notify";
import type { NotifyAdapter, NtRates, NtSmsTemplate, NtStatus } from "../types/notify-types";
import "../styles/notify.css";

/* The product's SMS and email price list (free a month, our price, MSG91's cost) and the SMS template ids. */

const errText = (err: unknown) => (err instanceof Error ? err.message : "The action failed.");

type RateField = "free_per_month" | "price" | "cost";
const FIELDS: { key: RateField; label: string; money: boolean }[] = [
  { key: "free_per_month", label: "Free per month", money: false },
  { key: "price", label: "Price per unit (₹)", money: true },
  { key: "cost", label: "MSG91 cost per unit (₹)", money: true },
];

export function NotifyRatesModal({
  adapter,
  rates,
  status,
  onClose,
  onDone,
}: {
  adapter: NotifyAdapter;
  rates: NtRates;
  status: NtStatus;
  onClose: () => void;
  onDone: () => void;
}) {
  const canEdit = adapter.canManageProduct;
  const [values, setValues] = useState<Record<string, string>>(() => {
    const v: Record<string, string> = {};
    for (const ch of ["sms", "email"] as const) for (const f of FIELDS) v[`${ch}.${f.key}`] = String(rates[ch]?.[f.key] ?? 0);
    return v;
  });
  const [reason, setReason] = useState("");
  const [reasonError, setReasonError] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const changes: { channel: string; free_per_month?: number; price?: number; cost?: number }[] = [];
  let invalid = "";
  for (const ch of ["sms", "email"] as const) {
    const c: { channel: string; free_per_month?: number; price?: number; cost?: number } = { channel: ch };
    let any = false;
    for (const f of FIELDS) {
      const raw = (values[`${ch}.${f.key}`] ?? "").trim();
      const n = Number(raw);
      if (raw === "" || !Number.isFinite(n) || n < 0 || (!f.money && !Number.isInteger(n))) {
        invalid = `${channelLabel(ch)} · ${f.label}: enter a valid number`;
        continue;
      }
      if (n !== rates[ch]?.[f.key]) {
        c[f.key] = n;
        any = true;
      }
    }
    if (any) changes.push(c);
  }

  async function submit() {
    setError(null);
    if (!canEdit || changes.length === 0) return onClose();
    if (invalid) return setError(invalid);
    if (!reason.trim()) return setReasonError("A reason is required.");
    setPending(true);
    try {
      for (const c of changes) await adapter.saveRate(c, reason.trim());
      onDone();
      onClose();
    } catch (err) {
      setError(errText(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <ConsoleModal
      title="SMS and email rates"
      onClose={onClose}
      onSubmit={submit}
      foot={
        canEdit ? (
          <ModalFoot onCancel={onClose} label="Save" pending={pending} />
        ) : (
          <>
            <span className="sa-foot-spacer" />
            <button type="button" className="sa-btn" onClick={onClose}>Close</button>
          </>
        )
      }
    >
      <div className="sa-modal-body">
        <div className="sa-nt-status">
          <span className={`sa-chip ${status.sms_ready ? "tag" : "sa-wa-chip-warn"}`}>SMS {status.sms_ready ? `ready · ${status.sms_sender}` : "not set up"}</span>
          <span className={`sa-chip ${status.email_ready ? "tag" : "sa-wa-chip-warn"}`}>Email {status.email_ready ? `ready · ${status.mail_domain}` : "not set up"}</span>
          <span className={`sa-chip ${status.sending ? "tag" : "sa-wa-chip-warn"}`}>{status.sending ? "Sending on" : "Sending off"}</span>
        </div>
        {(["sms", "email"] as const).map((ch) => (
          <div key={ch}>
            <h4 className="sa-nt-h">{channelLabel(ch)}</h4>
            <div className="sa-grid-3">
              {FIELDS.map((f) => (
                <div className="sa-field" key={f.key}>
                  <label htmlFor={`nt-rate-${ch}-${f.key}`}>{f.label}</label>
                  <input
                    id={`nt-rate-${ch}-${f.key}`}
                    type="number"
                    inputMode="decimal"
                    min={0}
                    step={f.money ? "0.0001" : "1"}
                    value={values[`${ch}.${f.key}`]}
                    readOnly={!canEdit}
                    onChange={(e) => setValues((v) => ({ ...v, [`${ch}.${f.key}`]: e.target.value }))}
                  />
                </div>
              ))}
            </div>
          </div>
        ))}
        {canEdit && changes.length > 0 && (
          <ReasonField value={reason} onChange={(v) => { setReason(v); setReasonError(""); }} required error={reasonError} />
        )}
        {error && <p className="sa-error">{error}</p>}
      </div>
    </ConsoleModal>
  );
}

export function SmsTemplatesModal({ adapter, onClose }: { adapter: NotifyAdapter; onClose: () => void }) {
  const [rows, setRows] = useState<NtSmsTemplate[] | null>(null);
  const [draft, setDraft] = useState<Record<string, { template_id: string; dlt_id: string; text: string }>>({});
  const [saving, setSaving] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    adapter.smsTemplates().then(setRows).catch((e) => setError(errText(e)));
  }, [adapter]);

  const val = (t: NtSmsTemplate) => draft[t.event] ?? { template_id: t.template_id, dlt_id: t.dlt_id, text: t.text };
  const set = (t: NtSmsTemplate, k: "template_id" | "dlt_id" | "text", v: string) =>
    setDraft((d) => ({ ...d, [t.event]: { ...val(t), [k]: v } }));

  async function save(t: NtSmsTemplate) {
    setSaving(t.event);
    setError(null);
    try {
      setRows(await adapter.saveSmsTemplate(t.event, val(t)));
      setDraft((d) => {
        const n = { ...d };
        delete n[t.event];
        return n;
      });
    } catch (e) {
      setError(errText(e));
    } finally {
      setSaving(null);
    }
  }

  return (
    <ConsoleModal
      title="SMS templates"
      wide
      onClose={onClose}
      foot={
        <>
          <span className="sa-foot-spacer" />
          <button type="button" className="sa-btn" onClick={onClose}>Close</button>
        </>
      }
    >
      <div className="sa-modal-body">
        {error && <p className="sa-error">{error}</p>}
        {!rows ? (
          <p className="sa-empty">Loading…</p>
        ) : (
          rows.map((t) => {
            const v = val(t);
            const dirty = !!draft[t.event];
            return (
              <div className="sa-nt-tpl" key={t.event}>
                <div className="sa-nt-tpl-head">
                  <strong>{t.label}</strong>
                  <span className={`sa-chip ${t.template_id ? "tag" : "sa-wa-chip-warn"}`}>{t.template_id ? "Ready" : "No template id"}</span>
                </div>
                <div className="sa-field">
                  <label htmlFor={`nt-tpl-text-${t.event}`}>DLT text</label>
                  <textarea id={`nt-tpl-text-${t.event}`} rows={2} value={v.text} readOnly={!adapter.canManageProduct} onChange={(e) => set(t, "text", e.target.value)} />
                </div>
                <div className="sa-grid-3">
                  <div className="sa-field">
                    <label htmlFor={`nt-tpl-id-${t.event}`}>MSG91 template id</label>
                    <input id={`nt-tpl-id-${t.event}`} value={v.template_id} readOnly={!adapter.canManageProduct} onChange={(e) => set(t, "template_id", e.target.value)} />
                  </div>
                  <div className="sa-field">
                    <label htmlFor={`nt-tpl-dlt-${t.event}`}>DLT template id</label>
                    <input id={`nt-tpl-dlt-${t.event}`} value={v.dlt_id} readOnly={!adapter.canManageProduct} onChange={(e) => set(t, "dlt_id", e.target.value)} />
                  </div>
                  {adapter.canManageProduct && (
                    <div className="sa-field sa-nt-tpl-save">
                      <button type="button" className="sa-btn primary" disabled={!dirty || saving === t.event} onClick={() => save(t)}>
                        {saving === t.event ? "Saving…" : "Save"}
                      </button>
                    </div>
                  )}
                </div>
              </div>
            );
          })
        )}
      </div>
    </ConsoleModal>
  );
}
