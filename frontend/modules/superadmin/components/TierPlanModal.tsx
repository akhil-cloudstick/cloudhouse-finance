"use client";

import { useState } from "react";
import { createTierPlan, deleteTierPlan, updateTierPlan, SuperAdminApiError } from "@/modules/superadmin/services/superadminService";
import { type Tier } from "@/modules/superadmin/types/superadmin-types";
import { ConsoleModal, ModalFoot } from "@/modules/superadmin/kit/components/ConsoleModal";
import { ReasonField } from "@/modules/superadmin/kit/components/ReasonField";
import { Seg } from "@/modules/superadmin/kit/components/Seg";
import { fieldForMessage } from "@/modules/superadmin/kit/common/FieldError";

// Server messages are put on the field they are about, by wording.
const SERVER_FIELDS: Record<string, RegExp> = {
	reason: /reason/i,
	name: /name/i,
	branches: /branch/i,
	licence: /licen[cs]e/i,
	amc: /amc/i,
};

const errText = (err: unknown) => (err instanceof SuperAdminApiError ? err.message : "The action failed.");

// Paise as the rupee amount typed in a field ("" for nothing set).
function rupeesText(paise: number | undefined): string {
	return paise ? String(paise / 100) : "";
}

// A typed rupee amount in paise; empty is 0, anything not a non-negative number is null.
function toPaise(value: string): number | null {
	const v = value.trim() === "" ? 0 : Number(value);
	if (!Number.isFinite(v) || v < 0) return null;
	return Math.round(v * 100);
}

type TierPlanModalProps = { tier: Tier | null; onClose: () => void; onDone: () => void };

/* Creates (tier null) or edits a plan: name, branch limit, licence price, AMC and active.
 * The plan is the same one the CloudHouse ERP sells, so the server saves it here and sends it to the ERP — retrying on
 * its own while the ERP cannot be reached. The Razorpay subscription price is not part of this: "Set price"
 * (TierPriceModal) stays the only way to change it. */
export function TierPlanModal({ tier, onClose, onDone }: TierPlanModalProps) {
	const [name, setName] = useState(tier?.name ?? "");
	const [unlimited, setUnlimited] = useState(tier ? tier.branchQuota === 0 : false);
	const [branches, setBranches] = useState(tier && tier.branchQuota > 0 ? String(tier.branchQuota) : "1");
	const [licence, setLicence] = useState(rupeesText(tier?.license_price_paise));
	const [amc, setAmc] = useState(rupeesText(tier?.amc_paise));
	const [active, setActive] = useState(tier?.isActive ?? true);
	const [reason, setReason] = useState("");
	const [pending, setPending] = useState(false);
	const [error, setError] = useState<string | null>(null);
	const [fe, setFe] = useState<Record<string, string>>({});

	const clearFe = (field: string) => setFe((cur) => (cur[field] ? { ...cur, [field]: "" } : cur));

	async function submit() {
		setError(null);
		const quota = unlimited ? 0 : Number(branches);
		const licencePaise = toPaise(licence);
		const amcPaise = toPaise(amc);
		// Every problem is shown at once, each beside its own field.
		const errors: Record<string, string> = {};
		if (!name.trim()) errors["name"] ??= "A plan name is required.";
		if (!unlimited && (!Number.isInteger(quota) || quota < 1)) errors["branches"] ??= "Enter at least 1 branch, or choose Unlimited.";
		if (licencePaise === null) errors["licence"] ??= "Enter a valid, non-negative amount.";
		if (amcPaise === null) errors["amc"] ??= "Enter a valid, non-negative amount.";
		if (!reason.trim()) errors["reason"] ??= "A reason is required.";
		if (Object.keys(errors).length || licencePaise === null || amcPaise === null) {
			setFe(errors);
			return;
		}
		setFe({});
		setPending(true);
		try {
			const input = { name: name.trim(), branchQuota: quota, isActive: active, licensePricePaise: licencePaise, amcPaise, reason: reason.trim() };
			if (tier) await updateTierPlan(tier.id, input);
			else await createTierPlan(input);
			onDone();
			onClose();
		} catch (err) {
			const msg = errText(err);
			const field = err instanceof SuperAdminApiError ? fieldForMessage(msg, SERVER_FIELDS) : "";
			if (field) setFe({ [field]: msg });
			else setError(msg);
		} finally {
			setPending(false);
		}
	}

	return (
		<ConsoleModal
			title={tier ? `Edit plan — ${tier.name}` : "New plan"}
			onClose={onClose}
			onSubmit={submit}
			foot={<ModalFoot onCancel={onClose} label={tier ? "Save plan" : "Create plan"} pending={pending} />}
		>
			<div className="sa-modal-body">
				<p className="sa-modal-note">
					This plan is the same in the CloudHouse ERP: saving it here saves it there too. If the ERP cannot be reached, it is
					saved here and sent as soon as the ERP answers. The monthly Razorpay price is separate — use “Set price”.
				</p>
				<div className={fe.name ? "sa-field has-err" : "sa-field"}>
					<label>Plan name</label>
					<input
						value={name}
						maxLength={60}
						onChange={(e) => {
							setName(e.target.value);
							clearFe("name");
						}}
						required
						autoFocus
					/>
					{fe.name && <span className="sa-error" role="alert">{fe.name}</span>}
				</div>
				<div className={fe.branches ? "sa-field has-err" : "sa-field"}>
					<label>Branch limit</label>
					<Seg
						value={unlimited ? "unlimited" : "limited"}
						options={[
							["limited", "Limited"],
							["unlimited", "Unlimited"],
						]}
						onChange={(v) => {
							setUnlimited(v === "unlimited");
							clearFe("branches");
						}}
					/>
					{!unlimited && (
						<input
							type="text"
							inputMode="numeric"
							maxLength={6}
							aria-label="Number of branches"
							value={branches}
							onChange={(e) => {
								setBranches(e.target.value.replace(/\D/g, ""));
								clearFe("branches");
							}}
						/>
					)}
					{fe.branches && <span className="sa-error" role="alert">{fe.branches}</span>}
				</div>
				<div className="sa-grid-2">
					<div className={fe.licence ? "sa-field has-err" : "sa-field"}>
						<label>Licence price (₹)</label>
						<input
							type="number"
							min={0}
							step="0.01"
							value={licence}
							onChange={(e) => {
								setLicence(e.target.value);
								clearFe("licence");
							}}
						/>
						{fe.licence && <span className="sa-error" role="alert">{fe.licence}</span>}
					</div>
					<div className={fe.amc ? "sa-field has-err" : "sa-field"}>
						<label>AMC (₹)</label>
						<input
							type="number"
							min={0}
							step="0.01"
							value={amc}
							onChange={(e) => {
								setAmc(e.target.value);
								clearFe("amc");
							}}
						/>
						{fe.amc && <span className="sa-error" role="alert">{fe.amc}</span>}
					</div>
				</div>
				<label className="sa-check">
					<input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} />
					<span>
						Active
						<span className="sa-check-sub">Off marks the plan inactive here and in the ERP; businesses already on it keep it.</span>
					</span>
				</label>
				<ReasonField
					value={reason}
					onChange={(v) => {
						setReason(v);
						clearFe("reason");
					}}
					required
					error={fe.reason}
				/>
				{error && <p className="sa-error">{error}</p>}
			</div>
		</ConsoleModal>
	);
}

type TierDeleteModalProps = { tier: Tier; onClose: () => void; onDone: () => void };

/* Deletes a plan here and in the ERP. A plan a business is on cannot be removed: the server makes it inactive
 * instead, so those businesses keep it. */
export function TierDeleteModal({ tier, onClose, onDone }: TierDeleteModalProps) {
	const [reason, setReason] = useState("");
	const [pending, setPending] = useState(false);
	const [error, setError] = useState<string | null>(null);
	const [fe, setFe] = useState<Record<string, string>>({});

	async function submit() {
		setError(null);
		if (!reason.trim()) {
			setFe({ reason: "A reason is required." });
			return;
		}
		setFe({});
		setPending(true);
		try {
			await deleteTierPlan(tier.id, reason.trim());
			onDone();
			onClose();
		} catch (err) {
			const msg = errText(err);
			if (err instanceof SuperAdminApiError && /reason/i.test(msg)) setFe({ reason: msg });
			else setError(msg);
		} finally {
			setPending(false);
		}
	}

	return (
		<ConsoleModal
			title={`Delete plan — ${tier.name}`}
			onClose={onClose}
			onSubmit={submit}
			foot={<ModalFoot onCancel={onClose} label="Delete plan" pending={pending} danger />}
		>
			<div className="sa-modal-body">
				<p className="sa-modal-note danger">
					The plan is deleted here and in the CloudHouse ERP. If any business is on it, it is made inactive instead and those
					businesses keep it.
				</p>
				<ReasonField
					value={reason}
					onChange={(v) => {
						setReason(v);
						setFe({});
					}}
					required
					error={fe.reason}
				/>
				{error && <p className="sa-error">{error}</p>}
			</div>
		</ConsoleModal>
	);
}
