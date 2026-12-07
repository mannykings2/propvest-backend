package services

import (
	"context"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/mannykings2/propvest-backend/internal/config"
)

// The admin health panel reads GET /admin/health/system and used to answer 503
// whenever RABBITMQ_URL was unset, because an unconfigured broker was reported
// as "unhealthy". An unset RABBITMQ_URL is a supported deployment — the outbox
// dispatcher delivers events — so these tests pin the corrected contract:
//
//	unset broker        → component "degraded", overall "degraded" (never "unhealthy")
//	configured broker   → component "healthy"
//
// They are the guard against someone "fixing" the check back to a hard failure
// and silently taking the whole panel down again for a supported config.

func newHealthService(t *testing.T, rabbitMQURL string) AdminHealthService {
	t.Helper()

	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}

	return NewAdminHealthService(db, &config.Config{RabbitMQURL: rabbitMQURL})
}

func TestUnsetRabbitMQReportsDegradedNotUnhealthy(t *testing.T) {
	service := newHealthService(t, "")

	health, err := service.CheckSystemHealth(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("system health: %v", err)
	}

	rabbit, ok := health.Components["rabbitmq"]
	if !ok {
		t.Fatal("health components must include rabbitmq — the admin panel renders it by name")
	}
	if rabbit.Status == "unhealthy" {
		t.Fatalf("an unset RABBITMQ_URL must not be unhealthy: the queue layer is disabled by design, "+
			"so the panel would 503 on a supported deployment (message: %q)", rabbit.Message)
	}
	if rabbit.Status != "degraded" {
		t.Fatalf("rabbitmq status = %q, want degraded for an unset RABBITMQ_URL", rabbit.Status)
	}
	if rabbit.Message == "" {
		t.Fatal("a degraded rabbitmq check must explain itself; the panel shows this message")
	}
	if health.Status == "unhealthy" {
		t.Fatalf("overall status = %q: an unset broker alone must not fail the system health endpoint", health.Status)
	}
}

func TestConfiguredRabbitMQReportsHealthy(t *testing.T) {
	service := newHealthService(t, "amqp://propvest:password@127.0.0.1:5672/")

	health, err := service.CheckSystemHealth(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("system health: %v", err)
	}

	if got := health.Components["rabbitmq"].Status; got != "healthy" {
		t.Fatalf("rabbitmq status = %q, want healthy when RABBITMQ_URL is set", got)
	}
}
