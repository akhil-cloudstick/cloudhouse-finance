package scheduler

import (
	"context"
	"log"

	"github.com/robfig/cron/v3"

	common "cloudhouse/backend/common/controllers"
	billing "cloudhouse/backend/modules/Billing/controllers"
	dashboard "cloudhouse/backend/modules/Dashboard/controllers"
	investment "cloudhouse/backend/modules/Investment/controllers"
	loan "cloudhouse/backend/modules/Loan/controllers"
	personalLoan "cloudhouse/backend/modules/PersonalLoan/controllers"
	superAdmin "cloudhouse/backend/modules/SuperAdmin/controllers"
)

func StartCronJobs() {
	NotificationCronJobs()
	LoanCronJobs()
	PersonalLoanCronJobs()
	InvestmentCronJobs()
	BillingCronJobs()
	DashboardCronJobs()
	PlanSyncCronJobs()
	log.Println("Background jobs scheduled")
}

func NotificationCronJobs() {
	c := cron.New()
	c.AddFunc("@every 10m", func() {
		common.ForEachActive(context.Background(), "notification resend", func(ctx context.Context) error {
			common.ResendPending(ctx)
			return nil
		})
	})
	c.Start()
}

func LoanCronJobs() {
	c := cron.New()
	c.AddFunc("@every 1h", func() {
		common.ForEachActive(context.Background(), "due/overdue sweep", func(ctx context.Context) error {
			loan.CheckDueAndOverdueLoans(ctx)
			return nil
		})
	})
	c.Start()
}

func PersonalLoanCronJobs() {
	c := cron.New()
	c.AddFunc("@every 1h", func() {
		common.ForEachActive(context.Background(), "personal loan penal interest sweep", personalLoan.SweepPenalInterest)
	})
	c.Start()
}

func InvestmentCronJobs() {
	c := cron.New()
	c.AddFunc("@every 1h", func() {
		common.ForEachActive(context.Background(), "investment maturity sweep", investment.SweepMaturities)
	})
	c.Start()
}

func BillingCronJobs() {
	c := cron.New()
	c.AddFunc("@every 6h", func() {
		billing.NotifyExpiringSubscriptions(context.Background())
	})
	c.Start()
}

// PlanSyncCronJobs retries plan changes not yet delivered to the CloudHouse ERP (plan_sync_outbox), every minute.
// A slow ERP never stacks runs: a tick is skipped while the previous one is still delivering.
func PlanSyncCronJobs() {
	c := cron.New(cron.WithChain(cron.SkipIfStillRunning(cron.DiscardLogger)))
	c.AddFunc("@every 1m", func() {
		superAdmin.RunPlanSyncOutbox(context.Background())
	})
	c.Start()
}

func DashboardCronJobs() {
	capture := func() {
		common.ForEachActive(context.Background(), "dashboard snapshot", dashboard.CaptureDailySnapshot)
	}
	go capture()
	c := cron.New()
	c.AddFunc("@every 1h", capture)
	c.Start()
}
