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

// dbFor joins the request context to either the caller's transaction or the base
// connection.
func (r *developerRepository) dbFor(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx.WithContext(ctx)
	}
	return r.WithContext(ctx)
}
