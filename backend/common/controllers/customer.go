package controllers

import (
	"cloudhouse/backend/auth"
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/config"
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var customerPhoneRe = regexp.MustCompile(`^\d{10}$`)
var customerPANRe = regexp.MustCompile(`^[A-Z]{5}\d{4}[A-Z]$`)
var customerAadhaarRe = regexp.MustCompile(`^\d{12}$`)

type customerRequest struct {
	Name              string  `json:"name" binding:"required"`
	Phone             string  `json:"phone"`
	Email             *string `json:"email"`
	DOB               string  `json:"dob"`
	Address           string  `json:"address"`
	BranchID          uint    `json:"branch_id" binding:"required"`
	PhotoURL          string  `json:"photo_url"`
	IdentityProofURL  string  `json:"identity_proof_url"`
	AddressProofURL   string  `json:"address_proof_url"`
	KYCDocumentURL    string  `json:"kyc_document_url"`
	PAN               string  `json:"pan"`
	Aadhaar           string  `json:"aadhaar"`
	NomineeName       string  `json:"nominee_name"`
	NomineeRelation   string  `json:"nominee_relation"`
	NomineePhone      string  `json:"nominee_phone"`
	FatherName        string  `json:"father_name"`
	District          string  `json:"district"`
	Taluk             string  `json:"taluk"`
	Village           string  `json:"village"`
	Place             string  `json:"place"`
	PinCode           string  `json:"pin_code"`
	Age               *int    `json:"age"`
	CustomerType      string  `json:"customer_type"`
	BankAccountName   string  `json:"bank_account_name"`
	BankAccountNumber string  `json:"bank_account_number"`
	BankIFSC          string  `json:"bank_ifsc"`
}

type startAadhaarVerifyRequest struct {
	RedirectURL string `json:"redirect_url" binding:"required"`
}

type CustomerFilter struct {
	Query         string
	BranchID      *uint
	BranchIDs     []uint
	PANStatus     string
	AadhaarStatus string
	CustomerType  string
	Limit         int
	Offset        int
}

type CustomerCreateInput struct {
	Name  string
	Phone string
	// Email is nil when the form did not send it (an older app), so an update keeps the saved one.
	Email             *string
	DOB               time.Time
	Address           string
	BranchID          uint
	PhotoURL          string
	IdentityProofURL  string
	AddressProofURL   string
	KYCDocumentURL    string
	PAN               string
	Aadhaar           string
	NomineeName       string
	NomineeRelation   string
	NomineePhone      string
	FatherName        string
	District          string
	Taluk             string
	Village           string
	Place             string
	PinCode           string
	Age               *int
	CustomerType      string
	BankAccountName   string
	BankAccountNumber string
	BankIFSC          string
	// ConfirmSamePerson: an investor being added shares a phone / PAN / Aadhaar with one under another name, and
	// the user has confirmed they are the same person (investors only; see checkInvestorIdentity).
	ConfirmSamePerson bool
}

type CustomerUpdateInput = CustomerCreateInput

func splitStringCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseUintCSV(s string) []uint {
	if s == "" {
		return nil
	}
	var out []uint
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		v, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			continue
		}
		out = append(out, uint(v))
	}
	return out
}

func parseDOB(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse("2006-01-02", s)
}

func (req customerRequest) toInput() (CustomerCreateInput, error) {
	dob, err := parseDOB(req.DOB)
	if err != nil {
		return CustomerCreateInput{}, NewBadRequest("invalid dob: expected YYYY-MM-DD")
	}
	if e := derefEmail(req.Email); e != "" && (len(e) > 160 || !strings.Contains(e, "@") || strings.ContainsAny(e, " ,;<>")) {
		return CustomerCreateInput{}, NewBadRequest("Email address is not valid")
	}
	return CustomerCreateInput{
		Name:              req.Name,
		Phone:             req.Phone,
		Email:             req.Email,
		DOB:               dob,
		Address:           req.Address,
		BranchID:          req.BranchID,
		PhotoURL:          req.PhotoURL,
		IdentityProofURL:  req.IdentityProofURL,
		AddressProofURL:   req.AddressProofURL,
		KYCDocumentURL:    req.KYCDocumentURL,
		PAN:               req.PAN,
		Aadhaar:           req.Aadhaar,
		NomineeName:       req.NomineeName,
		NomineeRelation:   req.NomineeRelation,
		NomineePhone:      req.NomineePhone,
		FatherName:        req.FatherName,
		District:          req.District,
		Taluk:             req.Taluk,
		Village:           req.Village,
		Place:             req.Place,
		PinCode:           req.PinCode,
		Age:               req.Age,
		CustomerType:      req.CustomerType,
		BankAccountName:   req.BankAccountName,
		BankAccountNumber: req.BankAccountNumber,
		BankIFSC:          req.BankIFSC,
	}, nil
}

func ToResponseList(customers []commonModels.Customer) []commonModels.CustomerResponse {
	out := make([]commonModels.CustomerResponse, len(customers))
	for i := range customers {
		out[i] = CustomerToResponse(&customers[i])
	}
	return out
}

func insertCustomer(ctx context.Context, c *commonModels.Customer) error {
	return config.DB.
		WithContext(ctx).Create(c).Error
}

func findCustomers(ctx context.Context, f CustomerFilter) ([]commonModels.Customer, int64, error) {
	var customers []commonModels.Customer
	q := config.DB.
		WithContext(ctx).Preload("Branch")
	if f.Query != "" {
		if IsDigitQuery(f.Query) {
			q = q.Order(clause.Expr{SQL: NumericExactFirstOrder("code"), Vars: []any{NumericExactFirstArg(f.Query)}})
			// A number finds a customer by ID or by the start of a phone number — not by
			// digits that merely occur somewhere inside a phone number or code.
			q = q.Where("("+NumericPrefixSQL("code")+" OR phone LIKE ?)", NumericPrefixArg(f.Query), f.Query+"%")
		} else {
			like := "%" + f.Query + "%"
			q = q.Where("(name ILIKE ? OR code ILIKE ? OR phone ILIKE ?)", like, like, f.Query+"%")
		}
	}
	if f.BranchID != nil {
		q = q.Where("branch_id = ?", *f.BranchID)
	}
	if len(f.BranchIDs) > 0 {
		q = q.Where("branch_id IN ?", f.BranchIDs)
	}
	// pan_status / aadhaar_status accept a single value or a comma-separated list.
	if vals := splitStringCSV(f.PANStatus); len(vals) > 0 {
		q = q.Where("pan_status IN ?", vals)
	}
	if vals := splitStringCSV(f.AadhaarStatus); len(vals) > 0 {
		q = q.Where("aadhaar_status IN ?", vals)
	}
	if f.CustomerType != "" {
		q = q.Where("customer_type = ?", f.CustomerType)
	}
	q = q.Order("id asc")
	var total int64
	if f.Limit > 0 {
		if err := q.Session(&gorm.Session{}).Model(&commonModels.Customer{}).Count(&total).Error; err != nil {
			return nil, 0, err
		}
		q = q.Limit(f.Limit).Offset(f.Offset)
	}
	err := q.Find(&customers).Error
	return customers, total, err
}

func FindCustomerByID(ctx context.Context, id uint) (*commonModels.Customer, error) {
	var c commonModels.Customer
	if err := config.DB.
		WithContext(ctx).Preload("Branch").First(&c, id).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func findCustomerByCode(ctx context.Context, code string) (*commonModels.Customer, error) {
	var c commonModels.Customer
	if err := config.DB.
		WithContext(ctx).Preload("Branch").Where("code = ?", code).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func FindByPhone(ctx context.Context, phone string) (*commonModels.Customer, error) {
	var c commonModels.Customer
	if err := config.DB.
		WithContext(ctx).Preload("Branch").Where("phone = ?", phone).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func findByPAN(ctx context.Context, pan string) (*commonModels.Customer, error) {
	var c commonModels.Customer
	if err := config.DB.
		WithContext(ctx).Where("pan = ?", pan).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func findByAadhaarHash(ctx context.Context, hash string) (*commonModels.Customer, error) {
	var c commonModels.Customer
	if err := config.DB.
		WithContext(ctx).Where("aadhaar_hash = ?", hash).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func persistCustomer(ctx context.Context, c *commonModels.Customer) error {
	return config.DB.
		WithContext(ctx).Omit("Branch").Save(c).Error
}

func removeCustomer(ctx context.Context, id uint) error {
	return config.DB.
		WithContext(ctx).Delete(&commonModels.Customer{}, id).Error
}

func customerDB() config.Conn {
	return config.DB
}

func countCustomerAll(ctx context.Context) (int64, error) {
	var count int64
	err := config.DB.
		WithContext(ctx).Unscoped().Model(&commonModels.Customer{}).Count(&count).Error
	return count, err
}

func customerMaxCodeSuffix(ctx context.Context) (int, error) {
	var maxSuffix int
	err := config.DB.
		WithContext(ctx).Model(&commonModels.Customer{}).Unscoped().
		Select("COALESCE(MAX(CAST(SUBSTRING(code FROM 'CUST-(\\d+)') AS INTEGER)), 0)").
		Scan(&maxSuffix).Error
	return maxSuffix, err
}

// customerValidate checks a borrower. Investors live in their own table (see investor.go), so a
// customer can no longer be typed "Investor".
func customerValidate(in CustomerCreateInput) error {
	if in.CustomerType != "" && in.CustomerType != "Borrower" {
		return NewBadRequest("customer type must be Borrower — investors are managed under Investments")
	}
	return partyValidate(in, false)
}

// partyValidate holds the checks a borrower and an investor share; an investor must also carry
// bank details, PAN and Aadhaar.
func partyValidate(in CustomerCreateInput, investor bool) error {
	if in.Name == "" {
		return NewBadRequest("name is required")
	}
	if in.Phone == "" {
		return NewBadRequest("phone is required")
	}
	if !customerPhoneRe.MatchString(in.Phone) {
		return NewBadRequest("phone must be a 10-digit number")
	}
	if in.BranchID == 0 {
		return NewBadRequest("branch is required")
	}
	// PAN and Aadhaar are optional for a borrower, but never malformed when given
	// (normalizeKYC has already upper-cased the PAN and stripped Aadhaar spaces).
	if in.PAN != "" && !customerPANRe.MatchString(in.PAN) {
		return NewBadRequest("PAN must look like ABCDE1234F")
	}
	if in.Aadhaar != "" && !customerAadhaarRe.MatchString(in.Aadhaar) {
		return NewBadRequest("Aadhaar must be exactly 12 digits")
	}
	if strings.ContainsAny(in.NomineeName, "0123456789") {
		return NewBadRequest("nominee name must not contain digits")
	}
	if strings.ContainsAny(in.NomineeRelation, "0123456789") {
		return NewBadRequest("nominee relation must not contain digits")
	}
	if in.BankAccountNumber != "" && (len(in.BankAccountNumber) > 18 || strings.Trim(in.BankAccountNumber, "0123456789") != "") {
		return NewBadRequest("bank account number must be digits only, up to 18 digits")
	}
	if investor {
		// The bank details are optional for an investor; when given, the account number is checked above.
		if in.PAN == "" || in.Aadhaar == "" {
			return NewBadRequest("PAN and Aadhaar are required for an investor")
		}
	}
	return nil
}

func checkCustomerBranch(ctx context.Context, id uint) error {
	ok, err := BranchExists(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return NewBadRequest("branch does not exist")
	}
	return nil
}

func checkCustomerPhoneUnique(ctx context.Context, phone string, excludeID uint) error {
	if phone == "" {
		return nil
	}
	existing, err := FindByPhone(ctx, phone)
	if err == nil && existing.ID != excludeID {
		return NewConflict("phone number is already registered to another customer")
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return nil
}

func customerPhoneConflict(err error) error {
	if err != nil && strings.Contains(err.Error(), "uq_customers_tenant_phone") {
		return NewConflict("phone number is already registered to another customer")
	}
	return err
}

func normalizeKYC(in *CustomerCreateInput) {
	in.PAN = strings.ToUpper(strings.TrimSpace(in.PAN))
	in.Aadhaar = strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(in.Aadhaar))
}

func checkPANUnique(ctx context.Context, pan string, excludeID uint) error {
	if pan == "" {
		return nil
	}
	existing, err := findByPAN(ctx, pan)
	if err == nil && existing.ID != excludeID {
		return NewConflict("PAN is already registered to another customer")
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return nil
}

func checkAadhaarUnique(ctx context.Context, hash string, excludeID uint) error {
	if hash == "" {
		return nil
	}
	existing, err := findByAadhaarHash(ctx, hash)
	if err == nil && existing.ID != excludeID {
		return NewConflict("Aadhaar number is already registered to another customer")
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return nil
}

func kycConflict(err error) error {
	if err == nil {
		return nil
	}
	switch msg := err.Error(); {
	case strings.Contains(msg, "uq_customers_tenant_pan"):
		return NewConflict("PAN is already registered to another customer")
	case strings.Contains(msg, "uq_customers_tenant_aadhaar"):
		return NewConflict("Aadhaar number is already registered to another customer")
	}
	return err
}

func aadhaarLast4(aadhaar string) string {
	if len(aadhaar) <= 4 {
		return aadhaar
	}
	return aadhaar[len(aadhaar)-4:]
}

func SaveCustomer(ctx context.Context, in CustomerCreateInput) (*commonModels.Customer, error) {
	in.Phone = strings.TrimSpace(in.Phone)
	normalizeKYC(&in)
	if err := customerValidate(in); err != nil {
		return nil, err
	}
	if err := checkCustomerBranch(ctx, in.BranchID); err != nil {
		return nil, err
	}
	if err := checkCustomerPhoneUnique(ctx, in.Phone, 0); err != nil {
		return nil, err
	}
	if err := checkPANUnique(ctx, in.PAN, 0); err != nil {
		return nil, err
	}
	var aadhaarHash string
	if in.Aadhaar != "" {
		aadhaarHash = config.AadhaarCipher.
			Fingerprint(in.Aadhaar)
	}
	if err := checkAadhaarUnique(ctx, aadhaarHash, 0); err != nil {
		return nil, err
	}
	maxSuffix, err := customerMaxCodeSuffix(ctx)
	if err != nil {
		return nil, err
	}
	code := fmt.Sprintf("CUST-%02d", maxSuffix+1)
	customerType := in.CustomerType
	if customerType == "" {
		customerType = "Borrower"
	}
	var encryptedAadhaar, last4 string
	if in.Aadhaar != "" {
		encryptedAadhaar, err = config.AadhaarCipher.
			Encrypt(in.Aadhaar)
		if err != nil {
			return nil, err
		}
		last4 = aadhaarLast4(in.Aadhaar)
	}
	rec := &commonModels.Customer{
		Code:              code,
		Name:              in.Name,
		Phone:             in.Phone,
		Email:             derefEmail(in.Email),
		DOB:               in.DOB,
		Address:           in.Address,
		BranchID:          in.BranchID,
		PhotoURL:          in.PhotoURL,
		IdentityProofURL:  in.IdentityProofURL,
		AddressProofURL:   in.AddressProofURL,
		KYCDocumentURL:    in.KYCDocumentURL,
		PAN:               in.PAN,
		AadhaarLast4:      last4,
		AadhaarEncrypted:  encryptedAadhaar,
		AadhaarHash:       aadhaarHash,
		NomineeName:       in.NomineeName,
		NomineeRelation:   in.NomineeRelation,
		NomineePhone:      in.NomineePhone,
		FatherName:        in.FatherName,
		District:          in.District,
		Taluk:             in.Taluk,
		Village:           in.Village,
		Place:             in.Place,
		PinCode:           in.PinCode,
		Age:               in.Age,
		CustomerType:      customerType,
		BankAccountName:   in.BankAccountName,
		BankAccountNumber: in.BankAccountNumber,
		BankIFSC:          in.BankIFSC,
		KYCStatus:         "Pending",
		PANStatus:         "Pending",
		AadhaarStatus:     "Pending",
	}
	// a customer queued on a PC keeps the id that PC gave them
	if entry, queued := config.SyncEntryFromContext(ctx); queued {
		rec.UUID = entry.ClientUUID
	}
	if err := insertCustomer(ctx, rec); err != nil {
		return nil, kycConflict(customerPhoneConflict(err))
	}
	return FindCustomerByID(ctx, rec.ID)
}

func listCustomers(ctx context.Context, f CustomerFilter) ([]commonModels.Customer, int64, error) {
	return findCustomers(ctx, f)
}

func getCustomer(ctx context.Context, id uint, branchID *uint) (*commonModels.Customer, error) {
	rec, err := FindCustomerByID(ctx, id)
	if err != nil {
		return nil, NewNotFound("customer not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return nil, NewNotFound("customer not found")
	}
	return rec, nil
}

func decryptAadhaar(ctx context.Context, id uint, branchID *uint) (string, error) {
	rec, err := FindCustomerByID(ctx, id)
	if err != nil {
		return "", NewNotFound("customer not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return "", NewNotFound("customer not found")
	}
	if rec.AadhaarEncrypted == "" {
		return "", NewBadRequest("customer has no Aadhaar number on file")
	}
	return config.AadhaarCipher.
		Decrypt(rec.AadhaarEncrypted)
}

func updateCustomer(ctx context.Context, id uint, in CustomerUpdateInput, branchID *uint) (*commonModels.Customer, error) {
	in.Phone = strings.TrimSpace(in.Phone)
	normalizeKYC(&in)
	if err := customerValidate(in); err != nil {
		return nil, err
	}
	if err := checkCustomerBranch(ctx, in.BranchID); err != nil {
		return nil, err
	}
	rec, err := FindCustomerByID(ctx, id)
	if err != nil {
		return nil, NewNotFound("customer not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return nil, NewNotFound("customer not found")
	}
	if in.Phone != rec.Phone {
		if err := checkCustomerPhoneUnique(ctx, in.Phone, rec.ID); err != nil {
			return nil, err
		}
	}
	if in.PAN != rec.PAN {
		if err := checkPANUnique(ctx, in.PAN, rec.ID); err != nil {
			return nil, err
		}
	}
	var newAadhaarHash string
	if in.Aadhaar != "" {
		newAadhaarHash = config.AadhaarCipher.
			Fingerprint(in.Aadhaar)
		if newAadhaarHash != rec.AadhaarHash {
			if err := checkAadhaarUnique(ctx, newAadhaarHash, rec.ID); err != nil {
				return nil, err
			}
		}
	}
	rec.Name = in.Name
	rec.Phone = in.Phone
	if in.Email != nil {
		rec.Email = derefEmail(in.Email)
	}
	rec.DOB = in.DOB
	rec.Address = in.Address
	rec.BranchID = in.BranchID
	rec.PhotoURL = in.PhotoURL
	rec.IdentityProofURL = in.IdentityProofURL
	rec.AddressProofURL = in.AddressProofURL
	rec.KYCDocumentURL = in.KYCDocumentURL
	rec.PAN = in.PAN
	rec.NomineeName = in.NomineeName
	rec.NomineeRelation = in.NomineeRelation
	rec.NomineePhone = in.NomineePhone
	rec.FatherName = in.FatherName
	rec.District = in.District
	rec.Taluk = in.Taluk
	rec.Village = in.Village
	rec.Place = in.Place
	rec.PinCode = in.PinCode
	if in.Age != nil {
		rec.Age = in.Age
	}
	if in.CustomerType != "" {
		rec.CustomerType = in.CustomerType
	}
	rec.BankAccountName = in.BankAccountName
	rec.BankAccountNumber = in.BankAccountNumber
	rec.BankIFSC = in.BankIFSC
	if in.Aadhaar != "" {
		encrypted, err := config.AadhaarCipher.
			Encrypt(in.Aadhaar)
		if err != nil {
			return nil, err
		}
		rec.AadhaarEncrypted = encrypted
		rec.AadhaarLast4 = aadhaarLast4(in.Aadhaar)
		rec.AadhaarHash = newAadhaarHash
	}
	if err := persistCustomer(ctx, rec); err != nil {
		return nil, kycConflict(customerPhoneConflict(err))
	}
	return FindCustomerByID(ctx, rec.ID)
}

func deleteCustomer(ctx context.Context, id uint, branchID *uint) error {
	rec, err := FindCustomerByID(ctx, id)
	if err != nil {
		return NewNotFound("customer not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return NewNotFound("customer not found")
	}
	return removeCustomer(ctx, id)
}

func deriveKYCStatus(panStatus, aadhaarStatus string) string {
	statuses := []string{panStatus, aadhaarStatus}
	for _, st := range statuses {
		if st == "Failed" {
			return "Failed"
		}
	}
	for _, st := range statuses {
		if st == "Name Mismatch" {
			return "Name Mismatch"
		}
	}
	for _, st := range statuses {
		if st != "Verified" {
			return "Pending"
		}
	}
	return "Verified"
}

func verifyPAN(ctx context.Context, id uint, branchID *uint) (*commonModels.Customer, *config.PANVerificationResult, error) {
	rec, err := FindCustomerByID(ctx, id)
	if err != nil {
		return nil, nil, NewNotFound("customer not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return nil, nil, NewNotFound("customer not found")
	}
	if rec.PAN == "" {
		return nil, nil, NewBadRequest("customer has no PAN number on file")
	}
	if config.PAN == nil || config.IsDemoRun(ctx) {
		return nil, nil, NewUnavailable("PAN verification is not configured")
	}
	if tenantID, ok := config.TenantFromContext(ctx); ok {
		if err := CheckAndRecordUsage(config.BaseDB,
			tenantID, "setu_pan"); err != nil {
			return nil, nil, err
		}
	}
	result, err := config.PAN.
		VerifyPAN(rec.PAN)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case result.Verification != "SUCCESS":
		rec.PANStatus = "Failed"
	case !config.PAN.
		IsSandbox() && !namesMatch(rec.Name, result.FullName):
		rec.PANStatus = "Name Mismatch"
	default:
		rec.PANStatus = "Verified"
	}
	// Overall KYC is derived, never auto-set from this single check.
	rec.KYCStatus = deriveKYCStatus(rec.PANStatus, rec.AadhaarStatus)
	if err := persistCustomer(ctx, rec); err != nil {
		return nil, nil, err
	}
	updated, err := FindCustomerByID(ctx, rec.ID)
	if err != nil {
		return nil, nil, err
	}
	return updated, result, nil
}

func startAadhaarVerify(ctx context.Context, id uint, branchID *uint, redirectURL string) (*config.DigilockerRequest, error) {
	rec, err := FindCustomerByID(ctx, id)
	if err != nil {
		return nil, NewNotFound("customer not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return nil, NewNotFound("customer not found")
	}
	if config.Digilocker == nil || config.IsDemoRun(ctx) {
		return nil, NewUnavailable("Aadhaar verification is not configured")
	}
	if rec.AadhaarLast4 == "" {
		return nil, NewBadRequest("add the Aadhaar number first")
	}
	if tenantID, ok := config.TenantFromContext(ctx); ok {
		if err := CheckAndRecordUsage(config.BaseDB,
			tenantID, "setu_aadhaar"); err != nil {
			return nil, err
		}
	}
	req, err := config.Digilocker.
		CreateRequest(redirectURL)
	if err != nil {
		return nil, err
	}
	rec.DigilockerRequestID = req.ID
	if err := persistCustomer(ctx, rec); err != nil {
		return nil, err
	}
	return req, nil
}

func checkAadhaarVerify(ctx context.Context, id uint, branchID *uint) (*commonModels.Customer, *config.DigilockerStatus, *config.AadhaarXML, []string, error) {
	rec, err := FindCustomerByID(ctx, id)
	if err != nil {
		return nil, nil, nil, nil, NewNotFound("customer not found")
	}
	if branchID != nil && rec.BranchID != *branchID {
		return nil, nil, nil, nil, NewNotFound("customer not found")
	}
	if config.Digilocker == nil || config.IsDemoRun(ctx) {
		return nil, nil, nil, nil, NewUnavailable("Aadhaar verification is not configured")
	}
	if rec.DigilockerRequestID == "" {
		return nil, nil, nil, nil, NewBadRequest("no Aadhaar verification has been started for this customer")
	}
	status, err := config.Digilocker.
		GetStatus(rec.DigilockerRequestID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if status.Status != "authenticated" {
		return rec, status, nil, nil, nil
	}
	aadhaar, err := config.Digilocker.
		GetAadhaar(rec.DigilockerRequestID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	reasons := aadhaarMismatches(rec, aadhaar)
	if len(reasons) > 0 {
		rec.AadhaarStatus = "Failed"
	} else {
		rec.AadhaarStatus = "Verified"
	}
	// Overall KYC is derived, never auto-set from this single check.
	rec.KYCStatus = deriveKYCStatus(rec.PANStatus, rec.AadhaarStatus)
	if len(reasons) == 0 && len(aadhaar.Aadhaar.MaskedNumber) >= 4 {
		rec.AadhaarLast4 = aadhaar.Aadhaar.MaskedNumber[len(aadhaar.Aadhaar.MaskedNumber)-4:]
	}
	rec.DigilockerRequestID = ""
	if err := persistCustomer(ctx, rec); err != nil {
		return nil, nil, nil, nil, err
	}
	updated, err := FindCustomerByID(ctx, rec.ID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return updated, status, aadhaar, reasons, nil
}

// CheckCustomerIdentity tells the Register Customer form, before anything is saved, which existing investors share
// the phone number, PAN or Aadhaar being typed — the same comparison CreateCustomer makes, so the form can offer to
// fill itself from that investor straight away instead of failing on Register. Nothing is written. The Aadhaar
// number travels in the body (never the URL) and is only hashed here.
func CheckCustomerIdentity(c echo.Context) error {
	var req struct {
		Phone   string `json:"phone"`
		PAN     string `json:"pan"`
		Aadhaar string `json:"aadhaar"`
	}
	if err := BindJSON(c, &req); err != nil {
		return FailErr(c, NewBadRequest("Invalid input"))
	}
	in := CustomerCreateInput{Phone: strings.TrimSpace(req.Phone), PAN: req.PAN, Aadhaar: req.Aadhaar}
	normalizeKYC(&in)
	aadhaarHash := ""
	if in.Aadhaar != "" {
		aadhaarHash = config.AadhaarCipher.Fingerprint(in.Aadhaar)
	}
	matches := []DuplicateIdentityMatch{}
	if err := checkBorrowerIdentity(auth.RequestContext(c), aadhaarHash, in, false); err != nil {
		var dup *DuplicateIdentityError
		if !errors.As(err, &dup) {
			return FailErr(c, err)
		}
		matches = dup.Matches
	}
	return Success(c, http.StatusOK, echo.Map{"matches": matches})
}

func CreateCustomer(c echo.Context) error {
	ctx := auth.RequestContext(c)
	var req customerRequest
	if err := BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "Invalid input"})
	}
	input, err := req.toInput()
	if err != nil {
		return FailErr(c, err)
	}
	branchID := auth.EnforceBranchOnWrite(c, input.BranchID)
	input.BranchID = branchID
	// A new borrower who is also an investor (same phone / PAN / Aadhaar) is held until the user confirms.
	if input.CustomerType != "Investor" && c.QueryParam("confirm_same_person") != "true" {
		var aadhaarHash string
		if in := strings.TrimSpace(input.Aadhaar); in != "" {
			aadhaarHash = config.AadhaarCipher.Fingerprint(in)
		}
		phoneIn := input
		phoneIn.Phone = strings.TrimSpace(phoneIn.Phone)
		normalizeKYC(&phoneIn)
		if err := checkBorrowerIdentity(ctx, aadhaarHash, phoneIn, false); err != nil {
			var dup *DuplicateIdentityError
			if errors.As(err, &dup) {
				return c.JSON(http.StatusConflict, echo.Map{"success": false, "error": dup.Error(), "code": "same_identity_different_name", "matches": dup.Matches})
			}
			return FailErr(c, err)
		}
	}
	rec, err := SaveCustomer(ctx, input)
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, CustomerToResponse(rec))
}

func ListCustomers(c echo.Context) error {
	ctx := auth.RequestContext(c)
	page, limit, offset := PageParams(c)
	f := CustomerFilter{
		Query:         c.QueryParam("search"),
		BranchID:      auth.GetBranchScope(c),
		BranchIDs:     parseUintCSV(c.QueryParam("branch_ids")),
		PANStatus:     c.QueryParam("pan_status"),
		AadhaarStatus: c.QueryParam("aadhaar_status"),
		CustomerType:  c.QueryParam("customer_type"),
	}
	if limit == 0 {
		// Never the whole customer book in one response: a business can hold
		// tens of thousands of customers. Pickers and tables page instead.
		f.Limit = unpagedCustomerCap
		rec, _, err := listCustomers(ctx, f)
		if err != nil {
			return FailErr(c, err)
		}
		return SuccessAll(c, ToResponseList(rec))
	}
	f.Limit, f.Offset = limit, offset
	rec, total, err := listCustomers(ctx, f)
	if err != nil {
		return FailErr(c, err)
	}
	out := ToResponseList(rec)
	if err := attachLoanCounts(ctx, out); err != nil {
		return FailErr(c, err)
	}
	return SuccessPage(c, page, limit, total, out)
}

const unpagedCustomerCap = 500

// attachLoanCounts sets each listed customer's number of loans (one grouped
// query for the page) for the Customers table's Loans column.
func attachLoanCounts(ctx context.Context, out []commonModels.CustomerResponse) error {
	if len(out) == 0 {
		return nil
	}
	ids := make([]uint, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	var rows []struct {
		CustomerID uint
		N          int64
	}
	if err := config.DB.
		WithContext(ctx).Table("loans").
		Select("customer_id, COUNT(*) AS n").
		Where("customer_id IN ? AND deleted_at IS NULL", ids).
		Group("customer_id").
		Scan(&rows).Error; err != nil {
		return err
	}
	counts := make(map[uint]int64, len(rows))
	for _, r := range rows {
		counts[r.CustomerID] = r.N
	}
	for i := range out {
		n := counts[out[i].ID]
		out[i].LoanCount = &n
	}
	return nil
}

func GetCustomerById(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	rec, err := getCustomer(ctx, id, auth.GetBranchScope(c))
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, CustomerToResponse(rec))
}

// GetCustomerByCode backs the console's /customer/CUST-04 links: the address bar shows the
// customer's code, and the page resolves it to the record (and its numeric id) here.
func GetCustomerByCode(c echo.Context) error {
	ctx := auth.RequestContext(c)
	rec, err := findCustomerByCode(ctx, c.Param("code"))
	if err != nil {
		return FailErr(c, NewNotFound("customer not found"))
	}
	if branchID := auth.GetBranchScope(c); branchID != nil && rec.BranchID != *branchID {
		return FailErr(c, NewNotFound("customer not found"))
	}
	return Success(c, http.StatusOK, CustomerToResponse(rec))
}

func GetCustomerAadhaar(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	aadhaar, err := decryptAadhaar(ctx, id, auth.GetBranchScope(c))
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, echo.Map{"aadhaar": aadhaar})
}

func UpdateCustomer(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	var req customerRequest
	if err := BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "Invalid input"})
	}
	input, err := req.toInput()
	if err != nil {
		return FailErr(c, err)
	}
	branchID := auth.EnforceBranchOnWrite(c, input.BranchID)
	input.BranchID = branchID
	rec, err := updateCustomer(ctx, id, input, auth.GetBranchScope(c))
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, CustomerToResponse(rec))
}

func VerifyPAN(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	rec, result, err := verifyPAN(ctx, id, auth.GetBranchScope(c))
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, echo.Map{
		"customer":     CustomerToResponse(rec),
		"message":      result.Message,
		"matched_name": result.FullName,
		"trace_id":     result.TraceID,
	})
}

func StartAadhaarVerify(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	var req startAadhaarVerifyRequest
	if err := BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "Invalid input"})
	}
	digReq, err := startAadhaarVerify(ctx, id, auth.GetBranchScope(c), req.RedirectURL)
	if err != nil {
		return FailErr(c, err)
	}
	return Success(c, http.StatusOK, echo.Map{
		"id":         digReq.ID,
		"url":        digReq.URL,
		"status":     digReq.Status,
		"valid_upto": digReq.ValidUpto,
	})
}

func CheckAadhaarVerify(c echo.Context) error {
	ctx := auth.RequestContext(c)
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	rec, status, aadhaar, reasons, err := checkAadhaarVerify(ctx, id, auth.GetBranchScope(c))
	if err != nil {
		return FailErr(c, err)
	}
	if aadhaar == nil {
		return Success(c, http.StatusOK, echo.Map{"status": status.Status})
	}
	return Success(c, http.StatusOK, echo.Map{
		"customer":        CustomerToResponse(rec),
		"status":          status.Status,
		"matched_name":    aadhaar.Aadhaar.Name,
		"dob":             aadhaar.Aadhaar.DateOfBirth,
		"failure_reasons": reasons,
	})
}

func HardDeleteCustomer(c echo.Context) error {
	id, err := IDParam(c, "id")
	if err != nil {
		return FailErr(c, err)
	}
	if err := hardDeleteCustomer(auth.RequestContext(c), id); err != nil {
		return FailErr(c, err)
	}
	return SuccessMessage(c, http.StatusOK, "Customer deleted permanently")
}

// derefEmail is the trimmed, lower-cased email the form sent ("" when none).
func derefEmail(e *string) string {
	if e == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(*e))
}
