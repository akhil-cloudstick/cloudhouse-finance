package controllers

import (
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/modules/Loan/models"
	"testing"
	"time"
)

func TestClassifyRisk_ComparesGoldWithAmountOwed(t *testing.T) {
	cases := []struct {
		value, owed float64
		want        RiskLevel
	}{
		{90_000, 100_000, RiskLoss},
		{105_000, 100_000, RiskAtRisk},
		{111_000, 100_000, RiskSafe},
	}
	for _, c := range cases {
		if got := ClassifyRisk(c.value, c.owed); got != c.want {
			t.Errorf("ClassifyRisk(%v, %v) = %s, want %s", c.value, c.owed, got, c.want)
		}
	}
}

// The loan is valued at today's rate (not the stored pledge-time value), released ornaments are left out, and the
// risk level uses the whole amount owed — principal plus interest — not the principal alone.
func TestApplyTodayValuation_UsesTodaysRateAndTotalOwed(t *testing.T) {
	released := time.Now()
	l := &models.Loan{
		Status:                  models.StatusActive,
		ApprovalStage:           models.ApprovalStageApproved,
		TotalGoldValue:          120_000, // value at pledge time; must not be used
		OutstandingAmount:       60_000,
		TotalOutstandingBalance: 66_000, // 60,000 principal + 6,000 interest
		Ornaments: []models.Ornament{
			{Purity: "22K", NetWeight: 10},
			{Purity: "22K", NetWeight: 5, ReleasedAt: &released},
		},
	}
	applyTodayValuation(l, &commonModels.GoldRate{K24: 7000, K22: 6500})
	if l.CurrentGoldValue == nil || *l.CurrentGoldValue != 65_000 {
		t.Fatalf("current gold value = %v, want 65000 (10 g × 6500)", l.CurrentGoldValue)
	}
	if l.RiskLevel != string(RiskLoss) {
		t.Errorf("risk = %s, want Loss: gold 65,000 is below the 66,000 owed (principal alone would say At Risk)", l.RiskLevel)
	}
	if l.CurrentLTVPercent == nil || *l.CurrentLTVPercent != 101.54 {
		t.Errorf("LTV today = %v, want 101.54", l.CurrentLTVPercent)
	}
}

func TestApplyTodayValuation_SkipsClosedLoansAndMissingRate(t *testing.T) {
	closed := &models.Loan{Status: models.StatusClosed, ApprovalStage: models.ApprovalStageApproved}
	applyTodayValuation(closed, &commonModels.GoldRate{K24: 7000})
	if closed.CurrentGoldValue != nil || closed.RiskLevel != "" {
		t.Errorf("closed loan got a valuation: %v %s", closed.CurrentGoldValue, closed.RiskLevel)
	}
	open := &models.Loan{Status: models.StatusActive, ApprovalStage: models.ApprovalStageApproved}
	applyTodayValuation(open, nil)
	if open.CurrentGoldValue != nil || open.RiskLevel != "" {
		t.Errorf("no rate published but got a valuation: %v %s", open.CurrentGoldValue, open.RiskLevel)
	}
}
