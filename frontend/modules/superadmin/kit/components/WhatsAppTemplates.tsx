import { useEffect, useState } from "react";
import { ConsoleModal } from "./ConsoleModal";
import { eventLabel } from "../common/whatsapp";
import type { WaTemplateInfo, WhatsAppAdapter } from "../types/whatsapp-types";
import "../styles/whatsapp.css";

/* The product's WhatsApp templates: what each message says, its Meta category, and whether Meta approved it. A
 * template must be approved before messages go out with it; "Check with Meta" asks again now and creates any missing. */

const errText = (err: unknown) => (err instanceof Error ? err.message : "Something went wrong.");

const chip = (s: string) => {
  const v = (s || "").toLowerCase();
  if (v === "approved") return "sa-wa-chip-ok";
  if (v === "pending" || v === "in_appeal" || v === "") return "sa-wa-chip-warn";
  return "sa-wa-chip-bad";
};

/** The template list: wording with the {{n}} values, type and approval. */
export function WhatsAppTemplateList({ templates }: { templates: WaTemplateInfo[] }) {
  return (
    <div className="sa-table-wrap sa-table-wrap-fit" style={{ maxHeight: "none" }}>
      <table className="sa-table sa-table-compact">
        <thead>
          <tr>
            <th>Message</th>
            <th>Wording</th>
            <th>Type</th>
            <th>Status</th>
          </tr>
        </thead>
        <tbody>
          {templates.length === 0 ? (
            <tr>
              <td colSpan={4} className="sa-empty">No templates.</td>
            </tr>
          ) : (
            templates.map((t) => (
              <tr key={t.name}>
                <td>{eventLabel(t.event)}</td>
                <td>
                  <div className="sa-wa-body">
                    {t.header && <strong>{t.header}{"\n"}</strong>}
                    {t.body}
                    {t.buttons.length > 0 && `\n[${t.buttons.join("] [")}]`}
                  </div>
                </td>
                <td>{(t.category || "").toLowerCase()}</td>
                <td>
                  <span className={`sa-chip ${chip(t.status)}`} title={t.reason || undefined}>
                    {(t.status || "not sent").toLowerCase()}
                  </span>
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}

export function WhatsAppTemplatesModal({ adapter, onClose }: { adapter: WhatsAppAdapter; onClose: () => void }) {
  const [templates, setTemplates] = useState<WaTemplateInfo[] | null>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    adapter.templates().then(setTemplates).catch((err) => setError(errText(err)));
  }, [adapter]);

  async function sync() {
    setPending(true);
    setError(null);
    try {
      setTemplates(await adapter.syncTemplates());
    } catch (err) {
      setError(errText(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <ConsoleModal
      title="WhatsApp templates"
      wide
      onClose={onClose}
      foot={
        <>
          {adapter.canManageProduct && (
            <button type="button" className="sa-btn" onClick={sync} disabled={pending}>
              {pending ? "Checking…" : "Check with Meta"}
            </button>
          )}
          <span className="sa-foot-spacer" />
          <button type="button" className="sa-btn primary" onClick={onClose}>
            Close
          </button>
        </>
      }
    >
      <div className="sa-modal-body">
        {error && <p className="sa-error">{error}</p>}
        {templates ? <WhatsAppTemplateList templates={templates} /> : <p className="sa-empty">Loading…</p>}
      </div>
    </ConsoleModal>
  );
}
