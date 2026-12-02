import { useEffect, useState } from "react";
import { ConsoleModal, ModalFoot } from "./ConsoleModal";
import { ReasonField } from "./ReasonField";
import { Seg } from "./Seg";
import { fieldForMessage } from "../common/FieldError";
import {
  DEMO_CODE_PATTERN,
  DEMO_FALLBACK_DAYS,
  DEMO_MAX_DAYS,
  demoDaysProblem,
  demoExpired,
  demoLabel,
  generateDemoCode,
  type AccessMode,
  type DemoInfo,
} from "../common/demo";

/* Production / Demo controls shared by the ERP console and each product's own
 * super admin: the two tabs, the end-date chip, and the four dialogs (default
 * demo period, new demo, extend, convert to production). No data calls here —
 * a product passes its own save functions in. */

const errText = (err: unknown) => (err instanceof Error ? err.message : "The action failed.");

/** Splits a list into the Production and Demo tabs. A business with no demo info is production. */
export function splitByMode<B>(list: B[], info: (b: B) => DemoInfo): { production: B[]; demo: B[] } {
  const production: B[] = [];
  const demo: B[] = [];
  for (const b of list) (info(b).isDemo ? demo : production).push(b);
  return { production, demo };
}

type TabsProps = { value: AccessMode; onChange: (m: AccessMode) => void; production: number; demo: number };

/** The Production | Demo tabs above a businesses list, with counts. */
export function BusinessModeTabs({ value, onChange, production, demo }: TabsProps) {
  return (
    <Seg
      value={value}
      onChange={(v) => onChange(v as AccessMode)}
      options={[
        ["production", `Production (${production})`],
        ["demo", `Demo (${demo})`],
      ]}
    />
  );
}

/** A demo's end date as a small chip: "5 days left", red once expired. */
export function DemoExpiryChip({ expiresAt }: { expiresAt: string | null }) {
  const expired = demoExpired(expiresAt);
  return (
    <span className={`sa-chip ${expired ? "suspended" : "active"}`} title={expiresAt ? new Date(expiresAt).toLocaleString() : undefined}>
      {demoLabel(expiresAt)}
    </span>
  );
}

/* ------------------------------------------------------------------------ */

type DaysFieldProps = { label: string; value: string; onChange: (v: string) => void; error?: string; autoFocus?: boolean };

function DaysField({ label, value, onChange, error, autoFocus }: DaysFieldProps) {
  return (
    <div className={error ? "sa-field has-err" : "sa-field"}>
      <label>{label}</label>
      <input
        type="text"
        inputMode="numeric"
        maxLength={3}
        value={value}
        onChange={(e) => onChange(e.target.value.replace(/\D/g, ""))}
        autoFocus={autoFocus}
        required
      />
      {error && <span className="sa-error" role="alert">{error}</span>}
    </div>
  );
}

type PeriodProps = {
  load: () => Promise<{ defaultDays: number }>;
  save: (defaultDays: number, reason: string) => Promise<unknown>;
  onClose: () => void;
};

/** "Demo period": the default number of days a new demo business runs. Sits next to the DevTools PIN button. */
export function DemoPeriodModal({ load, save, onClose }: PeriodProps) {
  const [days, setDays] = useState(String(DEMO_FALLBACK_DAYS));
  const [reason, setReason] = useState("");
  const [loaded, setLoaded] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [fe, setFe] = useState<Record<string, string>>({});

  useEffect(() => {
    load()
      .then((s) => setDays(String(s.defaultDays)))
      .catch(() => undefined)
      .finally(() => setLoaded(true));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function submit() {
    setError(null);
    const p = demoDaysProblem(days);
    if (p) return setFe({ days: p });
    if (!reason.trim()) return setFe({ reason: "A reason is required." });
    setFe({});
    setPending(true);
    try {
      await save(Number(days), reason.trim());
      onClose();
    } catch (err) {
      const msg = errText(err);
      const f = fieldForMessage(msg, { reason: /reason/i, days: /day/i });
      if (f) setFe({ [f]: msg });
      else setError(msg);
    } finally {
      setPending(false);
    }
  }

  return (
    <ConsoleModal title="Demo period" onClose={onClose} onSubmit={submit} foot={<ModalFoot onCancel={onClose} label="Save" pending={pending} disabled={!loaded} />}>
      <div className="sa-modal-body">
        <p className="sa-modal-note">
          How long a new demo business can be used. After this many days its users cannot sign in; the super admin still can,
          and you can extend it or convert it to production at any time. Demos already running keep their own end date.
        </p>
        <DaysField label="Default demo period (days)" value={days} onChange={(v) => { setDays(v); setFe((c) => ({ ...c, days: "" })); }} error={fe.days} autoFocus />
        <ReasonField value={reason} onChange={(v) => { setReason(v); setFe((c) => ({ ...c, reason: "" })); }} required error={fe.reason} />
        {error && <p className="sa-error">{error}</p>}
      </div>
    </ConsoleModal>
  );
}

/* ------------------------------------------------------------------------ */

type NewDemoProps = {
  loadDefaultDays: () => Promise<{ defaultDays: number }>;
  /** Continues into the product's own create form with these values. */
  onContinue: (v: { days: number; code: string }) => void;
  onClose: () => void;
};

/** The first step of "+ New demo": how many days and the sign-in code (random, editable). */
export function NewDemoModal({ loadDefaultDays, onContinue, onClose }: NewDemoProps) {
  const [days, setDays] = useState(String(DEMO_FALLBACK_DAYS));
  const [code, setCode] = useState(generateDemoCode);
  const [fe, setFe] = useState<Record<string, string>>({});

  useEffect(() => {
    loadDefaultDays().then((s) => setDays(String(s.defaultDays))).catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function submit() {
    const p = demoDaysProblem(days);
    if (p) return setFe({ days: p });
    if (!DEMO_CODE_PATTERN.test(code)) return setFe({ code: "Use lowercase letters, numbers and dashes only." });
    onContinue({ days: Number(days), code });
  }

  return (
    <ConsoleModal title="New demo business" onClose={onClose} onSubmit={submit} foot={<ModalFoot onCancel={onClose} label="Continue" />}>
      <div className="sa-modal-body">
        <p className="sa-modal-note">
          A demo needs no customer, plan or invoice. It is blocked for its own users when the period ends. Convert it to production
          later when the customer signs up.
        </p>
        <DaysField label="Demo period (days)" value={days} onChange={(v) => { setDays(v); setFe((c) => ({ ...c, days: "" })); }} error={fe.days} autoFocus />
        <div className={fe.code ? "sa-field has-err" : "sa-field"}>
          <label>Sign-in code</label>
          <div style={{ display: "flex", gap: 8 }}>
            <input
              value={code}
              onChange={(e) => { setCode(e.target.value.toLowerCase().replace(/\s/g, "")); setFe((c) => ({ ...c, code: "" })); }}
              required
            />
            <button type="button" className="sa-btn" onClick={() => setCode(generateDemoCode())}>New random code</button>
          </div>
          {fe.code && <span className="sa-error" role="alert">{fe.code}</span>}
          <span className="sa-hint">Random by default; type your own to use a custom one. You can still change it later.</span>
        </div>
      </div>
    </ConsoleModal>
  );
}

/* ------------------------------------------------------------------------ */

type ExtendProps = {
  name: string;
  expiresAt: string | null;
  save: (days: number, reason: string) => Promise<unknown>;
  onClose: () => void;
  onDone: () => void;
};

/** Gives a demo (running or expired) another period, counted from today or from its current end date, whichever is later. */
export function ExtendDemoModal({ name, expiresAt, save, onClose, onDone }: ExtendProps) {
  const [days, setDays] = useState(String(DEMO_FALLBACK_DAYS));
  const [reason, setReason] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [fe, setFe] = useState<Record<string, string>>({});

  async function submit() {
    setError(null);
    const p = demoDaysProblem(days);
    if (p) return setFe({ days: p });
    if (!reason.trim()) return setFe({ reason: "A reason is required." });
    setFe({});
    setPending(true);
    try {
      await save(Number(days), reason.trim());
      onDone();
      onClose();
    } catch (err) {
      const msg = errText(err);
      const f = fieldForMessage(msg, { reason: /reason/i, days: /day/i });
      if (f) setFe({ [f]: msg });
      else setError(msg);
    } finally {
      setPending(false);
    }
  }

  return (
    <ConsoleModal title={`Extend demo — ${name}`} onClose={onClose} onSubmit={submit} foot={<ModalFoot onCancel={onClose} label="Extend" pending={pending} />}>
      <div className="sa-modal-body">
        <p className="sa-modal-note">
          Currently: {demoLabel(expiresAt)}{expiresAt ? ` (${new Date(expiresAt).toLocaleDateString()})` : ""}. The new days are added from
          today, or from the current end date if it is still in the future. Its users can sign in again straight away.
        </p>
        <DaysField label={`Extend by (days, up to ${DEMO_MAX_DAYS})`} value={days} onChange={(v) => { setDays(v); setFe((c) => ({ ...c, days: "" })); }} error={fe.days} autoFocus />
        <ReasonField value={reason} onChange={(v) => { setReason(v); setFe((c) => ({ ...c, reason: "" })); }} required error={fe.reason} />
        {error && <p className="sa-error">{error}</p>}
      </div>
    </ConsoleModal>
  );
}

/* ------------------------------------------------------------------------ */

type ConvertProps = {
  code: string;
  name: string;
  save: (v: { code: string; name: string; reason: string }) => Promise<unknown>;
  onClose: () => void;
  onDone: () => void;
};

/** Turns a demo into a production business: the sign-in code and name can be edited first. No invoice or payment is created. */
export function ConvertDemoModal({ code: initialCode, name: initialName, save, onClose, onDone }: ConvertProps) {
  const [code, setCode] = useState(initialCode);
  const [name, setName] = useState(initialName);
  const [reason, setReason] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [fe, setFe] = useState<Record<string, string>>({});
  const clear = (k: string) => setFe((c) => (c[k] ? { ...c, [k]: "" } : c));

  async function submit() {
    setError(null);
    if (!name.trim()) return setFe({ name: "A business name is required." });
    if (!DEMO_CODE_PATTERN.test(code)) return setFe({ code: "Use lowercase letters, numbers and dashes only." });
    if (!reason.trim()) return setFe({ reason: "A reason is required." });
    setFe({});
    setPending(true);
    try {
      await save({ code, name: name.trim(), reason: reason.trim() });
      onDone();
      onClose();
    } catch (err) {
      const msg = errText(err);
      const f = fieldForMessage(msg, { reason: /reason/i, code: /code/i, name: /name/i });
      if (f) setFe({ [f]: msg });
      else setError(msg);
    } finally {
      setPending(false);
    }
  }

  return (
    <ConsoleModal title={`Convert to production — ${initialName}`} onClose={onClose} onSubmit={submit} foot={<ModalFoot onCancel={onClose} label="Convert to production" pending={pending} />}>
      <div className="sa-modal-body">
        <p className="sa-modal-note">
          The business moves to the Production tab and no longer expires. No invoice or payment is raised automatically — raise
          billing yourself in the ERP.
        </p>
        <div className={fe.name ? "sa-field has-err" : "sa-field"}>
          <label>Business name</label>
          <input value={name} onChange={(e) => { setName(e.target.value); clear("name"); }} required />
          {fe.name && <span className="sa-error" role="alert">{fe.name}</span>}
        </div>
        <div className={fe.code ? "sa-field has-err" : "sa-field"}>
          <label>Sign-in code</label>
          <input value={code} onChange={(e) => { setCode(e.target.value.toLowerCase().replace(/\s/g, "")); clear("code"); }} required />
          {fe.code && <span className="sa-error" role="alert">{fe.code}</span>}
          <span className="sa-hint">Change it only if the customer should use a different code. Anyone using the old sign-in link must switch to the new one.</span>
        </div>
        <ReasonField value={reason} onChange={(v) => { setReason(v); clear("reason"); }} required error={fe.reason} />
        {error && <p className="sa-error">{error}</p>}
      </div>
    </ConsoleModal>
  );
}
