package repositories

import (
	"context"

	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/models"
	"gorm.io/gorm"
)

// OffplanSubscriptionRow is a subscription together with the project name the
// list view shows. The name lives on offplan_projects, and joining it in keeps
// rendering a list of subscriptions to a single query.
type OffplanSubscriptionRow struct {
	models.OffplanSubscription
	ProjectName string `gorm:"column:project_name"`
}

// OffplanRepository is the data-access contract for off-plan projects and
// subscriptions.
type OffplanRepository interface {
	// ListProjects returns active, non-deleted projects (public read).
	ListProjects(ctx context.Context) ([]models.OffplanProject, error)
	FindByID(ctx context.Context, id uuid.UUID) (*models.OffplanProject, error)

	// CreateSubscription inserts a subscription row, participating in the
	// caller's transaction when tx is non-nil (so the wallet debit is atomic).
	CreateSubscription(ctx context.Context, s *models.OffplanSubscription, tx *gorm.DB) error

	// FindPlan resolves one instalment plan of a project (the schedule
	// generator's source of months/grace_days). Only active plans are returned.
	FindPlan(ctx context.Context, projectID uuid.UUID, planID string) (*models.OffplanPlan, error)

	// ListPlansByProject returns a project's active plans in month order, for
	// rendering the `plans` array of one project.
	ListPlansByProject(ctx context.Context, projectID uuid.UUID) ([]models.OffplanPlan, error)

	// ListActivePlans returns every active plan grouped by project, so the
	// project list renders in one query instead of one per project.
	ListActivePlans(ctx context.Context) (map[uuid.UUID][]models.OffplanPlan, error)

	// CreateInstalments inserts the whole schedule in one statement, in the
	// caller's transaction (nil = default connection).
	CreateInstalments(ctx context.Context, rows []models.OffplanInstalment, tx *gorm.DB) error

	// ListInstalmentsBySubscription returns one subscription's schedule in seq
	// order.
	ListInstalmentsBySubscription(ctx context.Context, subscriptionID uuid.UUID) ([]models.OffplanInstalment, error)

	// ListInstalmentsByUser returns every subscription's schedule for a user,
	// grouped by subscription id, in seq order — one query for the list view.
	ListInstalmentsByUser(ctx context.Context, userID uuid.UUID) (map[uuid.UUID][]models.OffplanInstalment, error)

	// ListSubscriptions returns a user's subscriptions (newest first), each
	// carrying its project's name.
	ListSubscriptions(ctx context.Context, userID uuid.UUID) ([]OffplanSubscriptionRow, error)
}

type offplanRepository struct {
	*BaseRepository
}

// NewOffplanRepository constructs the repository.
func NewOffplanRepository(db *gorm.DB) OffplanRepository {
	return &offplanRepository{BaseRepository: NewBaseRepository(db)}
}

func (r *offplanRepository) ListProjects(ctx context.Context) ([]models.OffplanProject, error) {
	var projects []models.OffplanProject
	if err := r.WithContext(ctx).
		Where("status = ?", "active").
		Order("created_at ASC").
		Find(&projects).Error; err != nil {
		return nil, err
	}
	return projects, nil
}

func (r *offplanRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.OffplanProject, error) {
	var p models.OffplanProject
	if err := r.WithContext(ctx).Where("id = ?", id).First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *offplanRepository) CreateSubscription(ctx context.Context, s *models.OffplanSubscription, tx *gorm.DB) error {
	db := r.WithContext(ctx)
	if tx != nil {
		db = tx.WithContext(ctx)
	}
	return db.Create(s).Error
}

func (r *offplanRepository) ListSubscriptions(ctx context.Context, userID uuid.UUID) ([]OffplanSubscriptionRow, error) {
	var subs []OffplanSubscriptionRow
	// The project name is joined in rather than preloaded: the list view shows
	// it on every row, and left-joining keeps a subscription visible even if its
	// project row is gone (the name is then empty, never the whole row).
	if err := r.WithContext(ctx).
		Select("offplan_subscriptions.*, offplan_projects.name AS project_name").
		Joins("LEFT JOIN offplan_projects ON offplan_projects.id = offplan_subscriptions.project_id").
		Where("offplan_subscriptions.user_id = ?", userID).
		Order("offplan_subscriptions.created_at DESC").
		Find(&subs).Error; err != nil {
		return nil, err
	}
	return subs, nil
}

func (r *offplanRepository) FindPlan(ctx context.Context, projectID uuid.UUID, planID string) (*models.OffplanPlan, error) {
	var p models.OffplanPlan
	if err := r.WithContext(ctx).
		Where("project_id = ? AND plan_id = ? AND is_active", projectID, planID).
		First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *offplanRepository) ListPlansByProject(ctx context.Context, projectID uuid.UUID) ([]models.OffplanPlan, error) {
	var plans []models.OffplanPlan
	if err := r.WithContext(ctx).
		Where("project_id = ? AND is_active", projectID).
		Order("months ASC").
		Find(&plans).Error; err != nil {
		return nil, err
	}
	return plans, nil
}

func (r *offplanRepository) ListActivePlans(ctx context.Context) (map[uuid.UUID][]models.OffplanPlan, error) {
	var plans []models.OffplanPlan
	if err := r.WithContext(ctx).
		Where("is_active").
		Order("project_id, months ASC").
		Find(&plans).Error; err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]models.OffplanPlan, len(plans))
	for _, p := range plans {
		out[p.ProjectID] = append(out[p.ProjectID], p)
	}
	return out, nil
}

func (r *offplanRepository) CreateInstalments(ctx context.Context, rows []models.OffplanInstalment, tx *gorm.DB) error {
	if len(rows) == 0 {
		return nil
	}
	db := r.WithContext(ctx)
	if tx != nil {
		db = tx.WithContext(ctx)
	}
	return db.Create(&rows).Error
}

func (r *offplanRepository) ListInstalmentsBySubscription(ctx context.Context, subscriptionID uuid.UUID) ([]models.OffplanInstalment, error) {
	var rows []models.OffplanInstalment
	if err := r.WithContext(ctx).
		Where("subscription_id = ?", subscriptionID).
		Order("seq ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *offplanRepository) ListInstalmentsByUser(ctx context.Context, userID uuid.UUID) (map[uuid.UUID][]models.OffplanInstalment, error) {
	var rows []models.OffplanInstalment
	if err := r.WithContext(ctx).
		Joins("JOIN offplan_subscriptions s ON s.id = offplan_instalments.subscription_id").
		Where("s.user_id = ?", userID).
		Order("offplan_instalments.subscription_id, offplan_instalments.seq ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]models.OffplanInstalment, len(rows))
	for _, row := range rows {
		out[row.SubscriptionID] = append(out[row.SubscriptionID], row)
	}
	return out, nil
}
