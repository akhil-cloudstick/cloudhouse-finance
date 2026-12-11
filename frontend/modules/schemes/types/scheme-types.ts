

/* Shape returned by the Go backend (backend/internal/scheme/model.go). A
 * scheme's tenure is a real field now — no more start/end date window. */
export type ServiceChargeType = "None" | "Flat" | "Percent";
export type ServiceChargeMode = "WithheldFromPayout" | "AddedToPrincipal";
/* How a scheme limits the loan: "ltv" is a share of the gold value; "fixed_amount" is a fixed rupee value per gram of
 * net weight, whatever the gold rate or purity. */
export type EligibilityMethod = "ltv" | "fixed_amount";
/* One named extra charge on a scheme, typed freely by the admin. */
export type SchemeCharge = { label: string; type: "Flat" | "Percent"; value: number; mode: ServiceChargeMode };
/* One step of a "Multiple interest" ladder: the rate applies while interest
 * has been unpaid for up to `days` days. The last step has days 0 (thereafter). */
export type RateTier = { days: number; rate: number };
/* How interest is counted: "daily" = rate ÷ 365 per day; "monthly" = rate ÷ 12
 * per month, and rate ÷ 12 ÷ 30 per leftover day. */
export type AccrualBasis = "daily" | "monthly";
export type BackendScheme = {
	id: number;
	// The id the PC gave a scheme made while the server was unreachable.
	uuid?: string;
	code: string;
	name: string;
	interestRate: number;
	rateTiers?: RateTier[] | null;
	minimumDays?: number;
	durationMonths: number;
	ltvPercent: number;
  // false: loans on this scheme are not limited by gold value (ltvPercent is 0).
  ltvBased?: boolean;
	interestMethod: string;
	penalRate: number;
	accrualBasis?: AccrualBasis;
	conditions: string;
	isActive: boolean;
	branchId: number;
	branch?: { id: number; name: string; code?: string };
	// Optional charge applied to every loan opened under this scheme — see
	// backend/internal/scheme/model.go's ServiceChargeType*/ServiceChargeMode*
	// constants. serviceChargeValue is a flat rupee amount when Type is
	// "Flat", or a percentage of principal when Type is "Percent"; ignored
	// when Type is "None".
	serviceChargeType?: ServiceChargeType;
	serviceChargeValue?: number;
	serviceChargeMode?: ServiceChargeMode;
	eligibilityMethod?: EligibilityMethod;
	fixedRatePerGram?: number;
	additionalCharges?: SchemeCharge[] | null;
};
/* Shape the Schemes UI renders — closer to how a scheme is described on
 * screen (a tenure in months rather than a start/end validity window). */
export type SchemeView = {
	id: string; // backend numeric id, stringified — used for update/delete/toggle
	code: string;
	name: string;
	rate: number;
	rateTiers: RateTier[];
	minimumDays: number;
	durationMonths: number;
	ltv: number;
  ltvBased: boolean;
	method: string;
	penal: number;
	accrualBasis: AccrualBasis;
	cond: string;
	active: boolean;
	branchId: number;
	branchName: string;
	serviceChargeType: ServiceChargeType;
	serviceChargeValue: number;
	serviceChargeMode: ServiceChargeMode;
	eligibilityMethod: EligibilityMethod;
	fixedRatePerGram: number;
	additionalCharges: SchemeCharge[];
};
export type SchemeFormInput = {
	name: string;
	rate: number;
	rateTiers: RateTier[];
	minimumDays: number;
	durationMonths: number;
	ltv: number;
  ltvBased: boolean;
	method: string;
	penal: number;
	accrualBasis: AccrualBasis;
	cond: string;
	active: boolean;
	branchId: number;
	serviceChargeType: ServiceChargeType;
	serviceChargeValue: number;
	/** Legacy — chosen per loan now; the scheme form no longer sends it. */
	serviceChargeMode?: ServiceChargeMode;
	eligibilityMethod: EligibilityMethod;
	fixedRatePerGram: number;
	additionalCharges: SchemeCharge[];
};
export type SchemeStatementFilters = {
	from?: string; // YYYY-MM-DD
	to?: string; // YYYY-MM-DD
	loanIds?: number[]; // narrows to specific loans; omitted/empty = every loan in range
};
