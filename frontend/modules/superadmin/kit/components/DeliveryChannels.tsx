import { useState } from "react";
import { ConsoleModal, ModalFoot } from "./ConsoleModal";
import { ReasonField } from "./ReasonField";

/* "Bill delivery": which ways a business may give a bill to a customer. Super admin switches Print, WhatsApp and Email
 * for the business; the business admin then sets each open one up in the product (SMTP details, WhatsApp link). Shared by
 * the ERP console and the product's own super admin, opened from a button in the business's toolbar. No data calls here:
 * the product passes its own save function. */

export type DeliveryInfo = {
  allowPrint: boolean;
  allowWhatsapp: boolean;
  allowEmail: boolean;
  shops: number;
  emailConfigured: number;
  whatsappConnected: number;
};

export type DeliveryAllow = Pick<DeliveryInfo, "allowPrint" | "allowWhatsapp" | "allowEmail">;

type Props = {
  name: string;
  info: DeliveryInfo;
  save: (allow: DeliveryAllow, reason: string) => Promise<unknown>;
  onClose: () => void;
  onDone: () => void;
};

const errText = (err: unknown) => (err instanceof Error ? err.message : "The action failed.");

export function DeliveryChannelsModal({ name, info, save, onClose, onDone }: Props) {
  const [allow, setAllow] = useState<DeliveryAllow>({ allowPrint: info.allowPrint, allowWhatsapp: info.allowWhatsapp, allowEmail: info.allowEmail });
  const [reason, setReason] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [reasonError, setReasonError] = useState("");

  const changed = allow.allowPrint !== info.allowPrint || allow.allowWhatsapp !== info.allowWhatsapp || allow.allowEmail !== info.allowEmail;
  const status = (count: number, done: string) => (info.shops === 0 ? "" : count === 0 ? ` · ${done.replace(/^/, "not ")} yet` : ` · ${done} in ${count} of ${info.shops}`);

  async function submit() {
    setError(null);
    if (!changed) return onClose();
    if (!reason.trim()) return setReasonError("A reason is required.");
    setReasonError("");
    setPending(true);
    try {
      await save(allow, reason.trim());
      onDone();
      onClose();
    } catch (err) {
      setError(errText(err));
    } finally {
      setPending(false);
    }
  }

  const row = (key: keyof DeliveryAllow, title: string, hint: string) => (
    <label style={{ display: "flex", gap: 10, alignItems: "flex-start", padding: "6px 0" }}>
      <input type="checkbox" checked={allow[key]} onChange={(e) => setAllow((a) => ({ ...a, [key]: e.target.checked }))} />
      <span>
        <strong>{title}</strong>
        <span className="sa-hint" style={{ display: "block" }}>{hint}</span>
      </span>
    </label>
  );

  return (
    <ConsoleModal title={`Bill delivery — ${name}`} onClose={onClose} onSubmit={submit} foot={<ModalFoot onCancel={onClose} label="Save" pending={pending} />}>
      <div className="sa-modal-body">
        <p className="sa-modal-note">
          Choose how this business may give a bill to a customer. The business admin sets up WhatsApp and email themselves in the
          app; a channel left off cannot be used or set up.
        </p>
        {row("allowPrint", "Print (physical receipt)", "On for every business unless you turn it off.")}
        {row("allowWhatsapp", "WhatsApp", `Bill sent from the business's own number${status(info.whatsappConnected, "connected")}`)}
        {row("allowEmail", "Email", `Bill emailed to the customer from the business's own address${status(info.emailConfigured, "set up")}`)}
        {changed && <ReasonField value={reason} onChange={(v) => { setReason(v); setReasonError(""); }} required error={reasonError} />}
        {error && <p className="sa-error">{error}</p>}
      </div>
    </ConsoleModal>
  );
}
