# Setup Test Environment
# This creates the necessary payment record for testing

Write-Host "Setting up test environment..." -ForegroundColor Cyan

# Create a test payment record
$sql = @"
-- Get a test user (or create one)
INSERT INTO users (id, user_code, email, phone, password_hash, full_name, kyc_status, role, is_active, email_verified)
VALUES 
    ('a2d8f43c-6eae-4482-a802-fecaef6d3361', 'TST001', 'test@example.com', '+2348012345678', 
     '\$2a\$10\$placeholder', 'Test User', 'pending', 'investor', true, false)
ON CONFLICT (email) DO NOTHING;

-- Ensure wallet exists
INSERT INTO wallets (id, user_id, main_balance, locked_balance, created_at, updated_at)
VALUES 
    ('82e726ad-2c98-47f3-a6f5-cab625322852', 'a2d8f43c-6eae-4482-a802-fecaef6d3361', 10000000, 0, NOW(), NOW())
ON CONFLICT (user_id) DO NOTHING;

-- Create pending payment for TEST-LOAD-001
INSERT INTO payments (id, user_id, provider, reference, amount_kobo, currency, status, channel, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'a2d8f43c-6eae-4482-a802-fecaef6d3361', 'paystack', 'TEST-LOAD-001', 
     5000000, 'NGN', 'pending', 'deposit', NOW(), NOW())
ON CONFLICT (reference) DO NOTHING;
"@

# Execute SQL
$sql | podman exec -i propvest_postgres psql -U propvest -d propvest

Write-Host "[SUCCESS] Test user created" -ForegroundColor Green
Write-Host "[SUCCESS] Wallet initialized with 100,000 naira" -ForegroundColor Green
Write-Host "[SUCCESS] Pending payment created for TEST-LOAD-001" -ForegroundColor Green
Write-Host "`nYou can now run: go run test_concurrent.go" -ForegroundColor Cyan
