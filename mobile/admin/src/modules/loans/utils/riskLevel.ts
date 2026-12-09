import { C, type ChipTone } from "@/common/components/ui";
import type { LoanRiskLevel } from "@/modules/loans/types/loan-types";

// The gold-value risk levels (backend/modules/Loan/controllers/risk.go), shared by the Loan Risk screen, the loans
// list and loan detail: Loss = today's gold value is below what is owed, At Risk = it covers it by less than 10%,
// Safe = comfortably covered. Same labels and colours as the web's RiskChip.
export const RISK_LABEL: Record<LoanRiskLevel, string> = { Safe: "Safe", AtRisk: "At Risk", Loss: "Loss" };
export const RISK_TONE: Record<LoanRiskLevel, ChipTone> = { Safe: "active", AtRisk: "due", Loss: "overdue" };

export function riskColor(level: LoanRiskLevel): string {
  return level === "Loss" ? C.red : level === "AtRisk" ? C.amber : C.green;
}

// True for the loans that need a call: Loss or At Risk.
export function needsGoldCall(level?: LoanRiskLevel | null): level is "Loss" | "AtRisk" {
  return level === "Loss" || level === "AtRisk";
}
