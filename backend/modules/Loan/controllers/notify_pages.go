package controllers

import (
	common "cloudhouse/backend/common/controllers"
	"context"
)

// The pages a customer opens from a message's secure link (common/notify): the loan statement.
func init() {
	common.NotifyPages["statement"] = func(ctx context.Context, loanID uint) (string, string, error) {
		body, _, _, err := loanStatement(ctx, loanID, nil, "html")
		if err != nil {
			return "", "", err
		}
		return "Loan statement", common.HTMLFragment(string(body)), nil
	}
}
