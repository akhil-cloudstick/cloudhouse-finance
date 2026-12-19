import React, { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Pressable, View } from "react-native";
import { AsyncSelect, C, ConfirmSheet, DateField, Field, FieldRow, Input, PIcon, PrimaryButton, SectionTitle, Sheet, Txt, toast } from "@/common/components/ui";
import { checkBorrowerIdentity, getInvestor, getInvestorAadhaarFull, sameIdentityMatches, type SameIdentityMatch } from "@/modules/investments/services/investorService";
import { FieldErr } from "@/common/components/ErrorText";
import { useShowBranch } from "@/common/hooks/use-branch-switch";
import { listBranchesPage } from "@/modules/branches/services/branchService";
import { UploadField } from "@/common/components/UploadField";
import { useAuth } from "@/common/providers/AuthProvider";
import { createCustomer, updateCustomer } from "@/modules/customers/services/customerService";
import { type CustomerInput, type Customer } from "@/modules/customers/types/customer-types";
import { ApiError } from "@/common/services/httpClient";
import { todayISO } from "@/common/utils/format";

// Same checks as web common/utils/kyc.ts.
const PAN_RE = /^[A-Z]{5}\d{4}[A-Z]$/;
const EMAIL_RE = /^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$/;
const stripDigits = (v: string) => v.replace(/\d/g, "");
// Live PAN check, per keystroke: names the first character out of order (5 letters, 4 digits, 1 letter).
function panLiveError(value: string): string {
  const v = value.toUpperCase();
  for (let i = 0; i < v.length && i < 10; i++) {
    const wantLetter = i < 5 || i === 9;
    if (!(wantLetter ? /[A-Z]/.test(v[i]) : /\d/.test(v[i]))) return "Format: ABCDE1234F";
  }
  return "";
}

// Register / Edit Customer (prototype #register-customer-modal) — one sheet
// for both. Same field set, validation and payload as the old
// customers/new.tsx + customers/edit/[id].tsx routes (and the web
// RegisterCustomerModal / EditCustomerModal):
// - name required, mobile exactly 10 digits, digits-only mobile/Aadhaar/nominee mobile;
// - PAN upper-cased; DOB can't be in the future;
// - the four documents upload on pick (UploadField) so only URLs are sent;
// - edit: Aadhaar starts blank — leaving it blank keeps the on-file number
//   (the backend only re-encrypts when non-empty); document URLs start at the
//   customer's existing values so an untouched one is kept, not wiped.

/** Extra (personal-loan / investor) fields the backend returns with
 * `omitempty`; the PUT is a full replace, so edit re-sends them unchanged. */
type CustomerExtras = Partial<{
  customerType: string;
  fatherName: string;
  district: string;
  taluk: string;
  village: string;
  place: string;
  pinCode: string;
  age: number;
  bankAccountName: string;
  bankAccountNumber: string;
  bankIfsc: string;
}>;

const digits = (t: string) => t.replace(/\D/g, "");
// Go's zero time.Time ("0001-01-01…") means "no DOB on file".
// Whole years since the DOB (blank when there is none).
const ageOf = (dob: string) => {
  if (!dob) return "";
  const b = new Date(+dob.slice(0, 4), +dob.slice(5, 7) - 1, +dob.slice(8, 10));
  const t = new Date();
  const a = t.getFullYear() - b.getFullYear() - (t.getMonth() < b.getMonth() || (t.getMonth() === b.getMonth() && t.getDate() < b.getDate()) ? 1 : 0);
  return a > 0 ? String(a) : "";
};
const isoDate = (v?: string | null) => (v && !v.startsWith("0001") ? v.slice(0, 10) : "");

type CustomerFormSheetProps = {
  visible: boolean;
  onClose: () => void;
  /** Pass to edit; omit to register a new customer. */
  customer?: Customer | null;
  onSaved?: (c: Customer) => void;
};

export function CustomerFormSheet({
  visible,
  onClose,
  customer,
  onSaved,
}: CustomerFormSheetProps) {
  const qc = useQueryClient();
  const { employee } = useAuth();
  const editing = !!customer;
  // Same rule as the web form: the Branch picker is for cross-branch roles on a multi-branch plan, and is
  // required there (the app has no global branch selector).
  const showBranch = useShowBranch();
  const [branch, setBranch] = useState<{ id: number; name: string } | null>(null);

  const [name, setName] = useState("");
  const [phone, setPhone] = useState("");
  const [email, setEmail] = useState("");
  const [dob, setDob] = useState("");
  const [address, setAddress] = useState("");
  const [pan, setPan] = useState("");
  const [aadhaar, setAadhaar] = useState("");
  const [photoUrl, setPhotoUrl] = useState("");
  const [identityProofUrl, setIdentityProofUrl] = useState("");
  const [addressProofUrl, setAddressProofUrl] = useState("");
  const [kycDocumentUrl, setKycDocumentUrl] = useState("");
  const [nomineeName, setNomineeName] = useState("");
  const [nomineeRelation, setNomineeRelation] = useState("");
  const [nomineePhone, setNomineePhone] = useState("");
  // Additional Information — same eight fields as the web
  // RegisterCustomerModal's collapsible section (fatherName … pinCode, dob).
  const [showMore, setShowMore] = useState(false);
  const [fatherName, setFatherName] = useState("");
  const [age, setAge] = useState("");
  const [district, setDistrict] = useState("");
  const [taluk, setTaluk] = useState("");
  const [village, setVillage] = useState("");
  const [place, setPlace] = useState("");
  const [pinCode, setPinCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [tried, setTried] = useState(false);
  // Set once the user confirms the person is also an existing investor: the form is then filled from that investor.
  const [sameConfirmed, setSameConfirmed] = useState(false);
  const askedRef = useRef(new Set<string>());

  // Seed (edit) or clear (register) every time the sheet opens.
  useEffect(() => {
    if (!visible) return;
    const c = customer;
    const x = (c ?? {}) as CustomerExtras;
    setName(c?.name ?? "");
    setBranch(c?.branchId ? { id: c.branchId, name: c.branch?.name ?? "" } : null);
    setPhone(c?.phone ?? "");
    setEmail(c?.email ?? "");
    setDob(isoDate(c?.dob));
    setAddress(c?.address ?? "");
    setPan(c?.pan ?? "");
    setAadhaar("");
    setPhotoUrl(c?.photoUrl ?? "");
    setIdentityProofUrl(c?.identityProofUrl ?? "");
    setAddressProofUrl(c?.addressProofUrl ?? "");
    setKycDocumentUrl(c?.kycDocumentUrl ?? "");
    setNomineeName(c?.nomineeName ?? "");
    setNomineeRelation(c?.nomineeRelation ?? "");
    setNomineePhone(c?.nomineePhone ?? "");
    setFatherName(x.fatherName ?? "");
    setAge(ageOf(isoDate(c?.dob)) || (x.age ? String(x.age) : ""));
    setDistrict(x.district ?? "");
    setTaluk(x.taluk ?? "");
    setVillage(x.village ?? "");
    setPlace(x.place ?? "");
    setPinCode(x.pinCode ?? "");
    setShowMore(!!(x.age || x.fatherName || x.district || x.taluk || x.village || x.place || x.pinCode));
    setError(null);
    setTried(false);
    setSameConfirmed(false);
    askedRef.current.clear();
    // Seed only when the sheet opens or the record changes — not on every new object identity (would wipe typing).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [visible, customer?.id]);

  const phoneOk = /^\d{10}$/.test(phone.trim());
  const aadhaarOk = !aadhaar || /^\d{12}$/.test(aadhaar);
  const panOk = !pan.trim() || PAN_RE.test(pan.trim().toUpperCase());
  const panLive = panLiveError(pan);
  const nameOk = name.trim().length >= 3;
  const emailOk = !email.trim() || EMAIL_RE.test(email.trim());
  // A server message about one field is shown under that field, not at the bottom of the sheet.
  const serverPanErr = error && /\bpan\b/i.test(error) ? error : null;
  const serverAadhaarErr = !serverPanErr && error && /aadhaar/i.test(error) ? error : null;
  const serverPhoneErr = !serverPanErr && !serverAadhaarErr && error && /^(?!.*nominee).*(phone|mobile)/i.test(error) ? error : null;
  const bottomError = serverPanErr || serverAadhaarErr || serverPhoneErr ? null : error;
  // Server messages that are not about a field are raised as a toast.
  useEffect(() => { if (bottomError) toast.error(bottomError); }, [bottomError]);
  const canSave = nameOk && phoneOk && emailOk && aadhaarOk && panOk && (!showBranch || !!branch);

  // Matches of a "same person?" question; only an existing investor counts. "Yes" fills the form from that investor.
  const [dup, setDup] = useState<SameIdentityMatch[] | null>(null);

  // Fills the form with what the investor already has on file; the rest is left for staff to complete.
  async function prefillFromInvestor(id: number) {
    try {
      const i = (await getInvestor(id)) as Customer & CustomerExtras;
      setName(i.name || "");
      setPhone(i.phone || "");
      if (i.email) setEmail(i.email);
      if (i.address) setAddress(i.address);
      if (i.pan) setPan(i.pan);
      if (isoDate(i.dob)) { setDob(isoDate(i.dob)); setAge(ageOf(isoDate(i.dob))); }
      if (i.nomineeName) setNomineeName(i.nomineeName);
      if (i.nomineeRelation) setNomineeRelation(i.nomineeRelation);
      if (i.nomineePhone) setNomineePhone(i.nomineePhone);
      if (i.fatherName) setFatherName(i.fatherName);
      if (i.district) setDistrict(i.district);
      if (i.taluk) setTaluk(i.taluk);
      if (i.village) setVillage(i.village);
      if (i.place) setPlace(i.place);
      if (i.pinCode) setPinCode(i.pinCode);
      if (i.branchId && showBranch) setBranch({ id: i.branchId, name: i.branch?.name ?? `Branch ${i.branchId}` });
      getInvestorAadhaarFull(id).then((a) => { if (a) setAadhaar(a); }).catch(() => {});
      setError(null);
      setSameConfirmed(true);
      toast.success("Investor details filled in", "Please complete the remaining fields.");
    } catch {
      toast.error("Could not load the investor's details", "Try again.");
    }
  }

  // As soon as a complete phone number, PAN or Aadhaar is typed, ask whether it already belongs to an investor,
  // so the "same person?" question comes up while filling the form and not only when Register is pressed.
  useEffect(() => {
    if (!visible || editing || sameConfirmed) return;
    const p = phone.trim();
    const pn = pan.trim().toUpperCase();
    const a = aadhaar.trim();
    const phoneFull = /^\d{10}$/.test(p);
    const panFull = PAN_RE.test(pn);
    const aadhaarFull = /^\d{12}$/.test(a);
    if (!phoneFull && !panFull && !aadhaarFull) return;
    const key = `${phoneFull ? p : ""}|${panFull ? pn : ""}|${aadhaarFull ? a : ""}`;
    if (askedRef.current.has(key)) return;
    let live = true;
    const t = setTimeout(() => {
      checkBorrowerIdentity({ phone: phoneFull ? p : "", pan: panFull ? pn : "", aadhaar: aadhaarFull ? a : "" })
        .then((matches) => {
          if (!live) return;
          askedRef.current.add(key);
          if (matches.some((m) => m.source === "investor")) setDup(matches);
        })
        .catch(() => { /* a convenience only — Register makes the same check on the server */ });
    }, 500);
    return () => { live = false; clearTimeout(t); };
  }, [visible, editing, sameConfirmed, phone, pan, aadhaar]);

  const save = useMutation({
    mutationFn: () => {
      const body: CustomerInput = {
        name: name.trim(),
        phone: phone.trim(),
        email: email.trim().toLowerCase(),
        dob: dob.trim() || undefined,
        address: address.trim() || undefined,
        branchId: branch?.id ?? (customer ? customer.branchId : employee!.branchId),
        pan: pan.trim().toUpperCase() || undefined,
        aadhaar: aadhaar.trim() || undefined,
        nomineeName: nomineeName.trim() || undefined,
        nomineeRelation: nomineeRelation.trim() || undefined,
        nomineePhone: nomineePhone.trim() || undefined,
        photoUrl: photoUrl || undefined,
        identityProofUrl: identityProofUrl || undefined,
        addressProofUrl: addressProofUrl || undefined,
        kycDocumentUrl: kycDocumentUrl || undefined,
        fatherName: fatherName.trim() || undefined,
        age: +age > 0 ? +age : undefined,
        district: district.trim() || undefined,
        taluk: taluk.trim() || undefined,
        village: village.trim() || undefined,
        place: place.trim() || undefined,
        pinCode: pinCode.trim() || undefined,
      };
      if (customer) {
        const x = customer as Customer & CustomerExtras;
        return updateCustomer(customer.id, {
          ...body,
          customerType: x.customerType || undefined,
          bankAccountName: x.bankAccountName || undefined,
          bankAccountNumber: x.bankAccountNumber || undefined,
          bankIfsc: x.bankIfsc || undefined,
        });
      }
      return createCustomer(body, sameConfirmed);
    },
    onSuccess: (c) => {
      qc.invalidateQueries({ queryKey: ["customers"] });
      if (customer) qc.invalidateQueries({ queryKey: ["customer", String(customer.id)] });
      onSaved?.(c);
      onClose();
    },
    onError: (err) => {
      // The phone, PAN or Aadhaar is already on an investor: nothing is added until the user confirms.
      const matches = editing ? null : sameIdentityMatches(err);
      if (matches?.some((m) => m.source === "investor")) return setDup(matches);
      setError(err instanceof ApiError ? err.message : editing ? "Could not update customer." : "Could not register customer.");
    },
  });

  return (
    <Sheet visible={visible} onClose={onClose} title={editing ? "Edit Customer" : "Register Customer"} maxHeightPct={88}>
      <SectionTitle flush>Personal Details</SectionTitle>
      <Field label="Full Name *">
        <Input placeholder="Customer's full name" value={name} onChangeText={(t) => setName(stripDigits(t))} />
        {(name.length > 0 || tried) && !nameOk ? <Txt style={{ fontSize: 11, color: C.red, marginTop: 4 }}>Enter the customer&apos;s full name (at least 3 characters).</Txt> : null}
      </Field>
      <Field label="Mobile Number *">
        <Input placeholder="10-digit mobile number" keyboardType="number-pad" maxLength={10} value={phone} onChangeText={(t) => { setPhone(digits(t)); setError(null); }} />
        {serverPhoneErr ? <Txt style={{ fontSize: 11, color: C.red, marginTop: 4 }}>{serverPhoneErr}</Txt> : tried && !phoneOk ? <Txt style={{ fontSize: 11, color: C.red, marginTop: 4 }}>Enter a valid 10-digit mobile number.</Txt> : null}
      </Field>
      <Field label="Email">
        <Input placeholder="name@example.com" keyboardType="email-address" autoCapitalize="none" autoCorrect={false} maxLength={160} value={email} onChangeText={(t) => { setEmail(t.trim()); setError(null); }} />
        {(tried || email.includes("@")) && !emailOk ? <Txt style={{ fontSize: 11, color: C.red, marginTop: 4 }}>Enter a valid email address.</Txt> : null}
      </Field>
      {showBranch ? (
        <AsyncSelect<{ id: number; name: string; code?: string }>
          label="Branch *"
          placeholder="Select branch…"
          queryKey={["branches", "register-customer"]}
          fetcher={async (q) => (await listBranchesPage({ q: q || undefined, active: true, limit: 20, offset: 0 })).items ?? []}
          selectedLabel={branch?.name ?? ""}
          onSelect={(b) => setBranch({ id: b.id, name: b.name })}
          keyOf={(b) => b.id}
          renderItem={(b) => ({ title: b.name, sub: b.code })}
        />
      ) : null}
      <FieldErr m={tried && showBranch && !branch ? "Select a branch." : undefined} />
      <DateField label="Date of Birth" value={dob} onChange={(v) => { setDob(v); setAge(ageOf(v)); }} max={todayISO()} clearable />
      <Field label="Age">
        <Input placeholder="Auto from date of birth" editable={false} value={ageOf(dob) || age} />
      </Field>
      <Field label="Address">
        <Input placeholder="Full address" value={address} onChangeText={setAddress} />
      </Field>
      <FieldRow>
        <Field label="PAN Number">
          <Input placeholder="ABCDE1234F" autoCapitalize="characters" maxLength={10} value={pan} onChangeText={(t) => { setPan(t.toUpperCase().replace(/[^A-Z0-9]/g, "")); setError(null); }} />
        </Field>
        <Field label="Aadhaar Number">
          <Input
            placeholder={editing && customer?.aadhaarLast4 ? `Blank keeps ••${customer.aadhaarLast4}` : "XXXX XXXX XXXX"}
            keyboardType="number-pad"
            maxLength={12}
            value={aadhaar}
            onChangeText={(t) => setAadhaar(digits(t))}
          />
        </Field>
      </FieldRow>
      {panLive ? <Txt style={{ fontSize: 11, color: C.red, marginTop: -6, marginBottom: 10 }}>{panLive}</Txt> : !panOk ? <Txt style={{ fontSize: 11, color: C.red, marginTop: -6, marginBottom: 10 }}>Please enter a valid PAN (e.g. ABCDE1234F).</Txt> : null}
      {serverPanErr ? <Txt style={{ fontSize: 11, color: C.red, marginTop: -6, marginBottom: 10 }}>{serverPanErr}</Txt> : null}
      {!aadhaarOk ? <Txt style={{ fontSize: 11, color: C.red, marginTop: -6, marginBottom: 10 }}>Aadhaar must be 12 digits.</Txt> : null}
      {serverAadhaarErr ? <Txt style={{ fontSize: 11, color: C.red, marginTop: -6, marginBottom: 10 }}>{serverAadhaarErr}</Txt> : null}

      <SectionTitle flush style={{ marginTop: 16 }}>
        Documents
      </SectionTitle>
      <UploadField label="Customer Photograph" value={photoUrl} onChange={setPhotoUrl} allowPdf={false} emptyText="Tap to add photo" />
      <UploadField label="Identity Proof" value={identityProofUrl} onChange={setIdentityProofUrl} />
      <UploadField label="Address Proof" value={addressProofUrl} onChange={setAddressProofUrl} />
      <UploadField label="Supporting KYC Document" value={kycDocumentUrl} onChange={setKycDocumentUrl} />

      <SectionTitle flush style={{ marginTop: 16 }}>
        Nominee (optional)
      </SectionTitle>
      <Field label="Nominee Name">
        <Input placeholder="Full name" value={nomineeName} onChangeText={(t) => setNomineeName(stripDigits(t))} />
      </Field>
      <FieldRow>
        <Field label="Relation">
          <Input placeholder="e.g. Spouse, Son" value={nomineeRelation} onChangeText={(t) => setNomineeRelation(stripDigits(t))} />
        </Field>
        <Field label="Nominee Mobile Number">
          <Input placeholder="10-digit number" keyboardType="number-pad" maxLength={10} value={nomineePhone} onChangeText={(t) => setNomineePhone(digits(t))} />
        </Field>
      </FieldRow>

      <Pressable style={st.moreToggle} onPress={() => setShowMore((v) => !v)} accessibilityRole="button">
        <View style={showMore ? { transform: [{ rotate: "180deg" }] } : null}>
          <PIcon name="chevdown" color={C.brandDeep} />
        </View>
        <Txt style={st.moreTxt}>Additional Information</Txt>
      </Pressable>
      {showMore ? (
        <>
          <Field label="Guardian Name">
            <Input placeholder="e.g. Ravi Varma" value={fatherName} onChangeText={(t) => setFatherName(stripDigits(t))} />
          </Field>
          <FieldRow>
            <Field label="District">
              <Input placeholder="e.g. Thrissur" value={district} onChangeText={setDistrict} />
            </Field>
            <Field label="Taluk">
              <Input placeholder="e.g. Kozhikode" value={taluk} onChangeText={setTaluk} />
            </Field>
          </FieldRow>
          <FieldRow>
            <Field label="Village">
              <Input placeholder="e.g. Feroke" value={village} onChangeText={setVillage} />
            </Field>
            <Field label="Place">
              <Input placeholder="e.g. Feroke" value={place} onChangeText={setPlace} />
            </Field>
          </FieldRow>
          <Field label="Pin Code">
            <Input placeholder="6-digit pin code" keyboardType="number-pad" maxLength={6} value={pinCode} onChangeText={(t) => setPinCode(digits(t))} />
          </Field>
        </>
      ) : null}

      <PrimaryButton label={editing ? "Save Changes" : "Register Customer"} onPress={() => (canSave ? save.mutate() : setTried(true))} loading={save.isPending} />
      <ConfirmSheet
        visible={!!dup}
        onClose={() => setDup(null)}
        title="Same person?"
        message={
          dup
            ? `This ${[...new Set(dup.flatMap((m) => m.fields))].join(" / ").toLowerCase()} is already on file for the investor ${dup.filter((m) => m.source === "investor").map((m) => `${m.name} (${m.code})`).join(", ")}.

Is ${name.trim() || "this person"} the same person?`
            : ""
        }
        confirmLabel="Yes"
        hideCancel
        onConfirm={() => {
          const investor = dup?.find((m) => m.source === "investor");
          setDup(null);
          if (investor) void prefillFromInvestor(investor.id);
        }}
      />
    </Sheet>
  );
}

const st = {
  moreToggle: { flexDirection: "row" as const, alignItems: "center" as const, gap: 8, paddingVertical: 10, marginTop: 4, marginBottom: 6 },
  moreTxt: { fontSize: 13, fontWeight: "700" as const, color: C.brandDeep },
};
