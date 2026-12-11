package controllers

import (
	"cloudhouse/backend/auth"
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/config"
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

type schemeRequest struct {
	Name               string                      `json:"name" binding:"required"`
	BranchID           uint                        `json:"branch_id"`
	InterestRate       float64                     `json:"interest_rate"`
	DurationMonths     int                         `json:"duration_months" binding:"required"`
	LTVBased           *bool                       `json:"ltv_based"`
	LTVPercent         float64                     `json:"ltv_percent"`
	InterestMethod     string                      `json:"interest_method"`
	PenalRate          float64                     `json:"penal_rate"`
	AccrualBasis       string                      `json:"accrual_basis"`
	Conditions         string                      `json:"conditions"`
	IsActive           bool                        `json:"is_active"`
	RateTiers          []commonModels.RateTier     `json:"rate_tiers"`
	MinimumDays        int                         `json:"minimum_days"`
	ServiceChargeType  string                      `json:"service_charge_type"`
	ServiceChargeValue float64                     `json:"service_charge_value"`
	ServiceChargeMode  string                      `json:"service_charge_mode"`
	EligibilityMethod  string                      `json:"eligibility_method"`
	FixedRatePerGram   float64                     `json:"fixed_rate_per_gram"`
	AdditionalCharges  []commonModels.SchemeCharge `json:"additional_charges"`
}

type calculateRequest struct {
	GoldWeight float64 `json:"gold_weight" binding:"required"`
	GoldRate   float64 `json:"gold_rate" binding:"required"`
}

type SchemeCreateInput struct {
	Name               string
	BranchID           uint
	InterestRate       float64
	DurationMonths     int
	LTVBased           bool
	LTVPercent         float64
	InterestMethod     string
	PenalRate          float64
	AccrualBasis       string
	Conditions         string
	IsActive           bool
	RateTiers          []commonModels.RateTier
	MinimumDays        int
	ServiceChargeType  string
	ServiceChargeValue float64
	ServiceChargeMode  string
	EligibilityMethod  string
	FixedRatePerGram   float64
	AdditionalCharges  []commonModels.SchemeCharge
}

type SchemeUpdateInput = SchemeCreateInput

type CalculationResult struct {
	GoldWeight      float64 `json:"gold_weight"`
	GoldRate        float64 `json:"gold_rate"`
	GrossGoldValue  float64 `json:"gross_gold_value"`
	LTVPercent      float64 `json:"ltv_percent"`
	EligibleLoanAmt float64 `json:"eligible_loan_amount"`
}

func (req schemeRequest) toInput() SchemeCreateInput {
	return SchemeCreateInput{
		Name:               req.Name,
		BranchID:           req.BranchID,
		InterestRate:       req.InterestRate,
		DurationMonths:     req.DurationMonths,
		LTVBased:           req.LTVBased == nil || *req.LTVBased,
		LTVPercent:         req.LTVPercent,
		InterestMethod:     req.InterestMethod,
		PenalRate:          req.PenalRate,
		AccrualBasis:       req.AccrualBasis,
		RateTiers:          req.RateTiers,
		MinimumDays:        req.MinimumDays,
		Conditions:         req.Conditions,
		IsActive:           req.IsActive,
		ServiceChargeType:  req.ServiceChargeType,
		ServiceChargeValue: req.ServiceChargeValue,
		ServiceChargeMode:  req.ServiceChargeMode,
		EligibilityMethod:  req.EligibilityMethod,
		FixedRatePerGram:   req.FixedRatePerGram,
		AdditionalCharges:  req.AdditionalCharges,
	}
}

func insertScheme(ctx context.Context, s *commonModels.Scheme) error {
	return config.DB.
		WithContext(ctx).Create(s).Error
}

// schemeSearchSQL matches the name or code as text, and the LTV, interest rate or duration only when the search is
// exactly that number ("75" or "75%"). Matching those columns as text made "8" return every scheme with an 8 in
// its rate (e.g. 18%).
const schemeSearchSQL = "(name ILIKE ? OR code ILIKE ? OR ltv_percent = ? OR interest_rate = ? OR duration_months = ?)"

// schemeNumber reads a search like "75" or "75 %" as a number; anything else gives -1, which no scheme column holds.
func schemeNumber(query string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), "%")), 64)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

func findSchemes(ctx context.Context, query string, methods []string, active *bool, branchID *uint, limit, offset int) ([]commonModels.Scheme, int64, error) {
	var schemes []commonModels.Scheme
	q := config.DB.
		WithContext(ctx).Preload("Branch").Order("id asc")
	if query != "" {
		like := "%" + query + "%"
		q = q.Where(schemeSearchSQL, like, like, schemeNumber(query), schemeNumber(query), schemeNumber(query))
	}
	if len(methods) > 0 {
		q = q.Where("interest_method IN ?", methods)
	}
	if active != nil {
		q = q.Where("is_active = ?", *active)
	}
	if branchID != nil {
		q = q.Where("branch_id = ?", *branchID)
	}
	var total int64
	if limit > 0 {
		if err := q.Session(&gorm.Session{}).Model(&commonModels.Scheme{}).Count(&total).Error; err != nil {
			return nil, 0, err
		}
		q = q.Limit(limit).Offset(offset)
	}
	err := q.Find(&schemes).Error
	return schemes, total, err
}

func findActive(ctx context.Context, query string, branchID *uint, limit, offset int) ([]commonModels.Scheme, int64, error) {
	var schemes []commonModels.Scheme
	q := config.DB.
		WithContext(ctx).Where("is_active = ?", true).Order("id asc")
	if query != "" {
		like := "%" + query + "%"
		q = q.Where(schemeSearchSQL, like, like, schemeNumber(query), schemeNumber(query), schemeNumber(query))
	}
	if branchID != nil {
		q = q.Where("branch_id = ?", *branchID)
	}
	var total int64
	if limit > 0 {
		if err := q.Session(&gorm.Session{}).Model(&commonModels.Scheme{}).Count(&total).Error; err != nil {
			return nil, 0, err
		}
		q = q.Limit(limit).Offset(offset)
	}
	err := q.Find(&schemes).Error
	return schemes, total, err
}

func findInactive(ctx context.Context) ([]commonModels.Scheme, error) {
	var schemes []commonModels.Scheme
	err := config.DB.
		WithContext(ctx).Where("is_active = ?", false).Order("id asc").Find(&schemes).Error
	return schemes, err
}

func FindSchemeByID(ctx context.Context, id uint) (*commonModels.Scheme, error) {
	var s commonModels.Scheme
	if err := config.DB.
		WithContext(ctx).Preload("Branch").First(&s, id).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

func persistScheme(ctx context.Context, s *commonModels.Scheme) error {
	return config.DB.
		WithContext(ctx).Save(s).Error
}

func hardDelete(ctx context.Context, id uint) error {
	return config.DB.
		WithContext(ctx).Unscoped().Delete(&commonModels.Scheme{}, id).Error
}

func countSchemeReferences(ctx context.Context, id uint) (loans, drafts int64, err error) {
	db := config.DB.
		WithContext(ctx)
	if err = db.Raw("SELECT COUNT(*) FROM loans WHERE scheme_id = ?", id).Scan(&loans).Error; err != nil {
		return 0, 0, err
	}
	if err = db.Raw("SELECT COUNT(*) FROM loan_drafts WHERE scheme_id = ?", id).Scan(&drafts).Error; err != nil {
		return 0, 0, err
	}
	return loans, drafts, nil
}

func countSchemeAll(ctx context.Context) (int64, error) {
	var count int64
	err := config.DB.
		WithContext(ctx).Unscoped().Model(&commonModels.Scheme{}).Count(&count).Error
	return count, err
}

func schemeMaxCodeSuffix(ctx context.Context) (int, error) {
	var maxSuffix int
	err := config.DB.
		WithContext(ctx).Model(&commonModels.Scheme{}).Unscoped().
		Select("COALESCE(MAX(CAST(SUBSTRING(code FROM 'SCH-(\\d+)') AS INTEGER)), 0)").
		Scan(&maxSuffix).Error
	return maxSuffix, err
}

func normalizeTiers(in *SchemeCreateInput) {
	if in.InterestMethod != commonModels.InterestMethodMultiple {
		in.RateTiers = nil
		return
	}
	if n := len(in.RateTiers); n > 0 {
		in.RateTiers[n-1].Days = 0
		in.InterestRate = in.RateTiers[0].Rate
	}
}

func accrualBasisOrDefault(basis string) string {
	if basis == commonModels.AccrualBasisMonthly {
		return commonModels.AccrualBasisMonthly
	}
	return commonModels.AccrualBasisDaily
}

func validateTiers(in SchemeCreateInput) error {
	if in.MinimumDays < 0 {
		return NewBadRequest("minimum period cannot be negative")
	}
	if in.AccrualBasis != "" && in.AccrualBasis != commonModels.AccrualBasisDaily && in.AccrualBasis != commonModels.AccrualBasisMonthly {
		return NewBadRequest("accrual method must be daily or monthly")
	}
	if in.InterestMethod != commonModels.InterestMethodMultiple {
		return nil
	}
	if len(in.RateTiers) < 2 {
		return NewBadRequest("multiple interest needs at least two rate rows")
	}
	for i, t := range in.RateTiers {
		if t.Rate <= 0 {
			return NewBadRequest(fmt.Sprintf("rate row %d needs a rate above zero", i+1))
		}
		if i < len(in.RateTiers)-1 && t.Days <= 0 {
			return NewBadRequest(fmt.Sprintf("rate row %d needs a number of days above zero", i+1))
		}
	}
	return nil
}

// checkMultipleInterest refuses the Multiple interest method unless the business
// has that module; a scheme already on it may still be edited after the module is
// switched off, so its running loans are not stranded.
func checkMultipleInterest(ctx context.Context, method, current string) error {
	if method != commonModels.InterestMethodMultiple || current == commonModels.InterestMethodMultiple {
		return nil
	}
	tenantID, ok := config.TenantFromContext(ctx)
	if !ok || tenantID == 0 {
		return NewForbidden("multiple interest schemes are not enabled for your business")
	}
	enabled, err := HasModule(ctx, tenantID, commonModels.ModuleMultipleInterest)
	if err != nil {
		return err
	}
	if !enabled {
		return NewForbidden("multiple interest schemes are not enabled for your business")
	}
	return nil
}

// isFixedAmount: the scheme's limit is a fixed rupee value per gram, not a share of the gold value.
func isFixedAmount(in SchemeCreateInput) bool {
	return in.EligibilityMethod == commonModels.EligibilityMethodFixedAmount
}

func eligibilityMethodOrDefault(in SchemeCreateInput) string {
	if isFixedAmount(in) {
		return commonModels.EligibilityMethodFixedAmount
	}
	return commonModels.EligibilityMethodLTV
}

// checkFixedAmount gates the Fixed-Amount type the way checkMultipleInterest gates Multiple interest: a business needs
// the module, unless the scheme already uses it.
func checkFixedAmount(ctx context.Context, method, current string) error {
	if method != commonModels.EligibilityMethodFixedAmount || current == commonModels.EligibilityMethodFixedAmount {
		return nil
	}
	tenantID, ok := config.TenantFromContext(ctx)
	if !ok || tenantID == 0 {
		return NewForbidden("fixed-amount schemes are not enabled for your business")
	}
	enabled, err := HasModule(ctx, tenantID, commonModels.ModuleFixedAmountScheme)
	if err != nil {
		return err
	}
	if !enabled {
		return NewForbidden("fixed-amount schemes are not enabled for your business")
	}
	return nil
}

// validateAdditionalCharges checks the free-form extra charges and trims their labels.
func validateAdditionalCharges(in *SchemeCreateInput) error {
	if len(in.AdditionalCharges) > 20 {
		return NewBadRequest("a scheme can have at most 20 additional charges")
	}
	for i := range in.AdditionalCharges {
		c := &in.AdditionalCharges[i]
		c.Label = strings.TrimSpace(c.Label)
		if c.Label == "" || utf8.RuneCountInString(c.Label) > 60 {
			return NewBadRequest("each additional charge needs a name of up to 60 characters")
		}
		switch c.Type {
		case commonModels.ServiceChargeTypeFlat:
			if c.Value < 0 {
				return NewBadRequest("additional charge value is not valid")
			}
		case commonModels.ServiceChargeTypePercent:
			if c.Value < 0 || c.Value > 100 {
				return NewBadRequest("additional charge value is not valid")
			}
		default:
			return NewBadRequest("additional charge type must be Flat or Percent")
		}
		switch c.Mode {
		case commonModels.ServiceChargeModeWithheldFromPayout, commonModels.ServiceChargeModeAddedToPrincipal:
		default:
			return NewBadRequest("additional charge must be withheld from the payout or added to the principal")
		}
	}
	return nil
}

// schemeLTV is 0 for a scheme that is not based on gold LTV.
func schemeLTV(in SchemeCreateInput) float64 {
	if !in.LTVBased || isFixedAmount(in) {
		return 0
	}
	return in.LTVPercent
}

func schemeValidate(in *SchemeCreateInput) error {
	if err := validateTiers(*in); err != nil {
		return err
	}
	switch in.EligibilityMethod {
	case "", commonModels.EligibilityMethodLTV:
		in.EligibilityMethod = commonModels.EligibilityMethodLTV
		in.FixedRatePerGram = 0
	case commonModels.EligibilityMethodFixedAmount:
		if in.FixedRatePerGram <= 0 || in.FixedRatePerGram > 100000000 {
			return NewBadRequest("fixed rate per gram must be greater than zero")
		}
		// the LTV share does not apply to this type
		in.LTVBased = false
		in.LTVPercent = 0
	default:
		return NewBadRequest("scheme type must be LTV-Based or Fixed-Amount")
	}
	if err := validateAdditionalCharges(in); err != nil {
		return err
	}
	if utf8.RuneCountInString(in.Conditions) > 150 {
		return NewBadRequest("conditions can be at most 150 characters")
	}
	if in.DurationMonths <= 0 {
		return NewBadRequest("duration must be greater than zero months")
	}
	if in.LTVBased && (in.LTVPercent <= 0 || in.LTVPercent > 100) {
		return NewBadRequest("ltv percent must be between 0 and 100")
	}
	if in.InterestRate < 0 {
		return NewBadRequest("interest rate must be non-negative")
	}
	if in.InterestMethod != commonModels.InterestMethodMultiple && in.InterestRate <= 0 {
		return NewBadRequest("interest rate is required")
	}
	switch in.ServiceChargeType {
	case "", commonModels.ServiceChargeTypeNone:
	case commonModels.ServiceChargeTypeFlat, commonModels.ServiceChargeTypePercent:
		if in.ServiceChargeValue < 0 || (in.ServiceChargeType == commonModels.ServiceChargeTypePercent && in.ServiceChargeValue > 100) {
			return NewBadRequest("service charge value is not valid")
		}
	default:
		return NewBadRequest("service charge type must be None, Flat, or Percent")
	}
	return nil
}

func checkSchemeBranch(ctx context.Context, id uint) error {
	ok, err := BranchExists(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return NewBadRequest("branch does not exist")
	}
	return nil
}

func SaveScheme(ctx context.Context, in SchemeCreateInput) (*commonModels.Scheme, error) {
	if err := schemeValidate(&in); err != nil {
		return nil, err
	}
	if err := checkMultipleInterest(ctx, in.InterestMethod, ""); err != nil {
		return nil, err
	}
	if err := checkFixedAmount(ctx, in.EligibilityMethod, ""); err != nil {
		return nil, err
	}
	normalizeTiers(&in)
	if in.BranchID == 0 {
		return nil, NewBadRequest("branch is required")
	}
	if err := checkSchemeBranch(ctx, in.BranchID); err != nil {
		return nil, err
	}
	maxSuffix, err := schemeMaxCodeSuffix(ctx)
	if err != nil {
		return nil, err
	}
	code := fmt.Sprintf("SCH-%02d", maxSuffix+1)
	chargeType := in.ServiceChargeType
	if chargeType == "" {
		chargeType = commonModels.ServiceChargeTypeNone
	}
	rec := &commonModels.Scheme{
		Code:               code,
		BranchID:           in.BranchID,
		Name:               in.Name,
		InterestRate:       in.InterestRate,
		DurationMonths:     in.DurationMonths,
		LTVBased:           in.LTVBased,
		LTVPercent:         schemeLTV(in),
		InterestMethod:     in.InterestMethod,
		PenalRate:          in.PenalRate,
		AccrualBasis:       accrualBasisOrDefault(in.AccrualBasis),
		RateTiers:          in.RateTiers,
		MinimumDays:        in.MinimumDays,
		Conditions:         in.Conditions,
		IsActive:           in.IsActive,
		ServiceChargeType:  chargeType,
		ServiceChargeValue: in.ServiceChargeValue,
		ServiceChargeMode:  in.ServiceChargeMode,
		EligibilityMethod:  eligibilityMethodOrDefault(in),
		FixedRatePerGram:   in.FixedRatePerGram,
		AdditionalCharges:  in.AdditionalCharges,
	}
	// a scheme queued on a PC keeps the id that PC gave it
	if entry, queued := config.SyncEntryFromContext(ctx); queued {
		rec.UUID = entry.ClientUUID
	}
	if err := insertScheme(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

func listSchemes(ctx context.Context, query string, methods []string, active *bool, branchID *uint, limit, offset int) ([]commonModels.Scheme, int64, error) {
	return findSchemes(ctx, query, methods, active, branchID, limit, offset)
}

func listActive(ctx context.Context, query string, branchID *uint, limit, offset int) ([]commonModels.Scheme, int64, error) {
	return findActive(ctx, query, branchID, limit, offset)
}

func listInactive(ctx context.Context) ([]commonModels.Scheme, error) {
	return findInactive(ctx)
}

func getScheme(ctx context.Context, id uint, branchID *uint) (*commonModels.Scheme, error) {
	rec, err := FindSchemeByID(ctx, id)
	if err != nil {
		return nil, NewNotFound("scheme not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return nil, NewNotFound("scheme not found")
	}
	return rec, nil
}

func updateScheme(ctx context.Context, id uint, in SchemeUpdateInput, branchID *uint) (*commonModels.Scheme, error) {
	if err := schemeValidate(&in); err != nil {
		return nil, err
	}
	normalizeTiers(&in)
	if in.BranchID == 0 {
		return nil, NewBadRequest("branch is required")
	}
	if err := checkSchemeBranch(ctx, in.BranchID); err != nil {
		return nil, err
	}
	rec, err := FindSchemeByID(ctx, id)
	if err != nil {
		return nil, NewNotFound("scheme not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return nil, NewNotFound("scheme not found")
	}
	if err := checkMultipleInterest(ctx, in.InterestMethod, rec.InterestMethod); err != nil {
		return nil, err
	}
	if err := checkFixedAmount(ctx, in.EligibilityMethod, rec.EligibilityMethod); err != nil {
		return nil, err
	}
	chargeType := in.ServiceChargeType
	if chargeType == "" {
		chargeType = commonModels.ServiceChargeTypeNone
	}
	rec.BranchID = in.BranchID
	rec.Name = in.Name
	rec.InterestRate = in.InterestRate
	rec.DurationMonths = in.DurationMonths
	rec.LTVBased = in.LTVBased
	rec.LTVPercent = schemeLTV(in)
	rec.InterestMethod = in.InterestMethod
	rec.PenalRate = in.PenalRate
	rec.AccrualBasis = accrualBasisOrDefault(in.AccrualBasis)
	rec.RateTiers = in.RateTiers
	rec.MinimumDays = in.MinimumDays
	rec.Conditions = in.Conditions
	rec.IsActive = in.IsActive
	rec.ServiceChargeType = chargeType
	rec.ServiceChargeValue = in.ServiceChargeValue
	rec.EligibilityMethod = eligibilityMethodOrDefault(in)
	rec.FixedRatePerGram = in.FixedRatePerGram
	rec.AdditionalCharges = in.AdditionalCharges
	// Legacy column: the collection method is chosen per loan now, so an update that omits it keeps the stored value.
	if in.ServiceChargeMode == commonModels.ServiceChargeModeWithheldFromPayout || in.ServiceChargeMode == commonModels.ServiceChargeModeAddedToPrincipal {
		rec.ServiceChargeMode = in.ServiceChargeMode
	}
	if err := persistScheme(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

func deleteScheme(ctx context.Context, id uint, branchID *uint) error {
	rec, err := FindSchemeByID(ctx, id)
	if err != nil {
		return NewNotFound("scheme not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return NewNotFound("scheme not found")
	}
	loans, drafts, err := countSchemeReferences(ctx, id)
	if err != nil {
		return err
	}
	if loans > 0 || drafts > 0 {
		return errSchemeInUse(loans, drafts, schemeLoanNumbers(ctx, id))
	}
	return hardDelete(ctx, id)
}

// schemeLoanNumbers are the first loans that use the scheme, so the refusal can name them.
func schemeLoanNumbers(ctx context.Context, id uint) []string {
	var numbers []string
	config.DB.WithContext(ctx).Raw("SELECT loan_number FROM loans WHERE scheme_id = ? ORDER BY id LIMIT ?", id, maxListedRecords).Scan(&numbers)
	return numbers
}

func errSchemeInUse(loans, drafts int64, numbers []string) error {
	var parts []string
	if loans > 0 {
		if len(numbers) > 0 {
			parts = append(parts, fmt.Sprintf("%d loan(s) (%s)", loans, RecordList(numbers, loans)))
		} else {
			parts = append(parts, fmt.Sprintf("%d loan(s)", loans))
		}
	}
	if drafts > 0 {
		parts = append(parts, fmt.Sprintf("%d loan draft(s)", drafts))
	}
	return NewConflict(fmt.Sprintf(
		"Cannot delete this scheme — it is used by %s. Deactivate it instead.",
		strings.Join(parts, " and "),
	))
}

func toggleActive(ctx context.Context, id uint) (*commonModels.Scheme, error) {
	rec, err := FindSchemeByID(ctx, id)
	if err != nil {
		return nil, NewNotFound("scheme not found")
	}
	rec.IsActive = !rec.IsActive
	if err := persistScheme(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

func calculateScheme(ctx context.Context, id uint, goldWeight, goldRate float64) (*CalculationResult, error) {
	rec, err := FindSchemeByID(ctx, id)
	if err != nil {
		return nil, NewNotFound("scheme not found")
	}
	if goldWeight <= 0 {
		return nil, NewBadRequest("gold weight must be greater than zero")
	}
	if goldRate <= 0 {
		return nil, NewBadRequest("gold rate must be greater than zero")
	}
	gross := goldWeight * goldRate
	eligible := gross * (rec.LTVPercent / 100)
	return &CalculationResult{
		GoldWeight:      goldWeight,
		GoldRate:        goldRate,
		GrossGoldValue:  gross,
		LTVPercent:      rec.LTVPercent,
		EligibleLoanAmt: eligible,
	}, nil
}

func CreateScheme(c echo.Context) error {
	ctx := auth.RequestContext(c)
	var req schemeRequest
	if err := BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "Invalid input"})
	}
	input := req.toInput()
	input.BranchID = auth.EnforceBranchOnWrite(c, input.BranchID)
	rec, err := SaveScheme(ctx, input)
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, rec)
}

func ListSchemes(c echo.Context) error {
	ctx := auth.RequestContext(c)
	page, limit, offset := PageParams(c)
	branchID := auth.GetBranchScope(c)
	var methods []string
	for _, m := range strings.Split(c.QueryParam("method"), ",") {
		if m = strings.TrimSpace(m); m != "" {
			methods = append(methods, m)
		}
	}
	var active *bool
	switch strings.ToLower(strings.TrimSpace(c.QueryParam("status"))) {
	case "":
	case "active":
		v := true
		active = &v
	case "inactive":
		v := false
		active = &v
	default:
		return Fail(c, http.StatusBadRequest, "status must be Active or Inactive")
	}
	if limit == 0 {
		rec, _, err := listSchemes(ctx, c.QueryParam("search"), methods, active, branchID, 0, 0)
		if err != nil {
			return FailErr(c, err)
		}
		return SuccessAll(c, rec)
	}
	rec, total, err := listSchemes(ctx, c.QueryParam("search"), methods, active, branchID, limit, offset)
	if err != nil {
		return FailErr(c, err)
	}
	return SuccessPage(c, page, limit, total, rec)
}

func ListActiveSchemes(c echo.Context) error {
	ctx := auth.RequestContext(c)
	page, limit, offset := PageParams(c)
	branchID := auth.GetBranchScope(c)
	if limit == 0 {
		rec, _, err := listActive(ctx, c.QueryParam("search"), branchID, 0, 0)
		if err != nil {
			return FailErr(c, err)
		}
		return SuccessAll(c, rec)
	}
	rec, total, err := listActive(ctx, c.QueryParam("search"), branchID, limit, offset)
	if err != nil {
		return FailErr(c, err)
	}
	return SuccessPage(c, page, limit, total, rec)
}

func ListInactiveSchemes(c echo.Context) error {
	ctx := auth.RequestContext(c)
	rec, err := listInactive(ctx)
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, rec)
}

func GetSchemeById(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	rec, err := getScheme(ctx, id, auth.GetBranchScope(c))
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, rec)
}

func UpdateScheme(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	var req schemeRequest
	if err := BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "Invalid input"})
	}
	input := req.toInput()
	input.BranchID = auth.EnforceBranchOnWrite(c, input.BranchID)
	rec, err := updateScheme(ctx, id, input, auth.GetBranchScope(c))
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, rec)
}

func DeleteScheme(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	if err := deleteScheme(ctx, id, auth.GetBranchScope(c)); err != nil {
		return FailErr(c, err)
	}
	return SuccessMessage(c, http.StatusOK, "Scheme deleted permanently")
}

func ToggleSchemeActive(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	rec, err := toggleActive(ctx, id)
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, rec)
}

func CalculateScheme(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	var req calculateRequest
	if err := BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "Invalid input"})
	}
	result, err := calculateScheme(ctx, id, req.GoldWeight, req.GoldRate)
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, result)
}
