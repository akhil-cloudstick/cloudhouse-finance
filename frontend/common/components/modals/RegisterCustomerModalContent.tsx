"use client";

import { panLiveError, PAN_RE, AADHAAR_RE, PAN_MESSAGE, AADHAAR_MESSAGE, EMAIL_RE, stripDigits } from "@/common/utils/kyc";
import { useEffect, useRef, useState } from "react";
import { ageFromDob } from "@/common/utils/format";
import { useModal } from "@/common/components/ModalProvider";
import { useToast } from "@/common/components/ToastProvider";
import { Select } from "@/common/components/ui/Select";
import { FileInput } from "@/common/components/ui/FileInput";
import { DatePicker } from "@/common/components/ui/DatePicker";
import { Icon } from "@/common/components/Icon";
import { createCustomer, uploadFile } from "@/modules/customers/services/customerService";
import { type CustomerView } from "@/modules/customers/types/customer-types";
import { getInvestor, getInvestorAadhaarFull, sameIdentityMatches, checkBorrowerIdentity } from "@/modules/investments/services/investorService";
import { SameInvestorModalContent } from "@/modules/investments/components/SameInvestorModalContent";
import { listActiveBranches } from "@/modules/branches/services/branchService";
import { type BranchView } from "@/modules/branches/types/branch-types";
import { useBranding } from "@/common/providers/BrandingProvider";
import { useLockedBranchId, useShowBranch } from "@/common/hooks/use-branch-switch";
import { navigate } from "@/common/services/appRoutes";
import { useCanOpenRoute } from "@/common/hooks/use-can-open-route";
import { singleFlight } from "@/common/utils/singleFlight";
import { FieldError, fieldForMessage } from "@/common/components/ui/FieldError";

// Which field a server message is about, by its words (first match wins).
const SERVER_FIELDS: Record<string, RegExp> = {
	pan: /\bpan\b/i, aadhaar: /aadhaar/i, email: /email/i, phone: /^(?!.*nominee).*(phone|mobile)/i, branch: /branch/i, name: /^(?!.*(nominee|father)).*\bname\b/i,
};

type RegisterCustomerModalContentProps = {
	// Full standalone "Register Customer" flow (Customers.modules/dashboard/pages/DashboardPage.tsx):
	// closes the modal itself, toasts, and navigates to the new customer.
	onSaved?: () => void;
	// Inline flow (NewPersonalLoanModal.tsx): hands the created customer back
	// to the caller instead — the caller stays on its own form and decides
	// what happens next, so this modal must not close itself or navigate.
	onCreated?: (customer: CustomerView) => void;
};

/* Ported from legacy/app.js's `openCustomerModal()` / `saveCustomer()`. Now
 * calls the Go backend (`POST /api/v1/customers`) instead of writing to the
 * localStorage mock store — see the Customer Module stage-1 plan. Every
 * field the plan calls for is collected here: personal/KYC details, PAN,
 * Aadhaar (encrypted server-side, never stored/returned in plaintext),
 * identity/address proof, supporting KYC docs, and nominee info. KYC/PAN/
 * Aadhaar status all come back "Verified" immediately — no live Setu/
 * DigiLocker call happens yet (stage-1 stub, see backend/internal/customer).
 *
 * Canonical customer-registration modal — also used by the personal-loan
 * "+ Add new customer" flow (NewPersonalLoanModal.tsx) via `onCreated`,
 * which used to have its own near-duplicate form (CreateCustomerModal.tsx).
 * The personal-loan-only fields it collected (Father's Name/Age/DOB/
 * District/Taluk/Village/Place/Pin Code) live in the collapsed "Additional
 * Information" section below — optional everywhere, including here. */
export function RegisterCustomerModalContent({
	onSaved,
	onCreated,
}: RegisterCustomerModalContentProps) {
  const { closeModal } = useModal();
  const canOpen = useCanOpenRoute();
  const toast = useToast();

	const [name, setName] = useState("");
	const [phone, setPhone] = useState("");
	const [email, setEmail] = useState("");
	const [branches, setBranches] = useState<BranchView[]>([]);
	// Single-branch business: the one branch is preselected and the picker locked.
	const { singleBranch } = useBranding();
	// Single-branch plan: no branch is ever shown — the field is not rendered.
	const showBranch = useShowBranch();
	// Locked (and defaulted) to the global branch selection when one is
	// active, the same way a single-branch business locks it.
	const lockedBranchId = useLockedBranchId();
	const branchLocked = singleBranch || lockedBranchId != null;
	const [branchId, setBranchId] = useState<number | "">(lockedBranchId || "");
	const [addr, setAddr] = useState("");
	const [pan, setPan] = useState("");
	const [aadhaar, setAadhaar] = useState("");
	const [nomineeName, setNomineeName] = useState("");
	const [nomineeRelation, setNomineeRelation] = useState("");
	const [nomineePhone, setNomineePhone] = useState("");

	const [photoFile, setPhotoFile] = useState<File | null>(null);
	const [identityProofFile, setIdentityProofFile] = useState<File | null>(null);
	const [addressProofFile, setAddressProofFile] = useState<File | null>(null);
	const [kycDocFile, setKycDocFile] = useState<File | null>(null);

	// "Additional Information" — collapsed by default, all optional. Ported
	// from the now-retired CreateCustomerModal.tsx (personal-loan-only form).
	const [showAdditional, setShowAdditional] = useState(false);
	const [fatherName, setFatherName] = useState("");
	const [dob, setDob] = useState("");
	const [district, setDistrict] = useState("");
	const [taluk, setTaluk] = useState("");
	const [village, setVillage] = useState("");
	const [place, setPlace] = useState("");
	const [pinCode, setPinCode] = useState("");

	const [err, setErr] = useState("");
	// Validation messages, each shown under the field it is about; `err` keeps the ones that fit no field.
	const [fe, setFe] = useState<Record<string, string>>({});
	const fail = (field: string, msg: string) => { setErr(""); setFe({ [field]: msg }); };
	const clearFe = (field: string) => setFe((cur) => (cur[field] ? { ...cur, [field]: "" } : cur));
	const [saving, setSaving] = useState(false);
  // Set once the user confirms the person is also an existing investor.
  const [sameConfirmed, setSameConfirmed] = useState(false);

	useEffect(() => {
		listActiveBranches()
			.then((list) => { setBranches(list); if (list.length) setBranchId((cur) => cur || list[0].id); })
			.catch(() => setErr("Could not load branches — try again later."));
	}, []);

  // Fills the form with what the investor already has on file; the rest is left for staff to complete.
  async function prefillFromInvestor(id: string) {
    try {
      const i = await getInvestor(id);
      setName(i.name || "");
      setPhone(i.phone || "");
      if (i.address) setAddr(i.address);
      if (i.pan) setPan(i.pan);
      if (i.dob) setDob(i.dob);
      if (i.nomineeName) setNomineeName(i.nomineeName);
      if (i.nomineeRelation) setNomineeRelation(i.nomineeRelation);
      if (i.nomineePhone) setNomineePhone(i.nomineePhone);
      if (i.fatherName) setFatherName(i.fatherName);
      if (i.district) setDistrict(i.district);
      if (i.taluk) setTaluk(i.taluk);
      if (i.village) setVillage(i.village);
      if (i.place) setPlace(i.place);
      if (i.pinCode) setPinCode(i.pinCode);
      if (i.branchId && !lockedBranchId) setBranchId(i.branchId);
      getInvestorAadhaarFull(id).then((a) => { if (a) setAadhaar(a); }).catch(() => {});
      setErr(""); setFe({});
      setSameConfirmed(true);
      toast("Investor details filled in — please complete the remaining fields");
    } catch {
      setErr("Could not load the investor's details.");
    }
  }

  // As soon as a complete phone number, PAN or Aadhaar is typed, ask whether it already belongs to an investor, so the
  // "same person?" question comes up while filling the form and not only when Register is pressed. Each set of values
  // is asked about once; answering "no" is remembered until they change.
  const askedRef = useRef(new Set<string>());
  // The "same person?" question is shown in place of the form (not as a child modal, which unmounts this form and
  // loses what was typed, so the investor's details had nowhere to be filled in).
  const [sameMatches, setSameMatches] = useState<Awaited<ReturnType<typeof checkBorrowerIdentity>> | null>(null);
  useEffect(() => {
    if (sameConfirmed) return;
    const p = phone.trim();
    const pn = pan.trim().toUpperCase();
    const a = aadhaar.trim();
    const phoneOk = /^\d{10}$/.test(p);
    const panOk = PAN_RE.test(pn);
    const aadhaarOk = AADHAAR_RE.test(a);
    if (!phoneOk && !panOk && !aadhaarOk) return;
    const key = `${phoneOk ? p : ""}|${panOk ? pn : ""}|${aadhaarOk ? a : ""}`;
    if (askedRef.current.has(key)) return;
    let live = true;
    const t = setTimeout(() => {
      checkBorrowerIdentity({ phone: phoneOk ? p : "", pan: panOk ? pn : "", aadhaar: aadhaarOk ? a : "" })
        .then((matches) => {
          if (!live) return;
          askedRef.current.add(key);
          const investor = matches.find((m) => m.source === "investor");
          if (!investor) return;
          setSameMatches(matches);
        })
        .catch(() => { /* the check is a convenience — Register still makes the same check on the server */ });
    }, 500);
    return () => { live = false; clearTimeout(t); };
  }, [phone, pan, aadhaar, sameConfirmed]);

	async function save() { return singleFlight("modal:registercustomer:save", async () => {
		const n = name.trim();
		const p = phone.trim();
		setErr(""); setFe({});
		// Every problem is shown at once, each under its own field.
		const errors: Record<string, string> = {};
		if (n.length < 3) errors.name = "Please enter the customer’s full name.";
		// Exactly 10 digits — the input is digit-filtered and capped at 10, and
		// this matches what the mobile register screen enforces. The old
		// /^\d[\d ]{8,}$/ let 9-digit and space-separated numbers through.
		if (!p) errors.phone = "Please enter the customer’s mobile number.";
		else if (!/^\d{10}$/.test(p)) errors.phone = "Please enter a valid 10-digit mobile number.";
		if (!branchId) errors.branch = "Please select a branch.";
		if (pan.trim() && !PAN_RE.test(pan.trim().toUpperCase())) errors.pan = PAN_MESSAGE;
		if (aadhaar.trim() && !AADHAAR_RE.test(aadhaar.trim())) errors.aadhaar = AADHAAR_MESSAGE;
		if (email.trim() && !EMAIL_RE.test(email.trim())) errors.email = "Please enter a valid email address.";
		if (Object.keys(errors).length) { setFe(errors); return; }

		setSaving(true);
		try {
			const [photoUrl, identityProofUrl, addressProofUrl, kycDocumentUrl] = await Promise.all([
				photoFile ? uploadFile(photoFile) : Promise.resolve(""),
				identityProofFile ? uploadFile(identityProofFile) : Promise.resolve(""),
				addressProofFile ? uploadFile(addressProofFile) : Promise.resolve(""),
				kycDocFile ? uploadFile(kycDocFile) : Promise.resolve(""),
			]);

			const c = await createCustomer({
				name: n,
				phone: p,
				email: email.trim().toLowerCase(),
				...(dob ? { dob } : {}),
				address: addr.trim(),
				branchId: Number(branchId),
				photoUrl,
				identityProofUrl,
				addressProofUrl,
				kycDocumentUrl,
				pan: pan.trim().toUpperCase(),
				aadhaar: aadhaar.trim(),
				nomineeName: nomineeName.trim(),
				nomineeRelation: nomineeRelation.trim(),
				nomineePhone: nomineePhone.trim(),
				...(fatherName.trim() ? { fatherName: fatherName.trim() } : {}),
				...(district.trim() ? { district: district.trim() } : {}),
				...(taluk.trim() ? { taluk: taluk.trim() } : {}),
				...(village.trim() ? { village: village.trim() } : {}),
				...(place.trim() ? { place: place.trim() } : {}),
				...(pinCode.trim() ? { pinCode: pinCode.trim() } : {}),
				...(ageFromDob(dob) != null ? { age: ageFromDob(dob)! } : {}),
			}, sameConfirmed, { branchName: branches.find((b) => b.id === Number(branchId))?.name });

			if (onCreated) {
				onCreated(c);
				return;
			}
			onSaved?.();
			closeModal();
			toast(c.code ? `${n} registered — ${c.code} · KYC auto-verified (stage 1 — no live verification yet)` : `${n} registered. The customer code is added once the server is reachable.`);
			// Open the new record only for a role that may view customers (a
			// create-only role stays put rather than hitting the refusal toast).
			if (canOpen("customer")) navigate("customer/" + (c.code || c.id));
		} catch (e) {
      // The phone number, PAN or Aadhaar is already on an investor: nothing is added until the user confirms.
      const matches = sameIdentityMatches(e);
      const investor = matches?.find((m) => m.source === "investor");
      if (matches && investor) {
        toast("Possible duplicate — please confirm before adding");
        setSameMatches(matches);
        return;
      }
      const msg = e instanceof Error ? e.message : "Failed to register customer.";
      const field = fieldForMessage(msg, SERVER_FIELDS);
      if (field) fail(field, msg); else { setFe({}); setErr(msg); }
    } finally {
      setSaving(false);
    }
  }); }

  if (sameMatches) {
    const investor = sameMatches.find((m) => m.source === "investor");
    return (
      <SameInvestorModalContent
        newName={name.trim() || "this person"}
        matches={sameMatches}
        hideNo
        onClose={() => setSameMatches(null)}
        onConfirm={async () => {
          setSameMatches(null);
          if (investor) await prefillFromInvestor(String(investor.id));
        }}
      />
    );
  }

	return (
		<>
			<div className="hd"><h3>Register Customer</h3><button className="x" onClick={closeModal}>×</button></div>
			<div className="bd bd-scroll register-customer-bd">
				<label className="f">Personal Details</label>
				{/* Always a 3-column grid so every input keeps the same width; when the
						branch picker is hidden (single branch) Date of Birth takes its
						slot, otherwise DOB drops to the next row. */}
				<div className="frow c3">
					<div className={fe.name ? "has-err" : undefined}><label className="f">Full Name *</label><input className="inp" placeholder="e.g. Anil Varma" value={name} onChange={(e) => { setName(e.target.value); clearFe("name"); }} /><FieldError msg={fe.name} /></div>
					{/* Digit-filtered on input like Aadhaar below (and like the mobile
							app's register screen), so letters/spaces/punctuation can't be
							typed at all rather than being caught only on save. */}
					<div className={fe.phone ? "has-err" : undefined}><label className="f">Mobile Number *</label><input className="inp" inputMode="numeric" placeholder="10-digit mobile" maxLength={10} value={phone} onChange={(e) => { setPhone(e.target.value.replace(/\D/g, "")); clearFe("phone"); }} /><FieldError msg={fe.phone} /></div>
					<div className={fe.email ? "has-err" : undefined}><label className="f">Email</label><input className="inp" type="email" inputMode="email" autoComplete="off" placeholder="name@example.com" maxLength={160} value={email} onChange={(e) => { setEmail(e.target.value.trim()); setFe((f) => ({ ...f, email: "" })); }} /><FieldError msg={fe.email} /></div>
					{showBranch && (
						<div className={fe.branch ? "has-err" : undefined}><label className="f">Branch *</label>
							<Select
								value={branchId === "" ? "" : String(branchId)}
								onChange={(v) => { setBranchId(v ? Number(v) : ""); clearFe("branch"); }}
								disabled={branchLocked}
								options={branches.map((b) => ({ value: String(b.id), label: b.name }))}
								placeholder="Select branch…"
							/><FieldError msg={fe.branch} />
						</div>
					)}
					<div><label className="f">Date of Birth</label><DatePicker value={dob} onChange={setDob} placeholder="Select date of birth…" max={new Date().toISOString().slice(0, 10)} /></div>
          <div><label className="f">Age</label><input className="inp" readOnly disabled tabIndex={-1} aria-readonly="true" placeholder="Auto from date of birth" value={ageFromDob(dob) ?? ""} style={{ background: "var(--bg-soft, #f6f6f8)", pointerEvents: "none", userSelect: "none", caretColor: "transparent" }} /></div>
					<div><label className="f">Address</label><input className="inp" placeholder="House / street, town, district" value={addr} onChange={(e) => setAddr(e.target.value)} /></div>
          <div className={fe.pan || panLiveError(pan) ? "has-err" : undefined}><label className="f">PAN Number</label><input className="inp" placeholder="ABCDE1234F" maxLength={10} style={{ textTransform: "uppercase" }} value={pan} onChange={(e) => { setPan(e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, "")); clearFe("pan"); }} /><FieldError msg={fe.pan || panLiveError(pan)} /></div>
					<div className={fe.aadhaar ? "has-err" : undefined}><label className="f">Aadhaar Number</label><input className="inp" placeholder="12-digit Aadhaar" maxLength={12} value={aadhaar} onChange={(e) => { setAadhaar(e.target.value.replace(/\D/g, "")); clearFe("aadhaar"); }} /><FieldError msg={fe.aadhaar} /></div>
				</div>

				<label className="f" style={{ marginTop: 6 }}>Documents</label>
				<div className="frow c3">
					<div><label className="f">Customer Photograph</label><FileInput value={photoFile} onChange={setPhotoFile} accept="image/*" camera /></div>
					<div><label className="f">Identity Proof</label><FileInput value={identityProofFile} onChange={setIdentityProofFile} accept="image/*,.pdf" camera /></div>
					<div><label className="f">Address Proof</label><FileInput value={addressProofFile} onChange={setAddressProofFile} accept="image/*,.pdf" camera /></div>
				</div>
				<div className="frow c3">
					<div><label className="f">Supporting KYC Document</label><FileInput value={kycDocFile} onChange={setKycDocFile} accept="image/*,.pdf" camera /></div>
				</div>

				<label className="f" style={{ marginTop: 6 }}>Nominee (optional)</label>
				<div className="frow c3">
					<div><label className="f">Nominee Name</label><input className="inp" placeholder="e.g. Sunitha Varma" value={nomineeName} onChange={(e) => setNomineeName(stripDigits(e.target.value))} /></div>
					<div><label className="f">Relation</label><input className="inp" placeholder="e.g. Spouse" value={nomineeRelation} onChange={(e) => setNomineeRelation(stripDigits(e.target.value))} /></div>
					<div><label className="f">Nominee Mobile Number</label><input className="inp" placeholder="10-digit mobile" inputMode="numeric" maxLength={10} value={nomineePhone} onChange={(e) => setNomineePhone(e.target.value.replace(/\D/g, ""))} /></div>
				</div>
				{/* Collapsed by default — the personal-loan-only fields this used to
						be CreateCustomerModal.tsx's own dedicated form for, kept
						optional here since general (gold-loan) registration never
						required them. */}
				<button
					type="button"
					className="btn plain sm"
					style={{ marginTop: 6, display: "inline-flex", alignItems: "center", gap: 6 }}
					onClick={() => setShowAdditional((v) => !v)}
					aria-expanded={showAdditional}
				>
					<Icon name="chevronDown" style={{ transform: showAdditional ? "rotate(180deg)" : undefined, transition: "transform .15s" }} />
					Additional Information
				</button>
				<div className={`addl-wrap${showAdditional ? " open" : ""}`}>
					<div className="addl-inner">
						<div className="frow c3" style={{ marginTop: 14 }}>
							<div><label className="f">Guardian Name</label><input className="inp" placeholder="e.g. Ravi Varma" value={fatherName} onChange={(e) => setFatherName(stripDigits(e.target.value))} /></div>
							<div><label className="f">District</label><input className="inp" placeholder="e.g. Thrissur" value={district} onChange={(e) => setDistrict(e.target.value)} /></div>
							<div><label className="f">Taluk</label><input className="inp" placeholder="e.g. Kozhikode" value={taluk} onChange={(e) => setTaluk(e.target.value)} /></div>
						</div>
						<div className="frow c3">
							<div><label className="f">Village</label><input className="inp" placeholder="e.g. Feroke" value={village} onChange={(e) => setVillage(e.target.value)} /></div>
							<div><label className="f">Place</label><input className="inp" placeholder="e.g. Feroke" value={place} onChange={(e) => setPlace(e.target.value)} /></div>
							<div><label className="f">Pin Code</label><input className="inp" inputMode="numeric" placeholder="6-digit pin code" maxLength={6} value={pinCode} onChange={(e) => setPinCode(e.target.value.replace(/\D/g, ""))} /></div>
						</div>
					</div>
				</div>
			</div>
			<div className="ft">
					{err && <span className="ft-err" role="alert">{err}</span>}
				<button className="btn" onClick={save} disabled={saving}><Icon name="check" /> {saving ? "Registering…" : "Register Customer"}</button>
			</div>
		</>
	);
}
