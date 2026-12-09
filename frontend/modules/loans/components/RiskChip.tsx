"use client";

import type { LoanRiskLevel } from "@/modules/loans/types/loan-types";

// The gold-value risk levels (backend/modules/Loan/controllers/risk.go): Loss = today's gold value is below what is
// owed, At Risk = it covers it by less than 10%, Safe = comfortably covered.
export const RISK_CHIP: Record<LoanRiskLevel, string> = { Safe: "green", AtRisk: "amber", Loss: "red" };
export const RISK_LABEL: Record<LoanRiskLevel, string> = { Safe: "Safe", AtRisk: "At Risk", Loss: "Loss" };

export function RiskChip({ level }: { level: LoanRiskLevel }) {
	return <span className={`chip ${RISK_CHIP[level]}`}>{RISK_LABEL[level]}</span>;
}
