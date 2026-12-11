package controllers

import (
	"testing"

	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/modules/Loan/models"
)

func TestPartialReleaseDrift(t *testing.T) {
	cases := []struct {
		name                                           string
		outstandingBalance, remainingGoldValue, ltvPct float64
		want                                           float64
	}{
		{
			name:               "collateral comfortably covers balance -> negative",
			outstandingBalance: 5000, remainingGoldValue: 150000, ltvPct: 75,
			want: 5000 - 112500,
		},
		{
			name:               "collateral exactly covers balance -> zero",
			outstandingBalance: 75000, remainingGoldValue: 100000, ltvPct: 75,
			want: 0,
		},
		{
			name:               "balance has drifted above what collateral supports -> positive",
			outstandingBalance: 42300, remainingGoldValue: 50000, ltvPct: 75,
			want: 42300 - 37500,
		},
		{
			name:               "no remaining collateral at all, any balance is pure drift",
			outstandingBalance: 100, remainingGoldValue: 0, ltvPct: 75,
			want: 100,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := &models.Loan{TotalOutstandingBalance: tc.outstandingBalance, SchemeLTVPercent: tc.ltvPct}
			got := partialReleaseDrift(l, tc.remainingGoldValue, 0)
			if diff := got - tc.want; diff > 0.001 || diff < -0.001 {
				t.Fatalf("partialReleaseDrift(%v, %v, %v) = %v, want %v",
					tc.outstandingBalance, tc.remainingGoldValue, tc.ltvPct, got, tc.want)
			}
		})
	}
}

// A Fixed-Amount loan is limited by the net weight left behind times the fixed rate, whatever the gold is worth.
func TestPartialReleaseDriftFixedAmount(t *testing.T) {
	l := &models.Loan{
		TotalOutstandingBalance: 20000,
		SchemeEligibilityMethod: commonModels.EligibilityMethodFixedAmount,
		SchemeFixedRatePerGram:  4375,
	}
	// 4 g left carries 17,500, so a 20,000 balance is 2,500 over, even though the gold is worth far more.
	if got := partialReleaseDrift(l, 999999, 4); got < 2499.99 || got > 2500.01 {
		t.Fatalf("drift = %v, want 2500", got)
	}
	// 5 g left carries 21,875, which covers the balance.
	if got := partialReleaseDrift(l, 0, 5); got > 0 {
		t.Fatalf("drift = %v, want it covered", got)
	}
}

func TestRecalculateTotalsEligibility(t *testing.T) {
	ornaments := []models.Ornament{{NetWeight: 4, GoldValue: 24000}}

	fixed := &models.Loan{SchemeEligibilityMethod: commonModels.EligibilityMethodFixedAmount, SchemeFixedRatePerGram: 4375, SchemeLTVPercent: 0}
	recalculateTotals(fixed, ornaments)
	if fixed.EligibleLoanAmount != 17500 {
		t.Fatalf("fixed 4 g = %v, want 17500", fixed.EligibleLoanAmount)
	}
	recalculateTotals(fixed, []models.Ornament{{NetWeight: 10, GoldValue: 1}})
	if fixed.EligibleLoanAmount != 43750 {
		t.Fatalf("fixed 10 g = %v, want 43750 whatever the gold is worth", fixed.EligibleLoanAmount)
	}
	if !schemeCapped(fixed) {
		t.Fatal("a fixed-amount loan is capped")
	}

	ltv := &models.Loan{SchemeLTVPercent: 75}
	recalculateTotals(ltv, ornaments)
	if ltv.EligibleLoanAmount != 18000 {
		t.Fatalf("ltv = %v, want 18000", ltv.EligibleLoanAmount)
	}
	if schemeCapped(&models.Loan{}) {
		t.Fatal("a scheme with no LTV and no fixed rate has no cap")
	}
}

func TestApplySchemeCharges(t *testing.T) {
	charges := []commonModels.SchemeCharge{
		{Label: "Appraisal Fee", Type: commonModels.ServiceChargeTypeFlat, Value: 200, Mode: commonModels.ServiceChargeModeWithheldFromPayout},
		{Label: "Doc Charge", Type: commonModels.ServiceChargeTypePercent, Value: 1, Mode: commonModels.ServiceChargeModeAddedToPrincipal},
	}
	rows, added := applySchemeCharges(charges, 10000)
	if len(rows) != 2 || rows[0].Amount != 200 || rows[1].Amount != 100 {
		t.Fatalf("rows = %+v", rows)
	}
	if added != 100 {
		t.Fatalf("added to principal = %v, want 100", added)
	}
	l := &models.Loan{AdditionalChargesApplied: rows}
	if additionalChargesTotal(l) != 300 || additionalChargesAdded(l) != 100 {
		t.Fatalf("total %v added %v", additionalChargesTotal(l), additionalChargesAdded(l))
	}
	if r, a := applySchemeCharges(nil, 10000); r != nil || a != 0 {
		t.Fatal("no charges must change nothing")
	}
}
