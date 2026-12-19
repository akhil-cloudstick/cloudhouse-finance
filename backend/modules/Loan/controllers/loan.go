package controllers

import (
	"cloudhouse/backend/auth"
	common "cloudhouse/backend/common/controllers"
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/config"
	cashbook "cloudhouse/backend/modules/Cash/controllers"
	"cloudhouse/backend/modules/Loan/models"
	packet "cloudhouse/backend/modules/Packet/controllers"
	"context"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrAuctionNotFound = common.NewNotFound("no auction case — mark it eligible first")
)

const (
	RiskSafe   RiskLevel = "Safe"
	RiskAtRisk RiskLevel = "AtRisk"
)

var openServicingStatuses = []string{models.StatusActive, models.StatusDueSoon, models.StatusOverdue}

var notDefaultableStatuses = []string{models.StatusClosed, models.StatusRejected, models.StatusAuctioned, models.StatusPendingApproval}

type PacketCreator interface {
	CreatePacketForLoan(ctx context.Context, loanID uint, lockerID *uint) error
}

type CustomerNotifier interface {
	Notify(ctx context.Context, customerID uint, notifType, title, body, relatedEntityType string, relatedEntityID uint)
}

type PacketMover interface {
	RecordBankPledgeMovement(ctx context.Context, loanID uint, remarks string) error
	RecordBankReleaseMovement(ctx context.Context, loanID uint, remarks string) error
	RecordGoldReleaseMovement(ctx context.Context, loanID uint, remarks string) error
	RecordPartialGoldReleaseMovement(ctx context.Context, loanID uint, releasedGrossWeight, releasedNetWeight float64, remarks string) error
}

type CashRecorder interface {
	RecordBankPledgeCashIn(ctx context.Context, loanID uint, loanNumber, bankName string, amount, cashAmount, upiAmount, bankTransferAmount, chequeAmount float64, bankID *uint, occurredOn time.Time) (movementID uint, err error)
	RecordBankPledgeCashOut(ctx context.Context, loanID uint, loanNumber, bankName string, amount, cashAmount, upiAmount, bankTransferAmount, chequeAmount float64, bankID *uint, occurredOn time.Time, branchID uint) (movementID uint, err error)
	RecordBankPledgeReleaseExpense(ctx context.Context, loanID uint, bankName string, amount float64, occurredOn time.Time, branchID uint) (expenseID uint, err error)
	HeadOfficeBranchID(ctx context.Context) (uint, error)
	RecordLoanDisbursementCashOut(ctx context.Context, loanID uint, loanNumber string, amount, cashAmount, upiAmount, bankTransferAmount, chequeAmount float64, branchID uint, occurredOn time.Time, customerID uint, bankID *uint) (movementID uint, groupID string, err error)
	RecordLoanPaymentCashIn(ctx context.Context, loanID uint, loanNumber string, amount, cashAmount, upiAmount, bankTransferAmount, chequeAmount float64, branchID uint, occurredOn time.Time, paymentType string, customerID uint, bankID *uint) (movementID uint, groupID string, err error)
	RecordLoanTopUpCashOut(ctx context.Context, loanID uint, loanNumber string, amount, cashAmount, upiAmount, bankTransferAmount, chequeAmount float64, branchID uint, occurredOn time.Time, customerID uint, bankID *uint) (movementID uint, groupID string, err error)
	RecordServiceChargeCashIn(ctx context.Context, loanID uint, loanNumber string, amount, cashAmount, upiAmount, bankTransferAmount, chequeAmount float64, branchID uint, occurredOn time.Time, bankID *uint) (movementID uint, err error)
	RecordAuctionSaleCashIn(ctx context.Context, loanID uint, loanNumber string, amount, cashAmount, upiAmount, bankTransferAmount float64, bankID *uint, branchID uint, occurredOn time.Time, fee, penal, interest, principal float64, customerID uint) (movementID uint, groupID string, err error)
	RecordAuctionSurplusCashOut(ctx context.Context, loanID uint, loanNumber string, amount float64, branchID uint, occurredOn time.Time, mode string, bankID *uint, customerID uint, remarks string) (movementID uint, err error)
	DeleteAllLoanCashEntries(ctx context.Context, loanNumber string, movementIDs, expenseIDs []uint) error
}

type CashBalanceGuard interface {
	EnsureCashInHand(ctx context.Context, branchID uint, amount float64) error
}

type CreateInput struct {
	BranchID            uint
	CustomerID          uint
	SchemeID            uint
	OpenedDate          time.Time
	DueDate             time.Time
	PrincipalAmount     float64
	Ornaments           []OrnamentInput
	LockerID            *uint
	AdditionalInfo      string
	ServiceChargeMode   string
	OverallPhotoURL     string
	CreatedByEmployeeID uint
	CreatedByName       string
}

type UpdateLoanInput struct {
	SchemeID        *uint
	PrincipalAmount *float64
	// The loan's opening date; nil leaves it. The due date and the interest follow it.
	OpenedDate *time.Time
	// How the service charge is taken; nil keeps the loan's mode (a new scheme brings its own unless this is set).
	ServiceChargeMode *string
	// How the payout of a loan already paid out was made; nil leaves the saved breakdown as it is.
	CashAmount         *float64
	UpiAmount          *float64
	BankTransferAmount *float64
	BankID             *uint
	// The loan's branch and the locker its gold is kept in; only for a role that may see every branch.
	BranchID *uint
	LockerID *uint
	// The amounts chosen for later payments that no longer fit once the loan is recalculated.
	AdjustFollowing []LoanFollowingAdjust
	// what a release did that the edit undoes: the gold packet, a partial release
	ReversePacket  bool
	RestorePartial bool
	// nil leaves the overall photo alone; "" clears it.
	OverallPhotoURL *string
	// nil leaves the additional information alone; "" clears it.
	AdditionalInfo  *string
	ActorEmployeeID uint
	ActorRole       string
}

type PurityTestInput struct {
	TestedPurity          string
	TestedGrossWeight     float64
	TestedDeductionWeight float64
	TestingRemarks        string
	TestedBy              string
	TestedAt              time.Time
}

type ChecklistInput struct {
	CustomerSawGold    *bool
	PaymentVerified    *bool
	PacketVerified     *bool
	BankPledgeVerified *bool
	CustomerConfirmed  *bool
	VerificationNotes  *string
	Charges            *float64
	RequestedAt        *time.Time // the release date, changed while the request is still pending
	ActorRoleID        uint
}

type Customer360 struct {
	Customer         commonModels.CustomerResponse `json:"customer"`
	Loans            []models.Loan                 `json:"loans"`
	AuctionHistory   []models.AuctionRecord        `json:"auction_history"`
	TotalDisbursed   float64                       `json:"total_disbursed"`
	TotalOutstanding float64                       `json:"total_outstanding"`
	TotalPaid        float64                       `json:"total_paid"`
	ActiveLoanCount  int                           `json:"active_loan_count"`
	ClosedLoanCount  int                           `json:"closed_loan_count"`
}

type LoanFilter struct {
	Status             string
	StatusIn           []string
	BranchID           uint
	CustomerID         uint
	BranchIDs          []uint
	CustomerIDs        []uint
	ServicingIn        []string
	SchemeID           uint
	SchemeIDs          []uint
	AuctionStages      []string
	LoanIDs            []uint
	Query              string
	BranchScope        *uint
	OpenedFrom         *time.Time
	OpenedTo           *time.Time
	ExcludeBankPledged bool
	BankPledgeStatus   string
	// Set instead of BankPledgeStatus when more than one pledge status is picked.
	BankPledgeStatuses []string
	// Names of the banks an active pledge must be with (any of them) — the Bank Pledge page's bank filter.
	PledgeBanks     []string
	DueToday        bool
	OnlyDefaulted   bool
	Servicing       string
	AllAuctionCases bool
	Limit           int
	Offset          int
}

func parseDate(s string) (time.Time, error) {
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, s)
}

func parsePaidOn(s string) (time.Time, error) {
	t, err := parseDate(s)
	if err != nil || len(s) != len("2006-01-02") {
		return t, err
	}
	now := time.Now()
	if s == now.Format("2006-01-02") {
		return now, nil
	}
	return t, nil
}

func applyStatusParam(f *LoanFilter, status string) {
	status = strings.TrimSpace(status)
	if strings.EqualFold(status, "Due Today") {
		f.DueToday = true
		f.Status = ""
		return
	}
	f.Status = status
}

func computeServiceChargeAmount(chargeType string, chargeValue, principalAmount float64) float64 {
	switch chargeType {
	case commonModels.ServiceChargeTypeFlat:
		return chargeValue
	case commonModels.ServiceChargeTypePercent:
		return principalAmount * chargeValue / 100
	default:
		return 0
	}
}

// chargeOnLoanPrincipal is the service charge of a loan whose principal is already known. A percentage charge added
// to the principal was worked out on the amount the customer asked for, so it is taken back out of the principal
// (principal = amount + amount*pct/100); otherwise it is worked out on the principal itself.
// applySchemeCharges works out the scheme's named extra charges on a loan's base principal. They are frozen on the loan,
// so editing the scheme later never changes an existing loan. It returns the rows and the total that is added to the principal.
func applySchemeCharges(charges []commonModels.SchemeCharge, principal float64) ([]commonModels.AppliedCharge, float64) {
	if len(charges) == 0 {
		return nil, 0
	}
	out := make([]commonModels.AppliedCharge, 0, len(charges))
	var added float64
	for _, c := range charges {
		amt := common.RoundMoney(computeServiceChargeAmount(c.Type, c.Value, principal))
		out = append(out, commonModels.AppliedCharge{Label: c.Label, Type: c.Type, Value: c.Value, Mode: c.Mode, Amount: amt})
		if c.Mode == commonModels.ServiceChargeModeAddedToPrincipal {
			added += amt
		}
	}
	return out, added
}

// additionalChargesTotal is every named extra charge on the loan, collected either way.
func additionalChargesTotal(l *models.Loan) float64 {
	var t float64
	for _, c := range l.AdditionalChargesApplied {
		t += c.Amount
	}
	return common.RoundMoney(t)
}

// additionalChargesAdded is the part of them that sits inside the principal.
func additionalChargesAdded(l *models.Loan) float64 {
	var t float64
	for _, c := range l.AdditionalChargesApplied {
		if c.Mode == commonModels.ServiceChargeModeAddedToPrincipal {
			t += c.Amount
		}
	}
	return common.RoundMoney(t)
}

func chargeOnLoanPrincipal(mode, chargeType string, chargeValue, principal float64) float64 {
	if mode == commonModels.ServiceChargeModeAddedToPrincipal && chargeType == commonModels.ServiceChargeTypePercent {
		return principal * chargeValue / (100 + chargeValue)
	}
	return computeServiceChargeAmount(chargeType, chargeValue, principal)
}

func customerInScope(c echo.Context, ctx context.Context, customerID uint) bool {
	ok, err := customerInBranchScope(ctx, customerID, auth.GetBranchScope(c))
	if err != nil {
		common.FailErr(c, err)
		return false
	}
	if !ok {
		c.JSON(http.StatusNotFound, echo.Map{"success": false, "error": "customer not found"})
		return false
	}
	return true
}

func parseOpenedRange(c echo.Context) (from, to *time.Time, ok bool) {
	if v := c.QueryParam("from"); v != "" {
		parsed, err := parseDate(v)
		if err != nil {
			c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid from: expected YYYY-MM-DD"})
			return nil, nil, false
		}
		from = &parsed
	}
	if v := c.QueryParam("to"); v != "" {
		parsed, err := parseDate(v)
		if err != nil {
			c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid to: expected YYYY-MM-DD"})
			return nil, nil, false
		}
		to = &parsed
	}
	if from != nil && to != nil && to.Before(*from) {
		c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid range: to is before from"})
		return nil, nil, false
	}
	return from, to, true
}

func actorPtr(c echo.Context) (*uint, string, uint) {
	id, role, roleID := auth.ActorFromContext(c)
	if id == 0 {
		return nil, role, roleID
	}
	return &id, role, roleID
}

func loanChain(ctx context.Context, flow string) (*common.Chain, error) {
	return common.WorkflowChain(ctx, flow)
}

func checkStagePermission(ctx context.Context, roleID uint, permissionName string) bool {
	allowed, err := common.IsAllowed(ctx, roleID, permissionName)
	if err != nil {
		return false
	}
	return allowed
}

func notifyCustomer(ctx context.Context, customerID uint, phone, title, message, triggerType, relatedEntityType string, relatedEntityID uint) {
	if common.Notify != nil && !config.IsDemoRun(ctx) {
		// WhatsApp, SMS and email, on the channels the business uses for this kind of message (common/notify).
		tenantID, _ := config.TenantFromContext(ctx)
		var cust struct{ Name, Email string }
		config.DB.WithContext(ctx).Table("customers").Select("name, email").Where("id = ?", customerID).Limit(1).Scan(&cust)
		loanNumber := ""
		if relatedEntityType == "loan" && relatedEntityID != 0 {
			config.DB.WithContext(ctx).Table("loans").Select("loan_number").Where("id = ?", relatedEntityID).Limit(1).Scan(&loanNumber)
		}
		sendCtx := common.WithNotifyEvent(ctx, title, customerID, relatedEntityType, relatedEntityID)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("customer notification panicked (phone %s): %v", phone, r)
				}
			}()
			results := common.SendCustomerNotice(sendCtx, common.CustomerNotice{
				TenantID: tenantID, CustomerID: customerID, Name: cust.Name, Phone: phone, Email: cust.Email,
				Title: title, Message: message, LoanNumber: loanNumber, RelatedType: relatedEntityType, RelatedID: relatedEntityID,
			})
			common.LogNoticeResults(tenantID, phone, cust.Email, message, triggerType, relatedEntityType, relatedEntityID, results)
			common.SendAdminAlert(sendCtx, tenantID, title, alertDetail(cust.Name, loanNumber, title), loanNumber, relatedEntityID)
		}()
		common.NotifyCustomer(ctx, customerID, triggerType, title, message, relatedEntityType, relatedEntityID)
		return
	}
	if config.WhatsApp != nil && !config.IsDemoRun(ctx) {
		tenantID, _ := config.TenantFromContext(ctx)
		go func() {
			// A panic in a detached goroutine takes the whole process with it; a failed courtesy message must never do that.
			defer func() {
				if r := recover(); r != nil {
					log.Printf("whatsapp notification panicked (phone %s): %v", phone, r)
				}
			}()
			sendErr := config.WhatsApp.
				Send(common.WithNotifyEvent(ctx, title, customerID, relatedEntityType, relatedEntityID), phone, message)
			if sendErr != nil {
				log.Printf("whatsapp notification failed (phone %s): %v", phone, sendErr)
			}
			if !config.IsDemoRun(ctx) {
				rec := &commonModels.CommunicationLog{
					RecipientPhone:    phone,
					ChatID:            common.NormalizeChatID(phone),
					Channel:           commonModels.ChannelWhatsApp,
					TriggerType:       triggerType,
					MessageBody:       message,
					RelatedEntityType: relatedEntityType,
					RelatedEntityID:   relatedEntityID,
					Status:            commonModels.StatusSent,
				}
				if sendErr != nil {
					rec.Status = commonModels.StatusFailed
					rec.ErrorMessage = sendErr.Error()
				}
				if err := common.CreateBackground(tenantID, rec); err != nil {
					log.Printf("communication log write failed (phone %s): %v", phone, err)
				}
			}
		}()
	}
	if !config.IsDemoRun(ctx) {
		common.NotifyCustomer(ctx, customerID, triggerType, title, message, relatedEntityType, relatedEntityID)
	}
}

// alertDetail is the line business admins read in an alert: who and which loan.
func alertDetail(name, loanNumber, title string) string {
	parts := []string{}
	if name != "" {
		parts = append(parts, name)
	}
	if loanNumber != "" {
		parts = append(parts, "loan "+loanNumber)
	}
	if len(parts) == 0 {
		return title
	}
	return strings.Join(parts, ", ")
}

func recalculateTotals(l *models.Loan, ornaments []models.Ornament) {
	var totalNet, totalValue float64
	for _, o := range ornaments {
		totalNet += o.NetWeight
		totalValue += o.GoldValue
	}
	l.TotalNetWeight = totalNet
	l.TotalGoldValue = totalValue
	// A scheme that is not based on gold LTV has no eligible amount; the gold value is still kept for releases.
	switch l.SchemeEligibilityMethod {
	case commonModels.EligibilityMethodFixedAmount:
		// a fixed rupee value per gram, independent of the gold rate and purity
		l.EligibleLoanAmount = l.SchemeFixedRatePerGram * totalNet
	default: // "ltv", and empty on loans made before this existed
		l.EligibleLoanAmount = totalValue * (l.SchemeLTVPercent / 100)
	}
}

// schemeCapped says whether the loan's scheme puts a ceiling on the amount at all.
func schemeCapped(l *models.Loan) bool {
	if l.SchemeEligibilityMethod == commonModels.EligibilityMethodFixedAmount {
		return true
	}
	return l.SchemeLTVPercent > 0
}

func SaveLoan(ctx context.Context, in CreateInput) (*models.Loan, error) {
	if len(in.Ornaments) == 0 {
		return nil, common.NewBadRequest("at least one ornament is required")
	}
	if in.PrincipalAmount <= 0 {
		return nil, common.NewBadRequest("principal amount must be greater than zero")
	}
	if !in.DueDate.After(in.OpenedDate) {
		return nil, common.NewBadRequest("due date must be after the opened date")
	}
	if in.OpenedDate.Format("2006-01-02") > time.Now().Format("2006-01-02") {
		return nil, common.NewBadRequest("loan date cannot be in the future")
	}
	cust, err := common.FindCustomerByID(ctx, in.CustomerID)
	if err != nil {
		return nil, common.NewBadRequest("customer does not exist")
	}
	// A customer borrows from their own branch, so the loan is always opened there,
	// whatever branch the request names.
	if cust.BranchID != 0 {
		in.BranchID = cust.BranchID
	}
	if len([]rune(strings.TrimSpace(in.AdditionalInfo))) > 150 {
		return nil, common.NewBadRequest("additional information cannot be longer than 150 characters")
	}
	branchOK, err := common.BranchExists(ctx, in.BranchID)
	if err != nil {
		return nil, err
	}
	if !branchOK {
		return nil, common.NewBadRequest("branch does not exist")
	}
	sch, err := common.FindSchemeByID(ctx, in.SchemeID)
	if err != nil {
		return nil, common.NewBadRequest("scheme does not exist")
	}
	fixedScheme := sch.EligibilityMethod == commonModels.EligibilityMethodFixedAmount
	rate, err := latestRateFor(ctx, fixedScheme)
	if err != nil {
		return nil, err
	}
	// a published rate stays in force until someone changes it, so an older one is fine; `rate` is still used below
	ornaments := make([]models.Ornament, 0, len(in.Ornaments))
	for _, oi := range in.Ornaments {
		o := models.Ornament{
			Name:            oi.Name,
			Purity:          oi.Purity,
			GrossWeight:     oi.GrossWeight,
			DeductionWeight: oi.DeductionWeight,
			Quantity:        oi.Quantity,
			Remarks:         oi.Remarks,
		}
		if o.Quantity <= 0 {
			o.Quantity = 1
		}
		if err := valueOrnamentFor(&o, rate, fixedScheme); err != nil {
			return nil, err
		}
		ornaments = append(ornaments, o)
	}
	firstStage, err := firstSanctionStage(ctx)
	if err != nil {
		return nil, err
	}
	rec := &models.Loan{
		BranchID:         in.BranchID,
		CustomerID:       in.CustomerID,
		SchemeID:         in.SchemeID,
		OpenedDate:       in.OpenedDate,
		DueDate:          in.DueDate,
		AdditionalInfo:   in.AdditionalInfo,
		OverallPhotoURL:  in.OverallPhotoURL,
		CreatedByName:    in.CreatedByName,
		Status:           models.StatusPendingApproval,
		ApprovalStage:    firstStage,
		BankPledgeStatus: "Not Pledged",
		LastAccrualDate:  in.OpenedDate,
	}
	if in.CreatedByEmployeeID != 0 {
		rec.CreatedByEmployeeID = &in.CreatedByEmployeeID
	}
	applySchemeSnapshot(rec, sch)
	switch in.ServiceChargeMode {
	case "":
	case commonModels.ServiceChargeModeWithheldFromPayout, commonModels.ServiceChargeModeAddedToPrincipal:
		rec.ServiceChargeMode = in.ServiceChargeMode
	default:
		return nil, common.NewBadRequest("invalid service_charge_mode")
	}
	if rec.ServiceChargeMode == "" {
		rec.ServiceChargeMode = commonModels.ServiceChargeModeWithheldFromPayout
	}
	recalculateTotals(rec, ornaments)
	rec.ServiceChargeAmount = computeServiceChargeAmount(rec.ServiceChargeType, rec.ServiceChargeValue, in.PrincipalAmount)
	finalPrincipal := common.RoundMoney(in.PrincipalAmount)
	if rec.ServiceChargeMode == commonModels.ServiceChargeModeAddedToPrincipal && rec.ServiceChargeAmount > 0 {
		finalPrincipal = common.RoundMoney(in.PrincipalAmount + rec.ServiceChargeAmount)
	}
	// the scheme's named extra charges, each withheld from the payout or added to the principal as the scheme says
	var extraAdded float64
	rec.AdditionalChargesApplied, extraAdded = applySchemeCharges(sch.AdditionalCharges, in.PrincipalAmount)
	finalPrincipal = common.RoundMoney(finalPrincipal + extraAdded)
	// a paisa of slack: the screen rounds the eligible amount to 2 decimals from its own float sum
	if schemeCapped(rec) && common.RoundMoney(in.PrincipalAmount) > common.RoundMoney(rec.EligibleLoanAmount)+0.01 {
		return nil, common.NewBadRequest("principal amount cannot exceed the eligible loan amount")
	}
	rec.EligibleLoanAmount = common.RoundMoney(rec.EligibleLoanAmount)
	rec.PrincipalAmount = finalPrincipal
	rec.OutstandingAmount = rec.PrincipalAmount
	maxSuffix, err := maxLoanNumberSuffix(ctx)
	if err != nil {
		return nil, err
	}
	rec.LoanNumber = fmt.Sprintf("LN-%05d", maxSuffix+1)
	// a loan queued on a PC keeps the id that PC gave it
	if entry, queued := config.SyncEntryFromContext(ctx); queued {
		rec.UUID = entry.ClientUUID
	}
	if err := insertLoan(ctx, rec); err != nil {
		return nil, err
	}
	for i := range ornaments {
		ornaments[i].LoanID = rec.ID
		if err := insertOrnament(ctx, &ornaments[i]); err != nil {
			return nil, err
		}
		for _, url := range in.Ornaments[i].Images {
			if url = strings.TrimSpace(url); url == "" {
				continue
			}
			if err := addImage(ctx, &models.OrnamentImage{OrnamentID: ornaments[i].ID, ImageURL: url}); err != nil {
				return nil, err
			}
		}
	}
	created, err := findLoanByID(ctx, rec.ID)
	if err != nil {
		return nil, err
	}
	if err := packet.CreatePacketForLoan(ctx, created.ID, in.LockerID); err != nil {
		log.Printf("packet auto-creation failed for loan %d: %v", created.ID, err)
	}
	enrichLoan(ctx, created)
	notifyCustomer(ctx, created.CustomerID, created.Customer.Phone, "Loan Application Submitted", brandedMessage(ctx,
		"Dear %s, your gold loan application %s for ₹%.2f has been submitted and is pending approval. We'll notify you once it's sanctioned. — CloudHouse Finance",
		created.Customer.Name, created.LoanNumber, created.PrincipalAmount,
	), "loan_submission", "loan", created.ID)
	return created, nil
}

func listLoans(ctx context.Context, f LoanFilter) ([]models.Loan, int64, error) {
	limit, offset := f.Limit, f.Offset
	// The Active and Closure Requested tabs go by the status a loan actually reads as, not the saved one (which can
	// lag: a cleared loan still saved Active, a past-term loan in arrears still saved Active). The open book is
	// loaded and judged after the read-time flags are set.
	var wantStatus map[string]bool
	if !f.OnlyDefaulted && !f.AllAuctionCases && f.Servicing == "" && len(f.ServicingIn) == 0 {
		want := append([]string{}, f.StatusIn...)
		if f.Status != "" {
			want = append(want, f.Status)
		}
		for _, s := range want {
			if s == models.StatusActive || s == models.StatusClosureRequested {
				wantStatus = map[string]bool{}
				for _, w := range want {
					wantStatus[w] = true
				}
				f.Status = ""
				f.StatusIn = []string{models.StatusActive, models.StatusDueSoon, models.StatusOverdue, models.StatusClosureRequested}
				for _, w := range want {
					if w != models.StatusActive && w != models.StatusClosureRequested {
						f.StatusIn = append(f.StatusIn, w)
					}
				}
				f.Limit, f.Offset = 0, 0
				break
			}
		}
	}
	if f.OnlyDefaulted || f.AllAuctionCases || f.Servicing != "" || len(f.ServicingIn) > 0 {
		f.Limit, f.Offset = 0, 0
	}
	loans, total, err := FindLoans(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	// Today's gold rate, read once for the whole list, values each open loan at today's price.
	rate := latestRateOrNil(ctx)
	for i := range loans {
		enrichLoan(ctx, &loans[i])
		applyTodayValuation(&loans[i], rate)
	}
	if wantStatus != nil {
		loans, total = pageKept(loans, limit, offset, func(l *models.Loan) bool { return wantStatus[effectiveStatus(l)] })
	} else if f.OnlyDefaulted {
		loans, total = pageKept(loans, limit, offset, func(l *models.Loan) bool { return l.IsDefaulted && AvailableForAuction(l) })
	} else if f.AllAuctionCases {
		loans, total = pageKept(loans, limit, offset, isAuctionCase)
	} else if len(f.ServicingIn) > 0 {
		servicingIn, statusIn := f.ServicingIn, f.StatusIn
		loans, total = pageKept(loans, limit, offset, func(l *models.Loan) bool {
			for _, st := range statusIn {
				if l.Status == st {
					return true
				}
			}
			for _, sv := range servicingIn {
				if matchesServicing(l, sv) {
					return true
				}
			}
			return false
		})
	} else if f.Servicing != "" {
		servicing := f.Servicing
		loans, total = pageKept(loans, limit, offset, func(l *models.Loan) bool { return matchesServicing(l, servicing) })
	}
	return loans, total, nil
}

func pageKept(loans []models.Loan, limit, offset int, keep func(*models.Loan) bool) ([]models.Loan, int64) {
	kept := loans[:0]
	for i := range loans {
		l := loans[i]
		if keep(&l) {
			kept = append(kept, l)
		}
	}
	total := int64(len(kept))
	if limit <= 0 {
		return kept, total
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(kept) {
		offset = len(kept)
	}
	end := offset + limit
	if end > len(kept) {
		end = len(kept)
	}
	return kept[offset:end], total
}

func countList(ctx context.Context, f LoanFilter) (int64, error) {
	return countFiltered(ctx, f)
}

func GetLoan(ctx context.Context, id uint, branchID *uint) (*models.Loan, error) {
	rec, err := findLoanByID(ctx, id)
	if err != nil {
		return nil, common.NewNotFound("loan not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return nil, common.NewNotFound("loan not found")
	}
	return accrueAndEnrich(ctx, rec)
}

func checkLoanBranch(ctx context.Context, loanID uint, branchID *uint) error {
	l, err := findLoanByID(ctx, loanID)
	if err != nil {
		return common.NewNotFound("loan not found")
	}
	if !branchAllows(l.BranchID, branchID) {
		return common.NewNotFound("loan not found")
	}
	return nil
}

func getByLoanNumber(ctx context.Context, loanNumber string) (*models.Loan, error) {
	rec, err := findByLoanNumber(ctx, loanNumber)
	if err != nil {
		return nil, common.NewNotFound("loan not found")
	}
	return accrueAndEnrich(ctx, rec)
}

func accrueAndEnrich(ctx context.Context, rec *models.Loan) (*models.Loan, error) {
	if accrueAndSave(ctx, rec) {
		saved, err := findLoanByID(ctx, rec.ID)
		if err != nil {
			return nil, err
		}
		rec = saved
	}
	enrichLoan(ctx, rec)
	applyTodayValuation(rec, latestRateOrNil(ctx))
	return rec, nil
}

// updateLoan applies an edit. The branch / locker change is checked first and saved last, so a change that cannot
// be made stops the whole edit before anything is saved.
func updateLoan(ctx context.Context, loanID uint, in UpdateLoanInput) (*models.Loan, error) {
	current, err := findLoanByID(ctx, loanID)
	if err != nil {
		return nil, common.NewNotFound("loan not found")
	}
	if err := validateLoanMove(ctx, current, in); err != nil {
		return nil, err
	}
	var info *string
	if in.AdditionalInfo != nil {
		v := strings.TrimSpace(*in.AdditionalInfo)
		if len([]rune(v)) > 150 {
			return nil, common.NewBadRequest("additional information cannot be longer than 150 characters")
		}
		info = &v
	}
	rec, err := updateLoanFields(ctx, loanID, in)
	if err != nil {
		return nil, err
	}
	if info != nil && rec.AdditionalInfo != *info {
		if err := config.DB.WithContext(ctx).Model(&models.Loan{}).Where("id = ?", loanID).Update("additional_info", *info).Error; err != nil {
			return nil, err
		}
		rec.AdditionalInfo = *info
	}
	if in.BranchID == nil && in.LockerID == nil {
		return rec, nil
	}
	if err := applyLoanMove(ctx, loanID, in); err != nil {
		return nil, err
	}
	return GetLoan(ctx, loanID, nil)
}

// requestedChargeMode is the service charge mode an edit asks for ("" when it asks for none), refusing an unknown one.
func requestedChargeMode(in UpdateLoanInput) (string, error) {
	if in.ServiceChargeMode == nil {
		return "", nil
	}
	switch m := *in.ServiceChargeMode; m {
	case commonModels.ServiceChargeModeWithheldFromPayout, commonModels.ServiceChargeModeAddedToPrincipal:
		return m, nil
	case "":
		return "", nil
	}
	return "", common.NewBadRequest("service charge mode must be WithheldFromPayout or AddedToPrincipal")
}

// chargeModeChanged says whether the edit asks for a mode different from the one the loan has now.
func chargeModeChanged(l *models.Loan, in UpdateLoanInput) bool {
	m, err := requestedChargeMode(in)
	if err != nil || m == "" {
		return false
	}
	cur := l.ServiceChargeMode
	if cur == "" {
		cur = commonModels.ServiceChargeModeWithheldFromPayout
	}
	return m != cur
}

func updateLoanFields(ctx context.Context, loanID uint, in UpdateLoanInput) (*models.Loan, error) {
	l, err := findLoanByID(ctx, loanID)
	if err != nil {
		return nil, common.NewNotFound("loan not found")
	}
	chargeMode, err := requestedChargeMode(in)
	if err != nil {
		return nil, err
	}
	switch l.Status {
	case models.StatusClosed, models.StatusRejected, models.StatusAuctioned, models.StatusAuctionedBalanceDue:
		return nil, common.NewBadRequest("loan is closed — nothing to extend")
	}
	materialChange := (in.SchemeID != nil && *in.SchemeID != l.SchemeID) ||
		(in.PrincipalAmount != nil && common.RoundMoney(*in.PrincipalAmount) != common.RoundMoney(l.PrincipalAmount)) ||
		chargeModeChanged(l, in)
	wasDisbursed := l.DisbursementDate != nil
	dateChanged := in.OpenedDate != nil && dayOf(*in.OpenedDate) != dayOf(l.OpenedDate)
	if dateChanged && dayOf(*in.OpenedDate) > dayOf(time.Now()) {
		return nil, common.NewBadRequest("opening date cannot be in the future")
	}
	payoutGiven := in.CashAmount != nil || in.UpiAmount != nil || in.BankTransferAmount != nil || in.BankID != nil
	if wasDisbursed && (materialChange || payoutGiven || dateChanged) {
		return updateDisbursedLoanInPlace(ctx, l, in)
	}
	priorDisbursed := l.DisbursedAmount
	if dateChanged {
		// not paid out yet, so nothing has accrued: the term simply starts on the new date
		l.OpenedDate = *in.OpenedDate
		l.LastAccrualDate = l.OpenedDate
		l.DueDate = addMonths(l.OpenedDate, l.SchemeDurationMonths)
	}
	if in.SchemeID != nil {
		sch, err := common.FindSchemeByID(ctx, *in.SchemeID)
		if err != nil {
			return nil, common.NewBadRequest("scheme does not exist")
		}
		l.SchemeID = *in.SchemeID
		// the loan was loaded with its old scheme attached; saving it would write that scheme's id back over the new one
		l.Scheme = *sch
		applySchemeSnapshot(l, sch)
	}
	if chargeMode != "" {
		l.ServiceChargeMode = chargeMode
	}
	if in.PrincipalAmount != nil {
		if *in.PrincipalAmount <= 0 {
			return nil, common.NewBadRequest("principal amount must be greater than zero")
		}
		newPrincipal := common.RoundMoney(*in.PrincipalAmount)
		delta := newPrincipal - l.PrincipalAmount
		l.PrincipalAmount = newPrincipal
		l.OutstandingAmount = common.RoundMoney(l.OutstandingAmount + delta)
		if l.OutstandingAmount < 0 {
			l.OutstandingAmount = 0
		}
	}
	if in.OverallPhotoURL != nil {
		l.OverallPhotoURL = strings.TrimSpace(*in.OverallPhotoURL)
	}
	ornaments, err := FindByLoanID(ctx, l.ID)
	if err != nil {
		return nil, err
	}
	refreshSchemeLTV(ctx, l)
	recalculateTotals(l, ornaments)
	capped := l.PrincipalAmount
	if l.ServiceChargeMode == commonModels.ServiceChargeModeAddedToPrincipal && l.ServiceChargeValue > 0 {
		switch l.ServiceChargeType {
		case commonModels.ServiceChargeTypeFlat:
			capped = l.PrincipalAmount - l.ServiceChargeValue
		case commonModels.ServiceChargeTypePercent:
			capped = l.PrincipalAmount / (1 + l.ServiceChargeValue/100)
		}
	}
	capped -= additionalChargesAdded(l)
	if schemeCapped(l) && common.RoundMoney(capped) > common.RoundMoney(l.EligibleLoanAmount)+0.01 {
		return nil, common.NewBadRequest(fmt.Sprintf("principal amount ₹%.2f cannot exceed the eligible loan amount ₹%.2f (based on scheme LTV)", capped, l.EligibleLoanAmount))
	}
	if in.SchemeID != nil || in.PrincipalAmount != nil || chargeMode != "" {
		l.ServiceChargeAmount = chargeOnLoanPrincipal(l.ServiceChargeMode, l.ServiceChargeType, l.ServiceChargeValue, l.PrincipalAmount)
	}
	firstStage := "LoanOperator"
	if materialChange {
		if firstStage, err = firstSanctionStage(ctx); err != nil {
			return nil, err
		}
		l.ApprovalStage = firstStage
		l.Status = models.StatusPendingApproval
		if wasDisbursed {
			l.SanctionedAmount = 0
			l.DisbursedAmount = 0
			l.DisbursementDate = nil
		}
	}
	if err := persistLoan(ctx, l); err != nil {
		return nil, err
	}
	if materialChange && wasDisbursed {
		reverseDisbursement(ctx, l, priorDisbursed)
	}
	if materialChange {
		audit := &models.LoanApproval{
			LoanID:          l.ID,
			Stage:           firstStage,
			Action:          "Edited",
			ActorEmployeeID: in.ActorEmployeeID,
			ActorRole:       in.ActorRole,
			Remarks:         "Loan edited (scheme/principal changed) — resubmitted for approval",
		}
		if err := insertApproval(ctx, audit); err != nil {
			log.Printf("edit-resubmission audit row failed for loan %d: %v", l.ID, err)
		}
	}
	return GetLoan(ctx, l.ID, nil)
}

// updateDisbursedLoanInPlace changes the scheme and/or the amount of a loan that has already been paid out. The loan
// is edited where it is: its sanction entry is corrected, the interest is worked out again from its first day under the
// new terms, and the cash lines are rewritten. Nothing is reversed and nothing goes back for approval. What the
// customer was charged as a service fee stays as it was; only the interest terms follow the new scheme.
func updateDisbursedLoanInPlace(ctx context.Context, l *models.Loan, in UpdateLoanInput) (*models.Loan, error) {
	edit, err := disbursedLoanEdit(ctx, l, in)
	if err != nil {
		return nil, err
	}
	if _, _, err := editLoanDisbursement(ctx, l.ID, edit, "Loan edited", false, loanEditChoices(in)); err != nil {
		return nil, err
	}
	audit := &models.LoanApproval{
		LoanID:          l.ID,
		Stage:           l.ApprovalStage,
		Action:          "Edited",
		ActorEmployeeID: in.ActorEmployeeID,
		ActorRole:       in.ActorRole,
		Remarks:         "Loan edited in place",
	}
	if err := insertApproval(ctx, audit); err != nil {
		log.Printf("edit audit row failed for loan %d: %v", l.ID, err)
	}
	return GetLoan(ctx, l.ID, nil)
}

func loanEditChoices(in UpdateLoanInput) packetChoices {
	return packetChoices{ReversePacket: in.ReversePacket, RestorePartial: in.RestorePartial, ActorEmployee: in.ActorEmployeeID, Adjust: in.AdjustFollowing}
}

// PreviewLoanEdit says what editing a loan that has been paid out would do — before and after, and the later payments
// that would no longer fit — without saving anything. A loan edit that does not recalculate has nothing to preview.
func PreviewLoanEdit(ctx context.Context, loanID uint, in UpdateLoanInput) (*EditPaymentResult, error) {
	l, err := findLoanByID(ctx, loanID)
	if err != nil {
		return nil, common.NewNotFound("loan not found")
	}
	materialChange := (in.SchemeID != nil && *in.SchemeID != l.SchemeID) ||
		(in.PrincipalAmount != nil && common.RoundMoney(*in.PrincipalAmount) != common.RoundMoney(l.PrincipalAmount)) ||
		chargeModeChanged(l, in)
	if l.DisbursementDate == nil || !materialChange {
		return &EditPaymentResult{DryRun: true}, nil
	}
	edit, err := disbursedLoanEdit(ctx, l, in)
	if err != nil {
		return nil, err
	}
	res, _, err := editLoanDisbursement(ctx, l.ID, edit, "Loan edited", true, loanEditChoices(in))
	return res, err
}

// disbursedLoanEdit turns an Edit Loan request for a loan already paid out into the sanction edit that carries it out.
func disbursedLoanEdit(ctx context.Context, l *models.Loan, in UpdateLoanInput) (*EditDisbursementInput, error) {
	var newScheme *commonModels.Scheme
	if in.SchemeID != nil && *in.SchemeID != l.SchemeID {
		sch, err := common.FindSchemeByID(ctx, *in.SchemeID)
		if err != nil {
			return nil, common.NewBadRequest("scheme does not exist")
		}
		newScheme = sch
	}
	ups, err := activeTopUpsInOrder(ctx, config.DB.WithContext(ctx), l.ID)
	if err != nil {
		return nil, err
	}
	var topUpSum float64
	for _, t := range ups {
		topUpSum = common.RoundMoney(topUpSum + t.Amount)
	}
	edit := &EditDisbursementInput{CashAmount: in.CashAmount, UpiAmount: in.UpiAmount, BankTransferAmount: in.BankTransferAmount, BankID: in.BankID}
	// the opening date of a paid-out loan is its disbursement date: moving it shifts the due date and redoes the interest
	if in.OpenedDate != nil && dayOf(*in.OpenedDate) != dayOf(l.OpenedDate) {
		edit.DisbursedOn = in.OpenedDate
	}
	if in.PrincipalAmount != nil && common.RoundMoney(*in.PrincipalAmount) != common.RoundMoney(l.PrincipalAmount) {
		if *in.PrincipalAmount <= 0 {
			return nil, common.NewBadRequest("principal amount must be greater than zero")
		}
		sanctioned := common.RoundMoney(*in.PrincipalAmount - topUpSum)
		edit.SanctionedAmount = &sanctioned
	}
	// a scheme or amount change recalculates the loan; a change of the payout's mode alone does not
	chargeMode, err := requestedChargeMode(in)
	if err != nil {
		return nil, err
	}
	if newScheme != nil || edit.SanctionedAmount != nil || chargeModeChanged(l, in) {
		edit.Prepare = func(loan *models.Loan) error {
			if in.OverallPhotoURL != nil {
				loan.OverallPhotoURL = strings.TrimSpace(*in.OverallPhotoURL)
			}
			if newScheme == nil {
				if chargeMode != "" {
					loan.ServiceChargeMode = chargeMode
				}
				return nil
			}
			loan.SchemeID = newScheme.ID
			// the loan was loaded with its old scheme attached; saving it would write that scheme's id back over the new one
			loan.Scheme = *newScheme
			applySchemeSnapshot(loan, newScheme)
			if chargeMode != "" {
				loan.ServiceChargeMode = chargeMode
			}
			// the service charge follows the new scheme, worked out on the amount the loan will start with
			sanctioned := common.RoundMoney(loan.PrincipalAmount - topUpSum)
			if edit.SanctionedAmount != nil {
				sanctioned = common.RoundMoney(*edit.SanctionedAmount)
			}
			loan.ServiceChargeAmount = common.RoundMoney(chargeOnLoanPrincipal(loan.ServiceChargeMode, loan.ServiceChargeType, loan.ServiceChargeValue, sanctioned))
			loan.DueDate = addMonths(loan.OpenedDate, newScheme.DurationMonths)
			ornaments, err := FindByLoanID(ctx, loan.ID)
			if err != nil {
				return err
			}
			recalculateTotals(loan, ornaments)
			return nil
		}
	}
	return edit, nil
}

func scaleSplit(cash, upi, bank, cheque, total, newTotal float64) (float64, float64, float64, float64) {
	if total <= 0 || math.Abs(newTotal-total) < 0.01 {
		return cash, upi, bank, cheque
	}
	scale := newTotal / total
	c := common.RoundMoney(cash * scale)
	u := common.RoundMoney(upi * scale)
	b := common.RoundMoney(bank * scale)
	return c, u, b, common.RoundMoney(newTotal - c - u - b)
}

func LoansForCustomer(ctx context.Context, customerID uint) ([]common.LoanSummary, error) {
	loans, _, err := FindLoans(ctx, LoanFilter{CustomerID: customerID})
	if err != nil {
		return nil, err
	}
	out := make([]common.LoanSummary, len(loans))
	for i, l := range loans {
		out[i] = common.LoanSummary{ID: l.ID, Number: l.LoanNumber, Status: l.Status}
	}
	return out, nil
}

func PurgeLoan(ctx context.Context, loanID uint) error {
	loan, err := findLoanByID(ctx, loanID)
	if err != nil {
		return common.NewNotFound("loan not found")
	}
	var pledges []models.BankPledgeRecord
	if err := config.DB.
		WithContext(ctx).Where("loan_id = ?", loanID).Find(&pledges).Error; err != nil {
		return err
	}
	var movementIDs, expenseIDs []uint
	for _, p := range pledges {
		for _, id := range []*uint{p.CashMovementID, p.ReleaseCashMovementID} {
			if id != nil {
				movementIDs = append(movementIDs, *id)
			}
		}
		for _, id := range []*uint{p.ExpenseID, p.ReleaseExpenseID} {
			if id != nil {
				expenseIDs = append(expenseIDs, *id)
			}
		}
	}
	if err := hardDeleteLoanRows(ctx, loanID); err != nil {
		return err
	}
	return cashbook.DeleteAllLoanCashEntries(ctx, loan.LoanNumber, movementIDs, expenseIDs)
}

func hardDeleteLoanRows(ctx context.Context, loanID uint) error {
	return config.DB.
		WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where(
			"auction_record_id IN (SELECT id FROM auction_records WHERE loan_id = ?)", loanID,
		).Delete(&models.AuctionDecisionRequest{}).Error; err != nil {
			return err
		}
		if err := tx.Where(
			"auction_record_id IN (SELECT id FROM auction_records WHERE loan_id = ?)", loanID,
		).Delete(&models.AuctionNotice{}).Error; err != nil {
			return err
		}
		if err := tx.Where(
			"auction_record_id IN (SELECT id FROM auction_records WHERE loan_id = ?)", loanID,
		).Delete(&models.AuctionEvent{}).Error; err != nil {
			return err
		}
		if err := tx.Where("loan_id = ?", loanID).Delete(&models.AuctionRecord{}).Error; err != nil {
			return err
		}
		if err := tx.Where(
			"request_id IN (SELECT id FROM loan_requests WHERE loan_id = ?)", loanID,
		).Delete(&models.RequestApproval{}).Error; err != nil {
			return err
		}
		if err := tx.Where("loan_id = ?", loanID).Delete(&models.LoanRequest{}).Error; err != nil {
			return err
		}
		if err := tx.Where(
			"bank_pledge_record_id IN (SELECT id FROM bank_pledge_records WHERE loan_id = ?)", loanID,
		).Delete(&models.BankPledgeEvent{}).Error; err != nil {
			return err
		}
		if err := tx.Where("loan_id = ?", loanID).Delete(&models.BankPledgeRecord{}).Error; err != nil {
			return err
		}
		if err := tx.Where("loan_id = ?", loanID).Delete(&models.LoanPayment{}).Error; err != nil {
			return err
		}
		if err := tx.Where("loan_id = ?", loanID).Delete(&models.LoanApproval{}).Error; err != nil {
			return err
		}
		if err := tx.Where(
			"ornament_id IN (SELECT id FROM ornaments WHERE loan_id = ?)", loanID,
		).Delete(&models.OrnamentImage{}).Error; err != nil {
			return err
		}
		if err := tx.Where(
			"ornament_id IN (SELECT id FROM ornaments WHERE loan_id = ?)", loanID,
		).Delete(&models.OrnamentPurityTest{}).Error; err != nil {
			return err
		}
		if err := tx.Where("loan_id = ?", loanID).Delete(&models.Ornament{}).Error; err != nil {
			return err
		}
		if err := tx.Exec(
			"DELETE FROM packet_movements WHERE packet_id IN (SELECT id FROM packets WHERE loan_id = ?)", loanID,
		).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM packets WHERE loan_id = ?", loanID).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM reminders WHERE loan_id = ?", loanID).Error; err != nil {
			return err
		}
		return tx.Unscoped().Delete(&models.Loan{}, loanID).Error
	})
}

func recalculateAndSave(ctx context.Context, l *models.Loan) (*models.Loan, error) {
	ornaments, err := FindByLoanID(ctx, l.ID)
	if err != nil {
		return nil, err
	}
	refreshSchemeLTV(ctx, l)
	recalculateTotals(l, ornaments)
	if err := persistLoan(ctx, l); err != nil {
		return nil, err
	}
	return GetLoan(ctx, l.ID, nil)
}

func SavePurityTest(ctx context.Context, ornamentID uint, in PurityTestInput) (*models.Ornament, error) {
	o, err := findOrnamentByID(ctx, ornamentID)
	if err != nil {
		return nil, common.NewNotFound("ornament not found")
	}
	if _, _, err := ParsePurity(in.TestedPurity); err != nil {
		return nil, common.NewBadRequest("purity must be a karat like \"22K\" (10-24) or a fineness percentage like \"91.6%\" (0-100)")
	}
	if in.TestedGrossWeight <= 0 {
		return nil, common.NewBadRequest("gross weight must be greater than zero")
	}
	t := o.PurityTest
	if t == nil {
		t = &models.OrnamentPurityTest{OrnamentID: ornamentID}
	}
	t.TestedPurity = in.TestedPurity
	t.TestedGrossWeight = in.TestedGrossWeight
	t.TestedDeductionWeight = in.TestedDeductionWeight
	t.TestedNetWeight = in.TestedGrossWeight - in.TestedDeductionWeight
	if t.TestedNetWeight < 0 {
		t.TestedNetWeight = 0
	}
	t.TestingRemarks = in.TestingRemarks
	t.TestedBy = in.TestedBy
	t.TestedAt = in.TestedAt
	if err := insertPurityTest(ctx, t); err != nil {
		return nil, err
	}
	return findOrnamentByID(ctx, ornamentID)
}

func employeeName(ctx context.Context, employeeID uint) string {
	var name string
	if err := config.DB.
		WithContext(ctx).Table("employees").Select("name").Where("id = ?", employeeID).Limit(1).Scan(&name).Error; err != nil {
		log.Printf("employee name lookup failed for employee %d: %v", employeeID, err)
	}
	return name
}

func getInterestCollected(ctx context.Context, from, to time.Time, branchID *uint) (float64, error) {
	return sumInterestCollected(ctx, from, to, branchID)
}

func customerInBranchScope(ctx context.Context, customerID uint, scope *uint) (bool, error) {
	if scope == nil {
		return true, nil
	}
	c, err := common.FindCustomerByID(ctx, customerID)
	if err != nil {
		return false, nil
	}
	return c.BranchID == *scope, nil
}

func requireNoPendingDecision(ctx context.Context, recID uint) error {
	pending, err := hasAnyPendingDecision(ctx, recID)
	if err != nil {
		return err
	}
	if pending {
		return common.NewConflict("resolve the repayment decision first")
	}
	return nil
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "uniqueviolation")
}

func derefUint(p *uint) uint {
	if p == nil {
		return 0
	}
	return *p
}

func normalStatusFor(l *models.Loan, asOf time.Time) string {
	if daysPastDue(l.DueDate, asOf) > 0 {
		return models.StatusOverdue
	}
	if -daysPastDue(l.DueDate, asOf) <= dueSoonWindowDays {
		return models.StatusDueSoon
	}
	return models.StatusActive
}

// loanClosedOn is the date a closed loan was settled: the recorded closing time,
// else (for loans closed before that was recorded) its last payment, else now.
func loanClosedOn(ctx context.Context, l *models.Loan) time.Time {
	if l.ClosedAt != nil {
		return *l.ClosedAt
	}
	var last models.LoanPayment
	if err := config.DB.WithContext(ctx).Where("loan_id = ?", l.ID).Order("paid_on desc, id desc").First(&last).Error; err == nil {
		return last.PaidOn
	}
	return time.Now()
}

// isGoldSold is true once the loan's gold has been auctioned off, so there is
// nothing left to extend or release.
func isGoldSold(status string) bool {
	return status == models.StatusAuctioned || status == models.StatusAuctionedBalanceDue
}

func isLoanTerminal(status string) bool {
	return status == models.StatusClosed || status == models.StatusRejected || isGoldSold(status) || status == "Defaulted"
}

// ensureGoldNotSold stops a request that is already in flight (raised before the auction) from being carried
// through for a loan whose gold has since been auctioned.
func ensureGoldNotSold(ctx context.Context, loanID uint) error {
	l, err := findLoanByID(ctx, loanID)
	if err != nil {
		return common.NewNotFound("loan not found")
	}
	if isGoldSold(l.Status) {
		return common.NewBadRequest("this loan's gold has been auctioned — extension or release is no longer possible")
	}
	return nil
}

func getCustomer360(ctx context.Context, customerID uint, from, to *time.Time) (*Customer360, error) {
	cust, err := common.FindCustomerByID(ctx, customerID)
	if err != nil {
		return nil, common.NewBadRequest("customer does not exist")
	}
	loans, _, err := FindLoans(ctx, LoanFilter{CustomerID: customerID, OpenedFrom: from, OpenedTo: to})
	if err != nil {
		return nil, err
	}
	out := &Customer360{Customer: common.CustomerToResponse(cust)}
	for i := range loans {
		enrichLoan(ctx, &loans[i])
		if loans[i].ApprovalStage == models.ApprovalStageApproved {
			out.TotalDisbursed += loans[i].PrincipalAmount
			out.TotalOutstanding += loans[i].TotalOutstandingBalance
			out.TotalPaid += loans[i].TotalPaid
		}
		switch loans[i].Status {
		case models.StatusClosed, models.StatusAuctioned:
			out.ClosedLoanCount++
		case models.StatusActive, models.StatusDueSoon, models.StatusOverdue, models.StatusClosureRequested,
			models.StatusAuctionedBalanceDue:
			out.ActiveLoanCount++
		}
		if recs, err := findAuctionHistoryByLoanID(ctx, loans[i].ID); err == nil {
			out.AuctionHistory = append(out.AuctionHistory, recs...)
		}
	}
	out.Loans = loans
	return out, nil
}

func listLoansForCustomer(ctx context.Context, customerID uint, from, to *time.Time, search string, limit, offset int) ([]models.Loan, int64, error) {
	if _, err := common.FindCustomerByID(ctx, customerID); err != nil {
		return nil, 0, common.NewBadRequest("customer does not exist")
	}
	return listLoans(ctx, LoanFilter{CustomerID: customerID, OpenedFrom: from, OpenedTo: to, Query: search, Limit: limit, Offset: offset})
}

// kmlOrnPhotoRows lists every ornament with all its printable photos for the KML bond's ornament page.
func kmlOrnPhotoRows(tenantID uint, l *models.Loan) []bondOrnPhotoRow {
	rows := make([]bondOrnPhotoRow, 0, len(l.Ornaments))
	for _, o := range l.Ornaments {
		rows = append(rows, bondOrnPhotoRow{
			Name: o.Name, Purity: o.Purity, Quantity: max(o.Quantity, 1),
			Gross: fmtWeight(o.GrossWeight), Net: fmtWeight(o.NetWeight), Value: fmt.Sprintf("%.0f", o.GoldValue),
			Photos: allPhotos(tenantID, o.Images),
		})
	}
	return rows
}

func bondDataForLoan(ctx context.Context, l *models.Loan) BondData {
	now := time.Now()
	// The agreement is dated the day the loan was opened, not the day it is printed.
	agreementOn := l.OpenedDate
	if agreementOn.IsZero() {
		agreementOn = now
	}
	age := common.AgeFromDOB(l.Customer.DOB, now)
	if age == 0 && l.Customer.Age != nil && *l.Customer.Age > 0 {
		age = *l.Customer.Age // no date of birth on file: the entered age stands in
	}
	ornaments := make([]BondOrnament, 0, len(l.Ornaments))
	for _, o := range l.Ornaments {
		ornaments = append(ornaments, BondOrnament{
			Name:        o.Name,
			Quantity:    o.Quantity,
			Purity:      o.Purity,
			GrossWeight: o.GrossWeight,
			NetWeight:   o.NetWeight,
			Value:       o.GoldValue,
		})
	}
	var aadhaar string
	if l.Customer.AadhaarEncrypted != "" && (config.AadhaarCipher != nil) {
		if plain, err := config.AadhaarCipher.
			Decrypt(l.Customer.AadhaarEncrypted); err == nil {
			aadhaar = plain
		} else {
			log.Printf("pledge agreement: decrypt Aadhaar for customer %d failed: %v", l.Customer.ID, err)
		}
	}
	legalName, addressLine, kmlRegNo, policy := lenderProfile(ctx)
	lenderAge, lenderPAN, lenderAadhaar := lenderIdentity(ctx)
	phones, customerPhoto, overallPhoto, logo := tmlBondExtras(ctx, l, policy)
	showImages, docPhotos := false, template.HTML("")
	var ornRows []bondOrnPhotoRow
	ornPage := false
	if common.PrintImagesOn(ctx) {
		showImages = true
		if tid, ok := config.TenantFromContext(ctx); ok && commonModels.PolicyOrDefault(policy) != commonModels.PolicyTML {
			customerPhoto, overallPhoto = uploadDataURL(tid, l.Customer.PhotoURL), uploadDataURL(tid, l.OverallPhotoURL)
			if commonModels.PolicyOrDefault(policy) == commonModels.PolicyKML {
				// KML: only the customer photo up top; the ornaments and their photos get their own page.
				docPhotos = common.DocPhotosHTML(customerPhoto)
				ornRows, ornPage = kmlOrnPhotoRows(tid, l), overallPhoto != ""
				for _, r := range ornRows {
					ornPage = ornPage || len(r.Photos) > 0
				}
			} else {
				docPhotos = common.DocPhotosHTML(customerPhoto, append([]template.URL{overallPhoto}, ornamentPhotos(tid, l.Ornaments)...)...)
			}
		}
	}
	return BondData{
		OpenedDate:      l.OpenedDate,
		CreatedByName:   l.CreatedByName,
		Brand:           tenantBrand(ctx),
		Phones:          phones,
		CustomerPhoto:   customerPhoto,
		OverallPhoto:    overallPhoto,
		ShowImages:      showImages,
		DocPhotos:       docPhotos,
		OrnPage:         ornPage,
		OrnRows:         ornRows,
		Logo:            logo,
		LoanNumber:      l.LoanNumber,
		CustomerName:    l.Customer.Name,
		Age:             age,
		Address:         l.Customer.Address,
		BranchName:      bondPlace(singleBranch(ctx), l.Branch.Name, addressLine),
		Phone:           l.Customer.Phone,
		PAN:             l.Customer.PAN,
		Aadhaar:         aadhaar,
		PrincipalAmount: l.PrincipalAmount,
		InterestRate:    l.SchemeInterestRate,
		Ornaments:       ornaments,
		Day:             agreementOn.Day(),
		Month:           agreementOn.Month().String(),
		Year:            agreementOn.Year(),
		BusinessName:    businessName(ctx),
		LegalName:       legalName,
		AddressLine:     addressLine,
		KMLRegNo:        kmlRegNo,
		LenderAge:       lenderAge,
		LenderPAN:       lenderPAN,
		LenderAadhaar:   lenderAadhaar,
		Policy:          policy,
		LongTerms:       longTermsOn(ctx),
		DueDate:         l.DueDate,
		LenderSignature: lenderSignature(ctx),
		Disbursements:   bondDisbursements(ctx, l),
	}
}

func fillLenderProfile(ctx context.Context, data *BondData) {
	data.LegalName, data.AddressLine, data.KMLRegNo, data.Policy = lenderProfile(ctx)
	data.LongTerms = longTermsOn(ctx)
	data.LenderAge, data.LenderPAN, data.LenderAadhaar = lenderIdentity(ctx)
	data.BusinessName = businessName(ctx)
	data.LenderSignature = lenderSignature(ctx)
}

func preloadAll(db *gorm.DB) *gorm.DB {
	return db.
		Preload("Branch").
		Preload("Customer").
		Preload("Scheme").
		Preload("Ornaments.PurityTest").
		Preload("Ornaments.Images").
		Preload("Approvals").
		Preload("Payments.BankRef").
		Preload("Pledges")
}

func insertLoan(ctx context.Context, l *models.Loan) error {
	return config.DB.
		WithContext(ctx).Create(l).Error
}

func persistLoan(ctx context.Context, l *models.Loan) error {
	return config.DB.
		WithContext(ctx).Save(l).Error
}

func lockByID(ctx context.Context, tx *gorm.DB, id uint) (*models.Loan, error) {
	var l models.Loan
	if err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&l, id).Error; err != nil {
		return nil, err
	}
	return &l, nil
}

func updateLoanTx(ctx context.Context, tx *gorm.DB, l *models.Loan) error {
	return loanDbOr(ctx, tx).Save(l).Error
}

func loanDbOr(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx
	}
	return config.DB.
		WithContext(ctx)
}

func findLoanByID(ctx context.Context, id uint) (*models.Loan, error) {
	var l models.Loan
	if err := preloadAll(config.DB.
		WithContext(ctx)).First(&l, id).Error; err != nil {
		return nil, err
	}
	nameLoanApprovals(ctx, l.Approvals)
	return &l, nil
}

func findByLoanNumber(ctx context.Context, loanNumber string) (*models.Loan, error) {
	var l models.Loan
	if err := preloadAll(config.DB.
		WithContext(ctx)).Where("loan_number = ?", loanNumber).First(&l).Error; err != nil {
		return nil, err
	}
	nameLoanApprovals(ctx, l.Approvals)
	return &l, nil
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func applyFilters(q *gorm.DB, f LoanFilter) *gorm.DB {
	if len(f.ServicingIn) > 0 {
		// Several tabs at once: keep only rows that can match any of them (the
		// listed statuses, or each servicing class's SQL candidates) so the
		// read-time servicing check in listLoans sees the open book, never the
		// whole loan history.
		now := time.Now()
		var clauses []string
		var args []any
		if len(f.StatusIn) > 0 {
			clauses = append(clauses, "loans.status IN ?")
			args = append(args, f.StatusIn)
		}
		for _, sv := range f.ServicingIn {
			notIn, dueBefore, dueFrom := servicingCandidates(sv, now)
			parts := []string{}
			if len(notIn) > 0 {
				parts = append(parts, "loans.status NOT IN ?")
				args = append(args, notIn)
			}
			if dueFrom != nil {
				parts = append(parts, "loans.due_date >= ?")
				args = append(args, *dueFrom)
			}
			if dueBefore != nil {
				parts = append(parts, "loans.due_date < ?")
				args = append(args, *dueBefore)
			}
			if len(parts) == 0 {
				parts = append(parts, "TRUE")
			}
			clauses = append(clauses, "("+strings.Join(parts, " AND ")+")")
		}
		q = q.Where("("+strings.Join(clauses, " OR ")+")", args...)
	} else if len(f.StatusIn) > 0 {
		q = q.Where("loans.status IN ?", f.StatusIn)
	} else if f.Status != "" {
		q = q.Where("loans.status = ?", f.Status)
	}
	if f.BranchID != 0 {
		q = q.Where("loans.branch_id = ?", f.BranchID)
	}
	if len(f.BranchIDs) > 0 {
		q = q.Where("loans.branch_id IN ?", f.BranchIDs)
	}
	if f.CustomerID != 0 {
		q = q.Where("loans.customer_id = ?", f.CustomerID)
	}
	if len(f.CustomerIDs) > 0 {
		q = q.Where("loans.customer_id IN ?", f.CustomerIDs)
	}
	if f.SchemeID != 0 {
		q = q.Where("loans.scheme_id = ?", f.SchemeID)
	}
	if len(f.SchemeIDs) > 0 {
		q = q.Where("loans.scheme_id IN ?", f.SchemeIDs)
	}
	if len(f.AuctionStages) > 0 {
		// the loan's latest auction record is at one of these stages
		// A case still before the sale (eligible / notice / scheduled) is not live once the loan is cleared or closed,
		// so a loan paid off or released with a stale record left at one of those stages is not counted.
		q = q.Where("EXISTS (SELECT 1 FROM auction_records ar WHERE ar.loan_id = loans.id AND ar.stage IN ? AND ar.id = (SELECT MAX(id) FROM auction_records WHERE loan_id = loans.id)"+
			" AND (ar.stage NOT IN ? OR loans.status NOT IN ?))", f.AuctionStages,
			[]string{models.AuctionStageEligible, models.AuctionStageNotice, models.AuctionStageScheduled},
			[]string{models.StatusClosed, models.StatusRejected, models.StatusClosureRequested})
	}
	if len(f.LoanIDs) > 0 {
		q = q.Where("loans.id IN ?", f.LoanIDs)
	}
	if f.Query != "" {
		like := "%" + f.Query + "%"
		q = q.Joins("JOIN customers ON customers.id = loans.customer_id")
		switch {
		case common.IsDigitQuery(f.Query) && f.ExcludeBankPledged:
			// a number finds a loan by the start of its loan number (or packet number), not by digits inside a customer's code
			q = q.Where("("+common.NumericPrefixSQL("loans.loan_number")+" OR EXISTS (SELECT 1 FROM packets pk WHERE pk.loan_id = loans.id AND "+common.NumericPrefixSQL("pk.code")+"))", common.NumericPrefixArg(f.Query), common.NumericPrefixArg(f.Query))
		case common.IsDigitQuery(f.Query) && f.BankPledgeStatus == models.BankPledgeStatusPledged:
			// Bank Re-pledge Active tab: a number may also be a customer code or part of a bank name (as on History)
			q = q.Where("("+common.NumericPrefixSQL("loans.loan_number")+" OR customers.code ILIKE ? OR EXISTS (SELECT 1 FROM bank_pledge_records bpq WHERE bpq.loan_id = loans.id AND bpq.status = ? AND bpq.bank_name ILIKE ?))", common.NumericPrefixArg(f.Query), like, models.BankPledgeStatusRecordActive, like)
		case common.IsDigitQuery(f.Query):
			q = q.Where("("+common.NumericPrefixSQL("loans.loan_number")+")", common.NumericPrefixArg(f.Query))
		case f.ExcludeBankPledged:
			// the bank re-pledge picker also finds a loan by its packet number
			q = q.Where("loans.loan_number ILIKE ? OR customers.name ILIKE ? OR customers.code ILIKE ? OR EXISTS (SELECT 1 FROM packets pk WHERE pk.loan_id = loans.id AND pk.code ILIKE ?)", like, like, like, like)
		case f.BankPledgeStatus == models.BankPledgeStatusPledged:
			// the Bank Re-pledge Active tab also finds a loan by the bank holding its gold
			q = q.Where("loans.loan_number ILIKE ? OR customers.name ILIKE ? OR customers.code ILIKE ? OR EXISTS (SELECT 1 FROM bank_pledge_records bpq WHERE bpq.loan_id = loans.id AND bpq.status = ? AND bpq.bank_name ILIKE ?)", like, like, like, models.BankPledgeStatusRecordActive, like)
		default:
			q = q.Where("loans.loan_number ILIKE ? OR customers.name ILIKE ? OR customers.code ILIKE ?", like, like, like)
		}
	}
	if f.BranchScope != nil {
		q = q.Where("loans.branch_id = ?", *f.BranchScope)
	}
	// On the Bank Re-pledge Active tab the date range bounds the active pledge's
	// date, not the loan's opening date.
	rangeCol, rangeFrom := "loans.opened_date", ""
	if f.BankPledgeStatus == models.BankPledgeStatusPledged {
		rangeCol, rangeFrom = "bp_range.pledge_date", "bp_range"
	}
	scoped := func(q *gorm.DB, cond string, arg time.Time) *gorm.DB {
		if rangeFrom == "" {
			return q.Where(cond, arg)
		}
		return q.Where("EXISTS (SELECT 1 FROM bank_pledge_records bp_range WHERE bp_range.loan_id = loans.id AND bp_range.status = ? AND "+cond+")",
			models.BankPledgeStatusRecordActive, arg)
	}
	if f.OpenedFrom != nil {
		q = scoped(q, rangeCol+" >= ?", startOfDay(*f.OpenedFrom))
	}
	if f.OpenedTo != nil {
		q = scoped(q, rangeCol+" < ?", startOfDay(*f.OpenedTo).AddDate(0, 0, 1))
	}
	if f.ExcludeBankPledged {
		// a loan with only some ornaments pledged can still take another pledge; only a whole-loan pledge excludes it
		// A pledge that lists every ornament id explicitly covers the whole loan too, so a loan stays
		// eligible only while it has an unreleased ornament that no active pledge covers.
		q = q.Where("(loans.bank_pledge_status <> ? OR (NOT EXISTS (SELECT 1 FROM bank_pledge_records bp WHERE bp.loan_id = loans.id AND bp.status = ? AND bp.ornament_ids = 'null') AND EXISTS (SELECT 1 FROM ornaments o WHERE o.loan_id = loans.id AND o.released_at IS NULL AND NOT EXISTS (SELECT 1 FROM bank_pledge_records bp2 WHERE bp2.loan_id = loans.id AND bp2.status = ? AND bp2.ornament_ids::jsonb @> to_jsonb(o.id)))))", models.BankPledgeStatusPledged, models.BankPledgeStatusRecordActive, models.BankPledgeStatusRecordActive)
		q = q.Where("loans.status NOT IN ?", models.BankPledgeIneligibleStatuses)
	}
	if len(f.PledgeBanks) > 0 {
		q = q.Where("EXISTS (SELECT 1 FROM bank_pledge_records bp_bank WHERE bp_bank.loan_id = loans.id AND bp_bank.status = ? AND bp_bank.bank_name IN ?)", models.BankPledgeStatusRecordActive, f.PledgeBanks)
	}
	if f.BankPledgeStatus == models.BankPledgeStatusPledged {
		// "Pledged" means the loan has an active pledge record — the loan's own status column can lag behind the
		// records, which made this list and the dashboard's Bank-Pledged card disagree.
		q = q.Where("EXISTS (SELECT 1 FROM bank_pledge_records bp_act WHERE bp_act.loan_id = loans.id AND bp_act.status = ?)", models.BankPledgeStatusRecordActive)
	} else if f.BankPledgeStatus != "" {
		q = q.Where("loans.bank_pledge_status = ?", f.BankPledgeStatus)
	}
	if len(f.BankPledgeStatuses) > 0 {
		q = q.Where("loans.bank_pledge_status IN ?", f.BankPledgeStatuses)
	}
	if f.DueToday {
		today := startOfDay(time.Now())
		q = q.Where("loans.status IN ?", openServicingStatuses).
			Where("loans.due_date >= ? AND loans.due_date < ?", today, today.AddDate(0, 0, 1))
	}
	if f.OnlyDefaulted {
		q = q.Where("loans.status NOT IN ?", notDefaultableStatuses).
			Where("loans.due_date < ?", startOfDay(time.Now()).AddDate(0, 0, -defaultedAfterDays))
	}
	if f.Servicing != "" {
		notIn, dueBefore, dueFrom := servicingCandidates(f.Servicing, time.Now())
		if len(notIn) > 0 {
			q = q.Where("loans.status NOT IN ?", notIn)
		}
		if dueFrom != nil {
			q = q.Where("loans.due_date >= ?", *dueFrom)
		}
		if dueBefore != nil {
			q = q.Where("loans.due_date < ?", *dueBefore)
		}
	}
	if f.AllAuctionCases {
		// An Auctioned loan stays a case while its sale is not concluded (a surplus still to be settled).
		q = q.Where("(loans.status IN ?) OR (loans.status NOT IN ? AND loans.due_date < ?) OR (loans.status = ? AND EXISTS (SELECT 1 FROM auction_records ar WHERE ar.loan_id = loans.id AND ar.stage NOT IN ?))",
			[]string{models.StatusAuctionEligible, models.StatusAuctionedBalanceDue},
			notDefaultableStatuses, startOfDay(time.Now()).AddDate(0, 0, -defaultedAfterDays),
			models.StatusAuctioned, []string{models.AuctionStageSettled, models.AuctionStageWithdrawn})
	}
	return q
}

func FindLoans(ctx context.Context, f LoanFilter) ([]models.Loan, int64, error) {
	base := preloadAll(config.DB.
		WithContext(ctx)).Model(&models.Loan{})
	if f.BankPledgeStatus == models.BankPledgeStatusPledged {
		// One row per loan — a join on the pledge records would repeat a loan with two active pledges and make the
		// rows disagree with the page count and the dashboard card.
		base = base.Order(clause.Expr{SQL: "(SELECT MAX(bpo.pledge_date) FROM bank_pledge_records bpo WHERE bpo.loan_id = loans.id AND bpo.status = ?) desc, loans.id desc", Vars: []interface{}{models.BankPledgeStatusRecordActive}})
	} else {
		base = base.Order("loans.opened_date desc, loans.id desc")
	}
	q := applyFilters(base, f)
	var total int64
	if f.Limit > 0 {
		if err := applyFilters(config.DB.
			WithContext(ctx).Model(&models.Loan{}), f).Count(&total).Error; err != nil {
			return nil, 0, err
		}
		q = q.Limit(f.Limit)
	}
	if f.Offset > 0 {
		q = q.Offset(f.Offset)
	}
	var loans []models.Loan
	err := q.Find(&loans).Error
	return loans, total, err
}

// CountLoans counts the loans matching f in SQL, without loading them.
func CountLoans(ctx context.Context, f LoanFilter) (int64, error) {
	return countFiltered(ctx, f)
}

func countFiltered(ctx context.Context, f LoanFilter) (int64, error) {
	var count int64
	err := applyFilters(config.DB.
		WithContext(ctx).Model(&models.Loan{}), f).Count(&count).Error
	return count, err
}

func countAll(ctx context.Context) (int64, error) {
	var count int64
	err := config.DB.
		WithContext(ctx).Model(&models.Loan{}).Count(&count).Error
	return count, err
}

func maxLoanNumberSuffix(ctx context.Context) (int, error) {
	var maxSuffix int
	err := config.DB.
		WithContext(ctx).Model(&models.Loan{}).Unscoped().
		Select("COALESCE(MAX(CAST(SUBSTRING(loan_number FROM 'LN-(\\d+)') AS INTEGER)), 0)").
		Scan(&maxSuffix).Error
	return maxSuffix, err
}

// findOpenForNotifications loads every open loan with all of its own columns
// (accrual and the notified-at stamps need them) and the customer's phone.
// FindOpenForCalendar's narrow column list is not enough for that job: a
// partly-loaded loan never sees its notified-at stamps, so it re-notified every
// hour, and saving it back would write zeros over the columns it never read.
func findOpenForNotifications(ctx context.Context) ([]models.Loan, error) {
	var loans []models.Loan
	err := config.DB.
		WithContext(ctx).
		Preload("Customer", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "name", "code", "phone")
		}).
		Where("status IN ?", []string{models.StatusActive, models.StatusDueSoon, models.StatusOverdue}).
		Find(&loans).Error
	return loans, err
}

// persistNotificationStamps saves only the three notified-at columns.
func persistNotificationStamps(ctx context.Context, l *models.Loan) error {
	return config.DB.
		WithContext(ctx).Model(&models.Loan{}).Where("id = ?", l.ID).
		Updates(map[string]any{
			"due_soon_notified_at": l.DueSoonNotifiedAt,
			"overdue_notified_at":  l.OverdueNotifiedAt,
			"interest_reminded_at": l.InterestRemindedAt,
		}).Error
}

func FindOpenForCalendar(ctx context.Context) ([]models.Loan, error) {
	var loans []models.Loan
	err := config.DB.
		WithContext(ctx).
		Select("id", "loan_number", "customer_id", "branch_id", "opened_date", "due_date", "status").
		Preload("Customer", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "name", "code")
		}).
		Where("status IN ?", []string{models.StatusActive, models.StatusDueSoon, models.StatusOverdue, models.StatusClosureRequested, models.StatusAuctionEligible}).
		Find(&loans).Error
	return loans, err
}

func CreateLoan(c echo.Context) error {
	ctx := auth.RequestContext(c)
	var req loanRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "Invalid input"})
	}
	input, err := req.toInput()
	if err != nil {
		return common.FailErr(c, err)
	}
	// Staff can only open loans for customers they can see (their own branch).
	if !customerInScope(c, ctx, input.CustomerID) {
		return nil
	}
	input.BranchID = auth.EnforceBranchOnWrite(c, input.BranchID)
	if actorID, _, _ := auth.ActorFromContext(c); actorID != 0 {
		input.CreatedByEmployeeID = actorID
		input.CreatedByName = employeeName(ctx, actorID)
	}
	rec, err := SaveLoan(ctx, input)
	if err != nil {
		return common.FailErr(c, err)
	}
	if req.DraftID != nil {
		actorEmployeeID, _, _ := auth.ActorFromContext(c)
		deleteDraftQuietly(ctx, *req.DraftID, actorEmployeeID)
	}
	return common.Success(c, http.StatusOK, rec)
}

func ListLoans(c echo.Context) error {
	ctx := auth.RequestContext(c)
	page, limit, offset := common.PageParams(c)
	f := LoanFilter{Query: strings.TrimSpace(c.QueryParam("search"))}
	if statuses := splitCSV(c.QueryParam("status")); len(statuses) > 1 {
		f.StatusIn = statuses
	} else {
		applyStatusParam(&f, c.QueryParam("status"))
	}
	if !applyAuctionCase(&f, c.QueryParam("auction_case")) {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid auctionCase: expected all, eligible, defaulted or auctioned_balance_due"})
	}
	if svs := splitCSV(strings.ToLower(c.QueryParam("servicing"))); len(svs) > 0 {
		for _, sv := range svs {
			if !validServicing(sv) {
				return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid servicing: expected due_soon, overdue or defaulted"})
			}
		}
		if len(svs) == 1 && len(f.StatusIn) == 0 && f.Status == "" {
			f.DueToday, f.Servicing = false, svs[0]
		} else if len(svs) == 1 && f.Status == "" {
			f.DueToday, f.ServicingIn = false, svs
		} else {
			if f.Status != "" {
				f.StatusIn = append(f.StatusIn, f.Status)
			}
			f.Status, f.DueToday, f.ServicingIn = "", false, svs
		}
	}
	f.ExcludeBankPledged = c.QueryParam("exclude_bank_pledged") == "true"
	if pledge := splitCSV(c.QueryParam("bank_pledge_status")); len(pledge) > 1 {
		f.BankPledgeStatuses = pledge
	} else {
		f.BankPledgeStatus = c.QueryParam("bank_pledge_status")
	}
	if ids := parseUintCSV(c.QueryParam("branch_id")); len(ids) == 1 {
		f.BranchID = ids[0]
	} else {
		f.BranchIDs = ids
	}
	if ids := parseUintCSV(c.QueryParam("customer_id")); len(ids) == 1 {
		f.CustomerID = ids[0]
	} else {
		f.CustomerIDs = ids
	}
	f.PledgeBanks = splitCSV(c.QueryParam("bank"))
	f.AuctionStages = splitCSV(c.QueryParam("auction_stage"))
	if ids := parseUintCSV(c.QueryParam("scheme_id")); len(ids) == 1 {
		f.SchemeID = ids[0]
	} else {
		f.SchemeIDs = ids
	}
	from, to, ok := parseOpenedRange(c)
	if !ok {
		return nil
	}
	f.OpenedFrom, f.OpenedTo = from, to
	f.BranchScope = auth.GetBranchScope(c)
	if limit > 0 {
		f.Limit, f.Offset = limit, offset
		rec, total, err := listLoans(ctx, f)
		if err != nil {
			return common.FailErr(c, err)
		}
		return common.SuccessPage(c, page, limit, total, rec)
	}
	// Unpaged: callers ask for a narrowed set (e.g. the open loan book); the
	// cap stops an unfiltered request from loading a whole long history.
	f.Limit = unpagedLoanCap
	rec, _, err := listLoans(ctx, f)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.SuccessAll(c, rec)
}

const unpagedLoanCap = 5000

func GetLoanById(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := common.IDParam(c, "id")
	if err != nil {
		return common.FailErr(c, err)
	}
	rec, err := GetLoan(ctx, id, auth.GetBranchScope(c))
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, rec)
}

func GetLoanByNumber(c echo.Context) error {
	ctx := auth.RequestContext(c)
	rec, err := getByLoanNumber(ctx, c.Param("loan_number"))
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, rec)
}

func UpdateLoan(c echo.Context) error {
	loanID, err := common.IDParam(c, "id")
	if err != nil {
		return common.FailErr(c, err)
	}
	var req updateLoanRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "Invalid input"})
	}
	if dry, _ := strconv.ParseBool(c.QueryParam("dry_run")); dry {
		res, err := PreviewLoanEdit(auth.RequestContext(c), loanID, UpdateLoanInput{
			SchemeID: req.SchemeID, PrincipalAmount: req.PrincipalAmount, ServiceChargeMode: req.ServiceChargeMode,
			CashAmount: req.CashAmount, UpiAmount: req.UpiAmount, BankTransferAmount: req.BankTransferAmount, BankID: req.BankID,
			AdjustFollowing: req.AdjustFollowing,
			ReversePacket:   req.ReversePacket, RestorePartial: req.RestorePartial,
		})
		if err != nil {
			return common.FailErr(c, err)
		}
		return common.Success(c, http.StatusOK, res)
	}
	if (req.BranchID != nil || req.LockerID != nil) && !auth.IsCrossBranchRole(c) {
		return common.FailErr(c, common.NewForbidden("changing a loan's branch or locker needs the permission to view all branches"))
	}
	var openedOn *time.Time
	if req.OpenedDate != nil && strings.TrimSpace(*req.OpenedDate) != "" {
		d, err := parsePaidOn(strings.TrimSpace(*req.OpenedDate))
		if err != nil {
			return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid opened_date: expected YYYY-MM-DD"})
		}
		openedOn = &d
	}
	actorEmployeeID, actorRole, _ := auth.ActorFromContext(c)
	rec, err := updateLoan(auth.RequestContext(c), loanID, UpdateLoanInput{
		SchemeID:          req.SchemeID,
		PrincipalAmount:   req.PrincipalAmount,
		ServiceChargeMode: req.ServiceChargeMode,
		OpenedDate:        openedOn,
		OverallPhotoURL:   req.OverallPhotoURL,
		AdditionalInfo:    req.AdditionalInfo,
		CashAmount:        req.CashAmount, UpiAmount: req.UpiAmount, BankTransferAmount: req.BankTransferAmount, BankID: req.BankID,
		BranchID: req.BranchID, LockerID: req.LockerID, AdjustFollowing: req.AdjustFollowing,
		ReversePacket: req.ReversePacket, RestorePartial: req.RestorePartial,
		ActorEmployeeID: actorEmployeeID,
		ActorRole:       actorRole,
	})
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, rec)
}

func RecordPurityTest(c echo.Context) error {
	ctx := auth.RequestContext(c)
	ornamentID, err := common.IDParam(c, "ornament_id")
	if err != nil {
		return common.FailErr(c, err)
	}
	var req purityTestRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "Invalid input"})
	}
	testedAt, err := parseDate(req.TestedAt)
	if err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid tested_at: expected YYYY-MM-DD"})
	}
	rec, err := SavePurityTest(ctx, ornamentID, PurityTestInput{
		TestedPurity:          req.TestedPurity,
		TestedGrossWeight:     req.TestedGrossWeight,
		TestedDeductionWeight: req.TestedDeductionWeight,
		TestingRemarks:        req.TestingRemarks,
		TestedBy:              req.TestedBy,
		TestedAt:              testedAt,
	})
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, rec)
}

func GetCustomer360(c echo.Context) error {
	ctx := auth.RequestContext(c)
	customerID, err := common.IDParam(c, "id")
	if err != nil {
		return common.FailErr(c, err)
	}
	if !customerInScope(c, ctx, customerID) {
		return nil
	}
	var from, to *time.Time
	if v := c.QueryParam("from"); v != "" {
		parsed, err := parseDate(v)
		if err != nil {
			return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid from: expected YYYY-MM-DD"})
		}
		from = &parsed
	}
	if v := c.QueryParam("to"); v != "" {
		parsed, err := parseDate(v)
		if err != nil {
			return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid to: expected YYYY-MM-DD"})
		}
		to = &parsed
	}
	if from != nil && to != nil && to.Before(*from) {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid range: to is before from"})
	}
	rec, err := getCustomer360(ctx, customerID, from, to)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, rec)
}

func ListLoansForCustomer(c echo.Context) error {
	ctx := auth.RequestContext(c)
	page, limit, offset := common.PageParams(c)
	customerID, err := common.IDParam(c, "id")
	if err != nil {
		return common.FailErr(c, err)
	}
	if !customerInScope(c, ctx, customerID) {
		return nil
	}
	from, to, ok := parseOpenedRange(c)
	if !ok {
		return nil
	}
	rec, total, err := listLoansForCustomer(ctx, customerID, from, to, strings.TrimSpace(c.QueryParam("search")), limit, offset)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.SuccessPage(c, page, limit, total, rec)
}

func GetInterestCollected(c echo.Context) error {
	ctx := auth.RequestContext(c)
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	to := now
	if v := c.QueryParam("from"); v != "" {
		parsed, err := parseDate(v)
		if err != nil {
			return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid from: expected YYYY-MM-DD"})
		}
		from = parsed
	}
	if v := c.QueryParam("to"); v != "" {
		parsed, err := parseDate(v)
		if err != nil {
			return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid to: expected YYYY-MM-DD"})
		}
		to = parsed
	}
	total, err := getInterestCollected(ctx, from, to, auth.GetBranchScope(c))
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, echo.Map{"interest_collected": total, "from": from.Format("2006-01-02"), "to": to.Format("2006-01-02")})
}

func GetNextLoanNumber(c echo.Context) error {
	maxSuffix, err := maxLoanNumberSuffix(auth.RequestContext(c))
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, echo.Map{"loan_number": fmt.Sprintf("LN-%05d", maxSuffix+1)})
}

func HardDeleteLoan(c echo.Context) error {
	loanID, err := common.IDParam(c, "id")
	if err != nil {
		return common.FailErr(c, err)
	}
	if err := PurgeLoan(auth.RequestContext(c), loanID); err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, echo.Map{"deleted": true})
}

// ensurePayoutFunds checks a payout by how it moves: the Cash part against cash in hand, the UPI / Bank
// Transfer part against the bank it leaves from. Skipped in demo runs, like ensureCashInHand.
func ensurePayoutFunds(ctx context.Context, branchID uint, cash float64, bankID *uint, bankAmount float64) error {
	if config.IsDemoRun(ctx) {
		return nil
	}
	return cashbook.EnsurePayoutFunds(ctx, branchID, cash, bankID, bankAmount)
}
