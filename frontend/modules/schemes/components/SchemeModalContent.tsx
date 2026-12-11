"use client";

import { useEffect, useState } from "react";
import { useModal } from "@/common/components/ModalProvider";
import { useToast } from "@/common/components/ToastProvider";
import { Icon } from "@/common/components/Icon";
import { useAuth } from "@/common/providers/AuthProvider";
import { listActiveBranches } from "@/modules/branches/services/branchService";
import { type BranchView } from "@/modules/branches/types/branch-types";
import { useBranding } from "@/common/providers/BrandingProvider";
import { useLockedBranchId, useShowBranch } from "@/common/hooks/use-branch-switch";
import { createScheme, updateScheme } from "@/modules/schemes/services/schemeService";
import { type AccrualBasis, type EligibilityMethod, type SchemeView, type ServiceChargeMode, type ServiceChargeType } from "@/modules/schemes/types/scheme-types";
import { NoteField } from "@/common/components/ui/NoteField";
import { Select } from "@/common/components/ui/Select";
import { FieldError, fieldForMessage } from "@/common/components/ui/FieldError";
import { singleFlight } from "@/common/utils/singleFlight";

const DEFAULT_DURATION_MONTHS = 12;
export const MULTIPLE_INTEREST = "Multiple interest";
// "Compound monthly" is unused for now — hidden from new choices; a scheme already on it still shows it.
const COMPOUND_MONTHLY = "Compound monthly";
export const SCHEME_METHODS = ["Monthly simple interest", "Flat monthly", "Quarterly simple", MULTIPLE_INTEREST];
const METHODS = SCHEME_METHODS;
type TierDraft = { days: string; rate: string };
const EMPTY_TIERS: TierDraft[] = [{ days: "", rate: "" }, { days: "", rate: "" }];
// Digits (and one decimal point) only — these inputs are plain text, so no spinner buttons.
const cleanNum = (v: string, decimal: boolean) => (decimal ? v.replace(/[^0-9.]/g, "") : v.replace(/\D/g, ""));

/* First tier is the starting rate; each later step re-prices the interest
 * accrued so far once interest has stayed unpaid past the previous step's days. */
function tiersIssue(tiers: TierDraft[]): { row: number | null; message: string } | null {
	if (tiers.length < 2) return { row: null, message: "Add at least two rate rows." };
	for (let i = 0; i < tiers.length; i++) {
		if (!(parseFloat(tiers[i].rate) > 0)) return { row: i, message: `Row ${i + 1}: enter a rate above 0.` };
		if (i < tiers.length - 1 && !(parseInt(tiers[i].days, 10) > 0)) return { row: i, message: `Row ${i + 1}: enter the days above 0.` };
	}
	return null;
}
// Server messages are put on the field they are about, by wording.
const SERVER_FIELDS: Record<string, RegExp> = {
	fixedRate: /fixed rate/i,
	extra: /additional charge/i,
	branch: /branch/i,
	ltv: /ltv/i,
	penal: /penal/i,
	charge: /service charge|charge/i,
	duration: /duration/i,
	rate: /rate|interest/i,
	name: /name/i,
};
const ELIGIBILITY_OPTIONS: { value: EligibilityMethod; label: string }[] = [
	{ value: "ltv", label: "LTV-Based" },
	{ value: "fixed_amount", label: "Fixed-Amount" },
];
const EXTRA_TYPE_OPTIONS = [{ value: "Flat", label: "Flat (₹)" }, { value: "Percent", label: "Percent (%)" }];
const EXTRA_MODE_OPTIONS: { value: ServiceChargeMode; label: string }[] = [
	{ value: "WithheldFromPayout", label: "Withheld from payout" },
	{ value: "AddedToPrincipal", label: "Added to principal" },
];
type ExtraDraft = { label: string; type: "Flat" | "Percent"; value: string; mode: ServiceChargeMode };
const MAX_EXTRA_CHARGES = 20;
const METHOD_OPTIONS = METHODS.map((m) => ({ value: m, label: m }));
const ACCRUAL_OPTIONS: { value: AccrualBasis; label: string }[] = [
	{ value: "daily", label: "Daily" },
	{ value: "monthly", label: "Monthly" },
];
const STATUS_OPTIONS =[{ value: "1", label: "Active" }, { value: "0", label: "Inactive" }];
const CHARGE_TYPE_OPTIONS: { value: ServiceChargeType; label: string }[] = [
	{ value: "None", label: "No service charge" },
	{ value: "Flat", label: "Flat amount (₹)" },
	{ value: "Percent", label: "Percentage of principal" },
];

type SchemeModalContentProps = { scheme?: SchemeView; onSaved: () => void };

/* Ported from legacy/app.js's `openSchemeModal(id)` / `saveScheme(id)`
 * (legacy/app.js:1154-1219). Now calls the Go backend (`POST`/`PUT
 * /api/v1/schemes`) instead of writing to the localStorage mock store. */
export function SchemeModalContent({ scheme: s, onSaved }: SchemeModalContentProps) {
	const { closeModal } = useModal();
	const toast = useToast();
	const { can, branchId: myBranchId } = useAuth();
	const canViewAllBranches = can("Branch_Management", "can_view_all_branches");

	const [name, setName] = useState(s?.name || "");
	const [rate, setRate] = useState(s ? String(s.rate) : "");
	const [duration, setDuration] = useState(String(s?.durationMonths || DEFAULT_DURATION_MONTHS));
  const [ltv, setLtv] = useState(s && s.ltvBased ? String(s.ltv) : "");
  // Off: loans on this scheme are not limited by the gold's value, so there is no LTV to enter.
  const [ltvBased, setLtvBased] = useState(s ? s.ltvBased : true);
	const [method, setMethod] = useState(s?.method || METHODS[0]);
	const [eligibility, setEligibility] = useState<EligibilityMethod>(s?.eligibilityMethod || "ltv");
	const isFixed = eligibility === "fixed_amount";
	const [fixedRate, setFixedRate] = useState(s && s.eligibilityMethod === "fixed_amount" ? String(s.fixedRatePerGram) : "");
	const [extras, setExtras] = useState<ExtraDraft[]>(
		(s?.additionalCharges || []).map((c) => ({ label: c.label, type: c.type, value: String(c.value), mode: c.mode }))
	);
	const [tiers, setTiers] = useState<TierDraft[]>(
		s?.rateTiers?.length ? s.rateTiers.map((t, i, a) => ({ days: i === a.length - 1 ? "" : String(t.days), rate: String(t.rate) })) : EMPTY_TIERS
	);
	const [accrualBasis, setAccrualBasis] = useState<AccrualBasis>(s?.accrualBasis || "daily");
	const [minDays, setMinDays] = useState(String(s ? s.minimumDays || 0 : 30));
	const isMultiple = method === MULTIPLE_INTEREST;
	const [penal, setPenal] = useState(s ? String(s.penal) : "");
	const [cond, setCond] = useState(s?.cond || "");
	const [active, setActive] = useState(s ? s.active : true);
	const [chargeType, setChargeType] = useState<ServiceChargeType>(s?.serviceChargeType || "None");
	const [chargeValue, setChargeValue] = useState(s && s.serviceChargeType !== "None" ? String(s.serviceChargeValue) : "");
	const [branches, setBranches] = useState<BranchView[]>([]);
	// Single-branch business: the one branch is preselected and the picker locked.
	const { singleBranch, hasModule } = useBranding();
	// "Multiple interest" is a module the superadmin switches on per business;
	// a scheme already on it keeps the option so it can still be edited.
	// "Fixed-Amount" is a module the superadmin switches on per business; a scheme already on it keeps the option.
	const eligibilityOptions = hasModule("fixed_amount_scheme") || s?.eligibilityMethod === "fixed_amount"
		? ELIGIBILITY_OPTIONS : ELIGIBILITY_OPTIONS.filter((o) => o.value === "ltv");
	const methodOptions = [
		...(hasModule("multiple_interest") || s?.method === MULTIPLE_INTEREST
			? METHOD_OPTIONS
			: METHOD_OPTIONS.filter((o) => o.value !== MULTIPLE_INTEREST)),
		...(s?.method === COMPOUND_MONTHLY ? [{ value: COMPOUND_MONTHLY, label: COMPOUND_MONTHLY }] : []),
	];
	// Single-branch plan: no branch is ever shown — the field is not rendered.
	const showBranch = useShowBranch();
	// Locked (and defaulted) to the global branch selection when one is
	// active, the same way a single-branch business locks it.
	const lockedBranchId = useLockedBranchId();
	const branchLocked = singleBranch || lockedBranchId != null;
	const [branchId, setBranchId] = useState<number | "">(
		s?.branchId || (!canViewAllBranches && myBranchId ? myBranchId : lockedBranchId || "")
	);
	const [err, setErr] = useState("");
	const [fe, setFe] = useState<Record<string, string>>({});
	const [saving, setSaving] = useState(false);

	useEffect(() => {
		// Non-admins are confined to their own branch (the backend enforces
		// this server-side regardless) — auto-lock the field instead of
		// offering a dropdown of branches they can't actually use.
		if (!canViewAllBranches) {
			if (myBranchId) setBranchId(myBranchId);
			return;
		}
		listActiveBranches().then((list) => {
			setBranches(list);
			if (list.length && !s) setBranchId((cur) => cur || list[0].id);
		}).catch(() => setErr("Could not load branches — try again later."));
	}, [s, canViewAllBranches, myBranchId]);

	const fail = (field: string, msg: string) => { setErr(""); setFe({ [field]: msg }); };
	const clearFe = (field: string) => setFe((cur) => (cur[field] ? { ...cur, [field]: "" } : cur));

	async function save() { return singleFlight("modal:scheme:save", async () => {
		const n = name.trim();
		const d = parseInt(duration, 10);
		const l = parseInt(ltv, 10);
		const p = parseFloat(penal);
		const tIssue = isMultiple ? tiersIssue(tiers) : null;
		// Multiple interest: the scheme's headline rate is the first step's rate.
		const r = isMultiple ? parseFloat(tiers[0]?.rate) : parseFloat(rate);
		// Every problem is shown at once, each beside its own field.
		const errors: Record<string, string> = {};
		if (n.length < 3) errors["name"] ??= "Please enter a scheme name.";
		if (tIssue) { fail(tIssue.row === null ? "tiers" : `tier${tIssue.row}`, tIssue.message); return; }
		if (!(r > 0)) errors["rate"] ??= "Please enter a valid interest rate.";
		if (!(d > 0)) errors["duration"] ??= "Please enter a valid loan duration in months.";
    if (isFixed && !(parseFloat(fixedRate) > 0)) errors["fixedRate"] ??= "Enter the fixed rate per gram, above 0.";
    if (!isFixed && ltvBased && !(l >= 1 && l <= 100)) errors["ltv"] ??= "LTV must be between 1 and 100%.";
		if (!(p >= 0 && p <= 60)) errors["penal"] ??= "Please enter penal charges between 0 and 60% per annum.";
		if (!branchId) errors["branch"] ??= "Please select a branch.";
		const cv = chargeType === "None" ? 0 : parseFloat(chargeValue);
		if (chargeType !== "None" && !(cv >= 0 && (chargeType !== "Percent" || cv <= 100))) errors["charge"] ??= chargeType === "Percent" ? "Percentage charge must be between 0 and 100." : "Please enter a valid flat charge amount.";
		for (let i = 0; i < extras.length; i++) {
			const x = extras[i];
			const v = parseFloat(x.value);
			if (!x.label.trim()) { errors["extra"] ??= `Extra charge ${i + 1}: enter a name.`; break; }
			if (!(v >= 0) || (x.type === "Percent" && v > 100)) { errors["extra"] ??= `Extra charge ${i + 1}: enter a valid ${x.type === "Percent" ? "percentage (0 to 100)" : "amount"}.`; break; }
		}
		if (Object.keys(errors).length) { setErr(""); setFe(errors); return; }

		const rateTiers = isMultiple
			? tiers.map((t, i) => ({ days: i === tiers.length - 1 ? 0 : parseInt(t.days, 10), rate: parseFloat(t.rate) }))
			: [];
		const input = {
      name: n, rate: r, rateTiers, minimumDays: parseInt(minDays, 10) || 0, durationMonths: d, ltv: !isFixed && ltvBased ? l : 0, ltvBased: isFixed ? false : ltvBased, penal: p, accrualBasis, method, cond: cond.trim(), active, branchId: branchId as number,
			serviceChargeType: chargeType, serviceChargeValue: cv,
			eligibilityMethod: eligibility, fixedRatePerGram: isFixed ? parseFloat(fixedRate) : 0,
			additionalCharges: extras.map((x) => ({ label: x.label.trim(), type: x.type, value: parseFloat(x.value), mode: x.mode })),
		};
		setSaving(true);
		setErr("");
		setFe({});
		try {
			if (s) await updateScheme(s.id, input);
			else await createScheme(input);
			onSaved();
			closeModal();
			toast(s ? `Scheme "${n}" updated` : `Scheme "${n}" created`);
		} catch (e) {
			const msg = e instanceof Error ? e.message : "Failed to save scheme.";
			const field = fieldForMessage(msg, SERVER_FIELDS);
			if (field) fail(field, msg); else setErr(msg);
		} finally {
			setSaving(false);
		}
	}); }

	const statusField = (
		<div><label className="f">Status</label>
			<Select options={STATUS_OPTIONS} value={active ? "1" : "0"} onChange={(v) => setActive(v === "1")} /></div>
	);
	const accrualField = (
		<div><label className="f">Accrual Method</label>
			<Select options={ACCRUAL_OPTIONS} value={accrualBasis} onChange={(v) => setAccrualBasis(v as AccrualBasis)} /></div>
	);
	const penalField = (
		<div className={fe.penal ? "has-err" : undefined}><label className="f">Penal Charges (% p.a.) *</label>
			<input className="inp" inputMode="decimal" placeholder="e.g. 24" value={penal} onChange={(e) => { setPenal(cleanNum(e.target.value, true)); clearFe("penal"); }} /><FieldError msg={fe.penal} /></div>
	);
	const branchField = (
		<div className={fe.branch ? "has-err" : undefined}><label className="f">Branch *</label>
			{canViewAllBranches ? (
				<Select
					disabled={branchLocked}
					options={branches.map((b) => ({ value: String(b.id), label: b.name }))}
					value={branchId ? String(branchId) : ""}
					onChange={(v) => { setBranchId(v ? Number(v) : ""); clearFe("branch"); }}
					placeholder="Select branch…"
				/>
			) : (
				// Non-admins are confined to their own branch — the backend
				// enforces this regardless, so the field is locked rather
				// than offering a choice they can't actually use.
				<Select
					options={[{ value: String(branchId || ""), label: s?.branchName || "Your branch" }]}
					value={String(branchId || "")}
					onChange={() => {}}
					disabled
				/>
			)}<FieldError msg={fe.branch} /></div>
	);

	return (
		<>
			<div className="hd"><h3>{s ? "Edit Scheme — " + s.name : "New Loan Scheme"}</h3><button className="x" onClick={closeModal}>×</button></div>
			<div className="bd bd-scroll">
				{/* Basics, then Interest, then Charges & status. Method and Minimum
						Period keep their place whichever method is picked; only the rate
						row swaps between one rate and the rate ladder. */}
				<div className="frow c2 scheme-frow">
					<div className={fe.name ? "has-err" : undefined}><label className="f">Scheme Name *</label><input className="inp" placeholder="e.g. Swarna Premium" value={name} onChange={(e) => { setName(e.target.value); clearFe("name"); }} /><FieldError msg={fe.name} /></div>
					{showBranch ? branchField : statusField}
				</div>
				<div className="frow c2 scheme-frow">
					<div className={fe.duration ? "has-err" : undefined}><label className="f">Loan Duration (months) *</label>
						<input className="inp" inputMode="numeric" placeholder="e.g. 12" value={duration} onChange={(e) => { setDuration(cleanNum(e.target.value, false)); clearFe("duration"); }} /><FieldError msg={fe.duration} /></div>
          {isFixed
            ? <div className={fe.fixedRate ? "has-err" : undefined}><label className="f">Fixed Rate per gram (₹) *</label><input className="inp" inputMode="decimal" placeholder="e.g. 4375" value={fixedRate} onChange={(e) => { setFixedRate(cleanNum(e.target.value, true)); clearFe("fixedRate"); }} /><FieldError msg={fe.fixedRate} /></div>
            : ltvBased
            ? <div className={fe.ltv ? "has-err" : undefined}><label className="f">LTV (%) *</label><input className="inp" inputMode="numeric" placeholder="e.g. 90" value={ltv} onChange={(e) => { setLtv(cleanNum(e.target.value, false)); clearFe("ltv"); }} /><FieldError msg={fe.ltv} /></div>
            : null}
				</div>
        {eligibilityOptions.length > 1 && (
          <div className="frow c2 scheme-frow">
            <div><label className="f">Scheme Type</label>
              <Select options={eligibilityOptions} value={eligibility} onChange={(v) => { setEligibility(v as EligibilityMethod); clearFe("ltv"); clearFe("fixedRate"); }} /></div>
            <div />
          </div>
        )}
        {isFixed ? (
          <p style={{ color: "var(--muted)", fontSize: 12.5, margin: "0 0 12px" }}>Eligible amount = fixed rate × net weight. It does not depend on the day's gold rate or the purity.</p>
        ) : (
        <label className="tgl">
          <input type="checkbox" checked={ltvBased} onChange={(e) => { setLtvBased(e.target.checked); clearFe("ltv"); }} />
          <span className="track" />
          Loan amount is limited by gold LTV
        </label>
        )}
        <div className="scheme-sec">Interest</div>
        <div className="frow c2 scheme-frow">
          <div><label className="f">Calculation Method</label>
            <Select options={methodOptions} value={method} onChange={setMethod} /></div>
          <div><label className="f">Minimum Period (days)</label><input className="inp" inputMode="numeric" value={minDays} onChange={(e) => setMinDays(cleanNum(e.target.value, false))} /></div>
        </div>
        {!isMultiple && (
          <>
            <div className="frow c2 scheme-frow">
              <div className={fe.rate ? "has-err" : undefined}><label className="f">Interest Rate (% p.a.) *</label><input className="inp" inputMode="decimal" placeholder="12.5" value={rate} onChange={(e) => { setRate(cleanNum(e.target.value, true)); clearFe("rate"); }} /><FieldError msg={fe.rate} /></div>
              {accrualField}
            </div>
            <div className="frow c2 scheme-frow">
              {penalField}
              <div />
            </div>
          </>
        )}
        {isMultiple && (
          <div className={fe.tiers ? "has-err scheme-frow" : "scheme-frow"} style={{ marginBottom: 12 }}>
            <label className="f">Rate ladder *</label>
            <div style={{ border: "1px solid var(--line)", borderRadius: 10 }}>
              <div style={{ display: "grid", gridTemplateColumns: "28px 1fr 1fr 28px", gap: 10, padding: "8px 12px", fontSize: 11.5, color: "var(--muted)", borderBottom: "1px solid var(--line)" }}>
                <span>#</span><span>If interest unpaid for (days)</span><span>Rate (% p.a.)</span><span />
              </div>
              {tiers.map((t, i) => {
                const last = i === tiers.length - 1;
                const patch = (p: Partial<TierDraft>) => { setTiers((cur) => cur.map((x, j) => (j === i ? { ...x, ...p } : x))); clearFe(`tier${i}`); };
                return (
                  <div key={i} className={fe[`tier${i}`] ? "has-err" : undefined} style={{ padding: "8px 12px", borderTop: i ? "1px dashed var(--line)" : undefined }}>
                  <div style={{ display: "grid", gridTemplateColumns: "28px 1fr 1fr 28px", gap: 10, alignItems: "center" }}>
                    <span style={{ color: "var(--accent-deep)", fontSize: 12 }}>{i + 1}</span>
                    {last
                      ? <div className="inp" style={{ color: "var(--muted)", fontStyle: "italic" }}>Thereafter</div>
                      : <input className="inp" inputMode="numeric" placeholder="e.g. 90" value={t.days} onChange={(e) => patch({ days: cleanNum(e.target.value, false) })} />}
                    <input className="inp" inputMode="decimal" placeholder="e.g. 12" value={t.rate} onChange={(e) => patch({ rate: cleanNum(e.target.value, true) })} />
                    <button type="button" className="btn plain sm" aria-label={`Remove row ${i + 1}`} disabled={tiers.length <= 2}
                      onClick={() => { setTiers((cur) => cur.filter((_, j) => j !== i)); setFe({}); }}>✕</button>
                  </div>
                  <FieldError msg={fe[`tier${i}`]} />
                  </div>
                );
              })}
              <div style={{ padding: "8px 12px" }}>
                <button type="button" className="btn ghost sm" onClick={() => { setTiers((cur) => [...cur.slice(0, -1), { days: "", rate: "" }, cur[cur.length - 1]]); clearFe("tiers"); }}>+ Add rate row</button>
              </div>
            </div>
            <FieldError msg={fe.tiers} />
          </div>
        )}
        {isMultiple && (
          <div className="frow c2 scheme-frow">
            {accrualField}
            {penalField}
          </div>
        )}
        <div className="scheme-sec">Charges &amp; status</div>
        <div className="frow c2 scheme-frow">
          <div><label className="f">Service Charge</label>
            <Select options={CHARGE_TYPE_OPTIONS} value={chargeType} onChange={(v) => setChargeType(v as ServiceChargeType)} /></div>
          {chargeType !== "None" && (
            <div className={fe.charge ? "has-err" : undefined}><label className="f">{chargeType === "Flat" ? "Charge Amount (₹) *" : "Charge (% of principal) *"}</label>
              <input
                className="inp" inputMode="decimal"
                placeholder={chargeType === "Flat" ? "e.g. 500" : "e.g. 2"}
                value={chargeValue} onChange={(e) => { setChargeValue(cleanNum(e.target.value, true)); clearFe("charge"); }}
              /><FieldError msg={fe.charge} /></div>
          )}
        </div>
        <div className={fe.extra ? "has-err scheme-frow" : "scheme-frow"} style={{ marginBottom: 12 }}>
          <label className="f">Additional charges</label>
          {extras.length > 0 && (
            <div style={{ border: "1px solid var(--line)", borderRadius: 10 }}>
              <div style={{ display: "grid", gridTemplateColumns: "1.4fr 1fr 0.8fr 1.4fr 28px", gap: 10, padding: "8px 12px", fontSize: 11.5, color: "var(--muted)", borderBottom: "1px solid var(--line)" }}>
                <span>Name</span><span>Type</span><span>Value</span><span>Collected</span><span />
              </div>
              {extras.map((x, i) => {
                const patch = (p: Partial<ExtraDraft>) => { setExtras((cur) => cur.map((y, j) => (j === i ? { ...y, ...p } : y))); clearFe("extra"); };
                return (
                  <div key={i} style={{ display: "grid", gridTemplateColumns: "1.4fr 1fr 0.8fr 1.4fr 28px", gap: 10, alignItems: "center", padding: "8px 12px", borderTop: i ? "1px dashed var(--line)" : undefined }}>
                    <input className="inp" placeholder="e.g. Appraisal Fee" maxLength={60} value={x.label} onChange={(e) => patch({ label: e.target.value })} />
                    <Select options={EXTRA_TYPE_OPTIONS} value={x.type} onChange={(v) => patch({ type: v as "Flat" | "Percent" })} />
                    <input className="inp" inputMode="decimal" placeholder={x.type === "Flat" ? "500" : "1"} value={x.value} onChange={(e) => patch({ value: cleanNum(e.target.value, true) })} />
                    <Select options={EXTRA_MODE_OPTIONS} value={x.mode} onChange={(v) => patch({ mode: v as ServiceChargeMode })} />
                    <button type="button" className="btn plain sm" aria-label={`Remove charge ${i + 1}`} onClick={() => { setExtras((cur) => cur.filter((_, j) => j !== i)); clearFe("extra"); }}>✕</button>
                  </div>
                );
              })}
            </div>
          )}
          <div style={{ marginTop: extras.length ? 8 : 0 }}>
            <button type="button" className="btn ghost sm" disabled={extras.length >= MAX_EXTRA_CHARGES} onClick={() => setExtras((cur) => [...cur, { label: "", type: "Flat", value: "", mode: "WithheldFromPayout" }])}>+ Add charge</button>
          </div>
          <FieldError msg={fe.extra} />
        </div>
        {/* Status sits up beside the name when there's no branch field. */}
        {showBranch && (
          <div className="frow c2 scheme-frow">
            {statusField}
            <div />
          </div>
        )}
        <div className="frow scheme-frow"><div><label className="f">Applicable Conditions</label>
          <NoteField value={cond} onChange={setCond} placeholder="e.g. Interest payable monthly; penal 24% p.a. after due" /></div></div>
        <div className="notice"><Icon name="shield" /> Scheme changes are restricted to authorized administrators and recorded in the audit trail.</div>
        <p style={{ color: "var(--red)", fontSize: 12.5, minHeight: 16, marginTop: 8 }}>{err}</p>
      </div>
      <div className="ft">
        <button className="btn" onClick={save} disabled={saving}><Icon name="check" /> {saving ? "Saving…" : s ? "Save Changes" : "Create Scheme"}</button>
      </div>
    </>
  );
}
