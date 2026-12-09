package controllers

import (
	"cloudhouse/backend/auth"
	common "cloudhouse/backend/common/controllers"
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/modules/Loan/models"
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

const RiskLoss RiskLevel = "Loss"

var riskEligibleStatuses = []string{
	models.StatusActive, models.StatusDueSoon, models.StatusOverdue, models.StatusClosureRequested,
	"Defaulted", models.StatusAuctionEligible,
}

type RiskLevel string

type LoanRiskRow struct {
	LoanID            uint      `json:"loan_id"`
	LoanNumber        string    `json:"loan_number"`
	CustomerID        uint      `json:"customer_id"`
	CustomerName      string    `json:"customer_name"`
	Status            string    `json:"status"`
	PrincipalAmount   float64   `json:"principal_amount"`
	OutstandingAmount float64   `json:"outstanding_amount"`
	// TotalOwed is principal + interest + penal interest + fee still owed; the risk level compares the gold with it.
	TotalOwed      float64 `json:"total_owed"`
	TotalNetWeight float64 `json:"total_net_weight"`
	CurrentGoldValue  float64   `json:"current_gold_value"`
	RiskLevel         RiskLevel `json:"risk_level"`
}

type RiskAssessmentFilter struct {
	// Statuses and RiskLevels each match any of their values; empty means no restriction (all eligible statuses).
	Statuses    []string
	BranchScope *uint
	RiskLevels  []RiskLevel
	OpenedFrom  *time.Time
	OpenedTo    *time.Time
	Query       string
	Limit       int
	Offset      int
}

type RiskAssessmentResult struct {
	Items   []LoanRiskRow
	Total   int
	Counts  map[RiskLevel]int
	HasMore bool
}

// ClassifyRisk compares the gold's value at today's rate with what the customer owes (principal + interest +
// penal interest + fee): below it is a Loss, within 10% above it is At Risk.
func ClassifyRisk(currentGoldValue, owed float64) RiskLevel {
	if currentGoldValue < owed {
		return RiskLoss
	}
	if currentGoldValue < owed*(1+0.10) {
		return RiskAtRisk
	}
	return RiskSafe
}

// currentGoldValue is the loan's unreleased ornaments at the given (today's) gold rate.
func currentGoldValue(l *models.Loan, rate *commonModels.GoldRate) float64 {
	var v float64
	for _, o := range l.Ornaments {
		if o.ReleasedAt != nil {
			continue
		}
		r, err := rateForPurity(rate, o.Purity)
		if err != nil {
			continue
		}
		v += o.NetWeight * r
	}
	return math.Round(v*100) / 100
}

// applyTodayValuation sets the loan's value at today's rate, the owed amount as a percentage of it and the risk
// level. Call it after enrichLoan (it needs TotalOutstandingBalance). A nil rate (none published) or a loan that is
// not open leaves the fields empty.
func applyTodayValuation(l *models.Loan, rate *commonModels.GoldRate) {
	if rate == nil || l.ApprovalStage != models.ApprovalStageApproved || !riskStatusAllowed(l.Status) {
		return
	}
	value := currentGoldValue(l, rate)
	l.CurrentGoldValue = &value
	if value > 0 {
		ltv := math.Round(l.TotalOutstandingBalance/value*10000) / 100
		l.CurrentLTVPercent = &ltv
	}
	l.RiskLevel = string(ClassifyRisk(value, l.TotalOutstandingBalance))
}

// latestRateOrNil is today's gold rate for valuation, or nil when none has been published yet.
func latestRateOrNil(ctx context.Context) *commonModels.GoldRate {
	rate, err := common.FindLatest(ctx)
	if err != nil {
		return nil
	}
	return rate
}

func listLoanRiskAssessment(ctx context.Context, f RiskAssessmentFilter) (*RiskAssessmentResult, error) {
	rate, err := common.FindLatest(ctx)
	if err != nil {
		return nil, common.NewBadRequest("no gold rate has been published yet")
	}
	lf := LoanFilter{
		BranchScope: f.BranchScope,
		OpenedFrom:  f.OpenedFrom,
		OpenedTo:    f.OpenedTo,
	}
	if len(f.Statuses) > 0 {
		lf.StatusIn = f.Statuses
	} else {
		lf.StatusIn = riskEligibleStatuses
	}
	loans, _, err := FindLoans(ctx, lf)
	if err != nil {
		return nil, err
	}
	rows := make([]LoanRiskRow, 0, len(loans))
	counts := map[RiskLevel]int{RiskLoss: 0, RiskAtRisk: 0, RiskSafe: 0}
	for i := range loans {
		l := &loans[i]
		// enrichLoan fills TotalOutstandingBalance (principal + interest + penal + fee), the amount the gold must cover.
		enrichLoan(ctx, l)
		currentValue := currentGoldValue(l, rate)
		level := ClassifyRisk(currentValue, l.TotalOutstandingBalance)
		// Search covers every column the table shows (loan, customer, status, the amounts, the weight, the risk level).
		if f.Query != "" && !common.MatchesSearch(f.Query, l.LoanNumber, l.Customer.Name, l.Status, string(level),
			fmt.Sprintf("%.2f", l.PrincipalAmount), fmt.Sprintf("%.2f", l.OutstandingAmount),
			fmt.Sprintf("%.2f", l.TotalOutstandingBalance),
			fmt.Sprintf("%.3f", l.TotalNetWeight), fmt.Sprintf("%.2f", currentValue)) {
			continue
		}
		counts[level]++
		if len(f.RiskLevels) > 0 && !slices.Contains(f.RiskLevels, level) {
			continue
		}
		rows = append(rows, LoanRiskRow{
			LoanID:            l.ID,
			LoanNumber:        l.LoanNumber,
			CustomerID:        l.CustomerID,
			CustomerName:      l.Customer.Name,
			Status:            l.Status,
			PrincipalAmount:   l.PrincipalAmount,
			OutstandingAmount: l.OutstandingAmount,
			TotalOwed:         l.TotalOutstandingBalance,
			TotalNetWeight:    l.TotalNetWeight,
			CurrentGoldValue:  currentValue,
			RiskLevel:         level,
		})
	}
	total := len(rows)
	items := rows
	hasMore := false
	if f.Limit > 0 {
		start := f.Offset
		if start > total {
			start = total
		}
		end := start + f.Limit
		if end > total {
			end = total
		}
		items = rows[start:end]
		hasMore = end < total
	}
	return &RiskAssessmentResult{Items: items, Total: total, Counts: counts, HasMore: hasMore}, nil
}

func riskStatusAllowed(status string) bool {
	for _, s := range riskEligibleStatuses {
		if s == status {
			return true
		}
	}
	return false
}

func riskLevelAllowed(v string) bool {
	switch RiskLevel(v) {
	case RiskSafe, RiskAtRisk, RiskLoss:
		return true
	default:
		return false
	}
}

func ListRiskAssessment(c echo.Context) error {
	ctx := auth.RequestContext(c)
	// Both filters take one value or a comma-separated list.
	statuses := splitCSV(c.QueryParam("status"))
	var riskLevels []RiskLevel
	for _, v := range splitCSV(c.QueryParam("risk_level")) {
		if !riskLevelAllowed(v) {
			return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid risk_level"})
		}
		riskLevels = append(riskLevels, RiskLevel(v))
	}
	page, limit, offset := common.PageParams(c)
	for _, s := range statuses {
		if !riskStatusAllowed(s) {
			return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid status"})
		}
	}
	from, to, ok := parseOpenedRange(c)
	if !ok {
		return nil
	}
	f := RiskAssessmentFilter{
		Statuses:    statuses,
		RiskLevels:  riskLevels,
		BranchScope: auth.GetBranchScope(c),
		OpenedFrom:  from,
		OpenedTo:    to,
		Query:       strings.TrimSpace(c.QueryParam("search")),
	}
	f.Limit, f.Offset = limit, offset
	result, err := listLoanRiskAssessment(ctx, f)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.SuccessPage(c, page, limit, int64(result.Total), result.Items, echo.Map{
		"counts": echo.Map{
			"loss":    result.Counts[RiskLoss],
			"at_risk": result.Counts[RiskAtRisk],
			"safe":    result.Counts[RiskSafe],
		},
	})
}
