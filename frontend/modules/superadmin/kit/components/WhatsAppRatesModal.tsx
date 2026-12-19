import { useState } from "react";
import { ConsoleModal, ModalFoot } from "./ConsoleModal";
import { ReasonField } from "./ReasonField";
import type { WaRates } from "../types/whatsapp-types";

/* The product's WhatsApp price list: what Meta charges us per message type, and the defaults every business gets
 * (price per message on the shared number, fee per message on an own number, free messages a month). */

type Props = {
  rates: WaRates;
  /** False: read only (a vendor). */
  canEdit: boolean;
  save: (r: Partial<WaRates>, reason: string) => Promise<unknown>;
  onClose: () => void;
  onDone: () => void;
};

const FIELDS: { key: keyof WaRates; label: string; money: boolean }[] = [
  { key: "utility", label: "Meta rate · utility (₹)", money: true },
  { key: "authentication", label: "Meta rate · OTP (₹)", money: true },
  { key: "marketing", label: "Meta rate · marketing (₹)", money: true },
  { key: "default_price", label: "Price per message, shared number (₹)", money: true },
  { key: "default_fee", label: "Fee per message, own number (₹)", money: true },
  { key: "default_free", label: "Free messages per month", money: false },
];

const errText = (err: unknown) => (err instanceof Error ? err.message : "The action failed.");

export function WhatsAppRatesModal({ rates, canEdit, save, onClose, onDone }: Props) {
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries(FIELDS.map((f) => [f.key, String(rates[f.key] ?? 0)]))
  );
  const [reason, setReason] = useState("");
  const [reasonError, setReasonError] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const changes: Partial<WaRates> = {};
  let invalid = "";
  for (const f of FIELDS) {
    const raw = values[f.key].trim();
    const n = Number(raw);
    if (raw === "" || !Number.isFinite(n) || n < 0 || (!f.money && !Number.isInteger(n))) {
      invalid = `${f.label}: enter a valid number`;
      continue;
    }
    if (n !== rates[f.key]) (changes as Record<string, number>)[f.key] = n;
  }
  const changed = Object.keys(changes).length > 0;

  async function submit() {
    setError(null);
    if (!canEdit || !changed) return onClose();
    if (invalid) return setError(invalid);
    if (!reason.trim()) return setReasonError("A reason is required.");
    setPending(true);
    try {
      await save(changes, reason.trim());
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
      title="WhatsApp rates"
      onClose={onClose}
      onSubmit={submit}
      foot={canEdit ? <ModalFoot onCancel={onClose} label="Save" pending={pending} /> : (
        <>
          <span className="sa-foot-spacer" />
          <button type="button" className="sa-btn" onClick={onClose}>Close</button>
        </>
      )}
    >
      <div className="sa-modal-body">
        <div className="sa-grid-2">
          {FIELDS.map((f) => (
            <div className="sa-field" key={f.key}>
              <label htmlFor={`wa-rate-${f.key}`}>{f.label}</label>
              <input
                id={`wa-rate-${f.key}`}
                type="number"
                inputMode="decimal"
                min={0}
                step={f.money ? "0.0001" : "1"}
                value={values[f.key]}
                readOnly={!canEdit}
                onChange={(e) => setValues((v) => ({ ...v, [f.key]: e.target.value }))}
              />
            </div>
          ))}
        </div>
        {canEdit && changed && (
          <ReasonField value={reason} onChange={(v) => { setReason(v); setReasonError(""); }} required error={reasonError} />
        )}
        {error && <p className="sa-error">{error}</p>}
      </div>
    </ConsoleModal>
  );
}
