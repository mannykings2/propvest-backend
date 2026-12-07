package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// OffplanProject is a off-plan development (property still under construction)
// that investors can subscribe to with an instalment plan.
//
// The JSONB columns (finish_types, renders, features) store the exact shapes the
// frontend already renders from its static constants — no lossy flattening, no
// frontend shape changes.
//
// Instalment plans are NOT stored here: they live in offplan_plans (see
// OffplanPlan), which is both the schedule's input and the source of the
// `plans` array the API returns.
//
// Money is stored in kobo like everything else. The frontend's static data
// carried Naira integers; the seed migration multiplies by 100.
type OffplanProject struct {
	ID   uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Name string    `gorm:"size:255;not null" json:"name"`

	// Location is the human-readable location string the UI shows as "loc".
	Location string `gorm:"size:255;not null" json:"location"`

	// PropertyType is the unit type shown as "type" (e.g. "4-Bed Detached").
	PropertyType string `gorm:"size:100;not null" json:"property_type"`

	// PriceKobo is the BASE price (carcass finish) in kobo. The actual price
	// depends on the chosen finish type, which carries its own price.
	PriceKobo int64 `gorm:"not null" json:"price_kobo"`

	// Stage: Foundation | Superstructure | Roofing | Finishing
	Stage string `gorm:"size:50;not null" json:"stage"`

	// Completion is a human-readable quarter string, e.g. "Q4 2027".
	Completion string `gorm:"size:50;not null" json:"completion"`

	Developer string `gorm:"size:255;not null" json:"developer"`

	// DownPct is the required down-payment percentage (e.g. 20 for 20%).
	DownPct int `gorm:"not null" json:"down_pct"`

	// Img is the emoji thumbnail the UI renders.
	Img string `gorm:"size:10;not null;default:'🏡'" json:"img"`

	// JSONB blobs copied verbatim from the frontend constants.
	Features    datatypes.JSON `gorm:"type:jsonb;not null;default:'[]'" json:"features"`
	Renders     datatypes.JSON `gorm:"type:jsonb;not null;default:'[]'" json:"renders"`
	FinishTypes datatypes.JSON `gorm:"type:jsonb;not null;default:'[]'" json:"finish_types"`

	Status    string         `gorm:"size:20;not null;default:'active'" json:"status"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName maps to offplan_projects.
func (OffplanProject) TableName() string {
	return "offplan_projects"
}

// OffplanSubscription is a user's instalment-purchase commitment on an
// off-plan project. Created by POST /offplan/projects/:id/subscribe.
//
// The wallet debit (down payment + 2% fee) and this row are written in one
// database transaction, mirroring the investment module's financial safety
// rules.
type OffplanSubscription struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;index" json:"user_id"`
	ProjectID uuid.UUID `gorm:"type:uuid;not null;index" json:"project_id"`

	// PlanID is an offplan_plans.plan_id of this project (e.g. "12m");
	// FinishTypeID is an entry in the project's finish_types JSONB (e.g. "full").
	PlanID          string `gorm:"size:20;not null" json:"plan_id"`
	FinishTypeID    string `gorm:"size:20;not null" json:"finish_type_id"`
	PriceKobo       int64  `gorm:"not null" json:"price_kobo"`
	DownPaymentKobo int64  `gorm:"not null" json:"down_payment_kobo"`
	FeeKobo         int64  `gorm:"not null;default:0" json:"fee_kobo"`

	// Reference ties this subscription to its wallet_transactions ledger row.
	Reference string `gorm:"size:60;uniqueIndex;not null" json:"reference"`

	// Status: pending | active | completed | cancelled
	Status string `gorm:"size:20;not null;default:'active'" json:"status"`

	// TermsVersion identifies the disclosure that was on screen when the
	// customer confirmed; TermsSnapshot is that disclosure frozen as JSON, so
	// a later fee-rule edit cannot change a signed contract.
	TermsVersion  int            `gorm:"not null;default:1" json:"terms_version"`
	TermsSnapshot datatypes.JSON `gorm:"type:jsonb" json:"terms_snapshot,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Subscription status values.
const (
	OffplanSubPending   = "pending"
	OffplanSubActive    = "active"
	OffplanSubCompleted = "completed"
	OffplanSubCancelled = "cancelled"
)

// TableName maps to offplan_subscriptions.
func (OffplanSubscription) TableName() string {
	return "offplan_subscriptions"
}

// OffplanPlan is one instalment plan of a project: the single home for plan
// data. The schedule generator reads months from it, and the API renders the
// project's `plans` array from it — there is no second copy to fall out of sync.
//
// The down payment is not here: it is the project's requirement
// (OffplanProject.DownPct), which is what the customer is shown and what the
// subscription fee is a percentage of.
//
// RatePct is the rate the old nested `plans` JSONB carried. Nothing in the
// product charges or displays it: interest was removed from the price screen,
// so the only reader left is 000038's rollback, which rebuilds that JSONB from
// this column.
type OffplanPlan struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ProjectID uuid.UUID `gorm:"type:uuid;not null" json:"project_id"`
	PlanID    string    `gorm:"size:20;not null" json:"plan_id"`
	Label     string    `gorm:"size:60;not null" json:"label"`
	Months    int       `gorm:"not null" json:"months"`

	// GraceDays is how long after due_date a late fee may be avoided. It is 0
	// until the collection path (P2/P3) is live and the fee is activated.
	GraceDays int     `gorm:"not null;default:0" json:"grace_days"`
	RatePct   float64 `gorm:"type:numeric(6,2);not null;default:0" json:"rate_pct"`
	IsActive  bool    `gorm:"not null;default:true" json:"is_active"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName maps to offplan_plans.
func (OffplanPlan) TableName() string {
	return "offplan_plans"
}

// OffplanInstalment is one due date of a subscription's payment schedule.
//
// P1 generates and displays these rows; nothing is collected yet, so
// AmountPaidKobo stays 0 until P2 adds the payment endpoint. The UNIQUE
// (subscription_id, seq) constraint is the idempotency guarantee the scheduler
// uses, not an application-level check.
type OffplanInstalment struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	SubscriptionID uuid.UUID `gorm:"type:uuid;not null" json:"subscription_id"`
	Seq            int       `gorm:"not null" json:"seq"`

	// DueDate is a plain DATE (no time, no zone) — a due date is a calendar day,
	// and storing it as timestamptz invites off-by-one-day errors per timezone.
	DueDate        time.Time `gorm:"type:date;not null" json:"due_date"`
	AmountDueKobo  int64     `gorm:"not null" json:"amount_due_kobo"`
	AmountPaidKobo int64     `gorm:"not null;default:0" json:"amount_paid_kobo"`
	LateFeeKobo    int64     `gorm:"not null;default:0" json:"late_fee_kobo"`

	// Status: pending | paid | partial | waived | cancelled
	Status      string     `gorm:"size:20;not null;default:'pending'" json:"status"`
	PaidAt      *time.Time `json:"paid_at,omitempty"`
	WalletTxnID *uuid.UUID `gorm:"type:uuid" json:"wallet_txn_id,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName maps to offplan_instalments.
func (OffplanInstalment) TableName() string {
	return "offplan_instalments"
}

// Instalment status values.
const (
	OffplanInstalmentPending   = "pending"
	OffplanInstalmentPaid      = "paid"
	OffplanInstalmentPartial   = "partial"
	OffplanInstalmentWaived    = "waived"
	OffplanInstalmentCancelled = "cancelled"
)
