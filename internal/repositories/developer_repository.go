package repositories

import (
	"context"

	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/models"
	"gorm.io/gorm"
)

// DeveloperRepository is the data access for developer organisations.
//
// There is deliberately no "list all developers" here yet: the admin
// verification queue is Phase 3, and adding the query before the queue exists
// would only invite a handler to read more than its caller needs.
type DeveloperRepository interface {
	// Create inserts a new developer organisation.
	Create(ctx context.Context, developer *models.Developer, tx *gorm.DB) error

	// FindByID retrieves a developer by primary key.
	FindByID(ctx context.Context, id uuid.UUID) (*models.Developer, error)

	// FindByUserID retrieves the organisation owned by an account. This is the
	// lookup the developer portal uses to turn a signed-in user into an owner;
	// `uq_developers_user` guarantees at most one row, so there is no ambiguity
	// to resolve.
	FindByUserID(ctx context.Context, userID uuid.UUID) (*models.Developer, error)

	// Update saves changes to an existing organisation.
	Update(ctx context.Context, developer *models.Developer, tx *gorm.DB) error

	// List is the admin verification queue: organisations filtered by
	// verification status and searchable by name or contact email.
	List(ctx context.Context, filter DeveloperFilter) ([]*models.Developer, int64, error)
}

// DeveloperFilter filters the developer list.
type DeveloperFilter struct {
	Status   string // pending, verified, suspended, rejected; empty = all
	Search   string // organisation name or contact email
	Page     int
	PageSize int
}

// developerRepository is the concrete implementation of DeveloperRepository.
type developerRepository struct {
	*BaseRepository
}

// NewDeveloperRepository creates a new developer repository instance.
func NewDeveloperRepository(db *gorm.DB) DeveloperRepository {
	return &developerRepository{
		BaseRepository: NewBaseRepository(db),
	}
}

// Create inserts a new developer organisation.
func (r *developerRepository) Create(ctx context.Context, developer *models.Developer, tx *gorm.DB) error {
	return r.dbFor(ctx, tx).Create(developer).Error
}

// FindByID retrieves a developer by primary key.
func (r *developerRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.Developer, error) {
	var developer models.Developer
	if err := r.WithContext(ctx).First(&developer, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &developer, nil
}

// FindByUserID retrieves the organisation owned by an account.
func (r *developerRepository) FindByUserID(ctx context.Context, userID uuid.UUID) (*models.Developer, error) {
	var developer models.Developer
	if err := r.WithContext(ctx).First(&developer, "user_id = ?", userID).Error; err != nil {
		return nil, err
	}
	return &developer, nil
}

// Update saves changes to an existing organisation.
func (r *developerRepository) Update(ctx context.Context, developer *models.Developer, tx *gorm.DB) error {
	return r.dbFor(ctx, tx).Save(developer).Error
}

// List is the admin verification queue.
func (r *developerRepository) List(ctx context.Context, filter DeveloperFilter) ([]*models.Developer, int64, error) {
	query := r.WithContext(ctx).Model(&models.Developer{})

	if filter.Status != "" {
		query = query.Where("verification_status = ?", filter.Status)
	}
	if filter.Search != "" {
		pattern := "%" + filter.Search + "%"
		query = query.Where("organization_name ILIKE ? OR contact_email ILIKE ?", pattern, pattern)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page, pageSize := filter.Page, filter.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	var developers []*models.Developer
	err := query.
		Order("created_at DESC").
		Limit(pageSize).
		Offset((page - 1) * pageSize).
		Find(&developers).Error
	if err != nil {
		return nil, 0, err
	}
	return developers, total, nil
}

// dbFor joins the request context to either the caller's transaction or the base
// connection.
func (r *developerRepository) dbFor(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx.WithContext(ctx)
	}
	return r.WithContext(ctx)
}
