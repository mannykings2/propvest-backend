-- =====================================================
-- Duplicate Payments Seed Data for DataGrip Import
-- Task A1: Payment Idempotency Race Condition Demo
-- =====================================================
-- This creates 23 duplicate payment records with timing 
-- that demonstrates the race condition (0.2-0.5 seconds apart)
-- =====================================================

-- First, let's ensure we have a test user with a wallet
INSERT INTO users (id, email, first_name, last_name, phone, created_at, updated_at)
VALUES 
    ('usr_test_race_001', 'duplicate.user@test.com', 'Test', 'User', '+2348012345678', NOW(), NOW())
ON CONFLICT (id) DO NOTHING;

INSERT INTO wallets (id, user_id, main_balance, locked_balance, created_at, updated_at)
VALUES 
    ('wlt_test_race_001', 'usr_test_race_001', 15000000, 0, NOW(), NOW())
ON CONFLICT (id) DO UPDATE SET main_balance = EXCLUDED.main_balance;

-- =====================================================
-- INSERT 23 DUPLICATE PAYMENT PAIRS
-- Each pair has the same reference but created 0.2-0.5s apart
-- This simulates concurrent webhook retries that both succeeded
-- =====================================================

-- Duplicate Pair 1: DEP-A7F3D92 (0.3 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-A7F3D92', 500000, 'credit', 'completed', 'Paystack deposit', '2024-01-15 10:23:45.123456', '2024-01-15 10:23:45.123456'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-A7F3D92', 500000, 'credit', 'completed', 'Paystack deposit', '2024-01-15 10:23:45.423789', '2024-01-15 10:23:45.423789');

-- Duplicate Pair 2: DEP-B92E541 (0.2 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-B92E541', 1000000, 'credit', 'completed', 'Paystack deposit', '2024-01-16 14:12:33.567890', '2024-01-16 14:12:33.567890'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-B92E541', 1000000, 'credit', 'completed', 'Paystack deposit', '2024-01-16 14:12:33.767234', '2024-01-16 14:12:33.767234');

-- Duplicate Pair 3: DEP-C41D783 (0.5 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-C41D783', 750000, 'credit', 'completed', 'Paystack deposit', '2024-01-17 09:45:12.234567', '2024-01-17 09:45:12.234567'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-C41D783', 750000, 'credit', 'completed', 'Paystack deposit', '2024-01-17 09:45:12.734891', '2024-01-17 09:45:12.734891');

-- Duplicate Pair 4: DEP-F156A23 (0.4 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-F156A23', 2000000, 'credit', 'completed', 'Paystack deposit', '2024-01-18 16:30:28.123456', '2024-01-18 16:30:28.123456'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-F156A23', 2000000, 'credit', 'completed', 'Paystack deposit', '2024-01-18 16:30:28.523789', '2024-01-18 16:30:28.523789');

-- Duplicate Pair 5: DEP-D829C45 (0.3 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-D829C45', 1500000, 'credit', 'completed', 'Paystack deposit', '2024-01-19 11:15:42.345678', '2024-01-19 11:15:42.345678'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-D829C45', 1500000, 'credit', 'completed', 'Paystack deposit', '2024-01-19 11:15:42.645012', '2024-01-19 11:15:42.645012');

-- Duplicate Pair 6: DEP-E234F67 (0.2 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-E234F67', 300000, 'credit', 'completed', 'Paystack deposit', '2024-01-20 08:22:15.678901', '2024-01-20 08:22:15.678901'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-E234F67', 300000, 'credit', 'completed', 'Paystack deposit', '2024-01-20 08:22:15.878234', '2024-01-20 08:22:15.878234');

-- Duplicate Pair 7: DEP-G789H12 (0.4 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-G789H12', 850000, 'credit', 'completed', 'Paystack deposit', '2024-01-21 13:47:33.456789', '2024-01-21 13:47:33.456789'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-G789H12', 850000, 'credit', 'completed', 'Paystack deposit', '2024-01-21 13:47:33.856123', '2024-01-21 13:47:33.856123');

-- Duplicate Pair 8: DEP-J345K89 (0.3 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-J345K89', 1200000, 'credit', 'completed', 'Paystack deposit', '2024-01-22 15:33:21.234567', '2024-01-22 15:33:21.234567'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-J345K89', 1200000, 'credit', 'completed', 'Paystack deposit', '2024-01-22 15:33:21.534890', '2024-01-22 15:33:21.534890');

-- Duplicate Pair 9: DEP-L678M34 (0.5 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-L678M34', 600000, 'credit', 'completed', 'Paystack deposit', '2024-01-23 10:18:45.567890', '2024-01-23 10:18:45.567890'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-L678M34', 600000, 'credit', 'completed', 'Paystack deposit', '2024-01-23 10:18:46.067234', '2024-01-23 10:18:46.067234');

-- Duplicate Pair 10: DEP-N901P56 (0.2 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-N901P56', 950000, 'credit', 'completed', 'Paystack deposit', '2024-01-24 12:55:17.890123', '2024-01-24 12:55:17.890123'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-N901P56', 950000, 'credit', 'completed', 'Paystack deposit', '2024-01-24 12:55:18.090456', '2024-01-24 12:55:18.090456');

-- Duplicate Pair 11: DEP-Q234R78 (0.4 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-Q234R78', 1750000, 'credit', 'completed', 'Paystack deposit', '2024-01-25 09:12:44.123456', '2024-01-25 09:12:44.123456'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-Q234R78', 1750000, 'credit', 'completed', 'Paystack deposit', '2024-01-25 09:12:44.523789', '2024-01-25 09:12:44.523789');

-- Duplicate Pair 12: DEP-S567T90 (0.3 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-S567T90', 450000, 'credit', 'completed', 'Paystack deposit', '2024-01-26 14:28:33.345678', '2024-01-26 14:28:33.345678'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-S567T90', 450000, 'credit', 'completed', 'Paystack deposit', '2024-01-26 14:28:33.645012', '2024-01-26 14:28:33.645012');

-- Duplicate Pair 13: DEP-U890V12 (0.5 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-U890V12', 1100000, 'credit', 'completed', 'Paystack deposit', '2024-01-27 11:42:28.678901', '2024-01-27 11:42:28.678901'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-U890V12', 1100000, 'credit', 'completed', 'Paystack deposit', '2024-01-27 11:42:29.178234', '2024-01-27 11:42:29.178234');

-- Duplicate Pair 14: DEP-W123X45 (0.2 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-W123X45', 800000, 'credit', 'completed', 'Paystack deposit', '2024-01-28 16:05:52.456789', '2024-01-28 16:05:52.456789'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-W123X45', 800000, 'credit', 'completed', 'Paystack deposit', '2024-01-28 16:05:52.656123', '2024-01-28 16:05:52.656123');

-- Duplicate Pair 15: DEP-Y456Z78 (0.4 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-Y456Z78', 1300000, 'credit', 'completed', 'Paystack deposit', '2024-01-29 10:37:15.234567', '2024-01-29 10:37:15.234567'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-Y456Z78', 1300000, 'credit', 'completed', 'Paystack deposit', '2024-01-29 10:37:15.634890', '2024-01-29 10:37:15.634890');

-- Duplicate Pair 16: DEP-A789B01 (0.3 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-A789B01', 550000, 'credit', 'completed', 'Paystack deposit', '2024-01-30 13:21:38.567890', '2024-01-30 13:21:38.567890'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-A789B01', 550000, 'credit', 'completed', 'Paystack deposit', '2024-01-30 13:21:38.867234', '2024-01-30 13:21:38.867234');

-- Duplicate Pair 17: DEP-C012D34 (0.5 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-C012D34', 920000, 'credit', 'completed', 'Paystack deposit', '2024-01-31 08:44:27.890123', '2024-01-31 08:44:27.890123'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-C012D34', 920000, 'credit', 'completed', 'Paystack deposit', '2024-01-31 08:44:28.390456', '2024-01-31 08:44:28.390456');

-- Duplicate Pair 18: DEP-E345F67 (0.2 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-E345F67', 1450000, 'credit', 'completed', 'Paystack deposit', '2024-02-01 15:17:54.123456', '2024-02-01 15:17:54.123456'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-E345F67', 1450000, 'credit', 'completed', 'Paystack deposit', '2024-02-01 15:17:54.323789', '2024-02-01 15:17:54.323789');

-- Duplicate Pair 19: DEP-G678H90 (0.4 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-G678H90', 670000, 'credit', 'completed', 'Paystack deposit', '2024-02-02 11:33:19.345678', '2024-02-02 11:33:19.345678'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-G678H90', 670000, 'credit', 'completed', 'Paystack deposit', '2024-02-02 11:33:19.745012', '2024-02-02 11:33:19.745012');

-- Duplicate Pair 20: DEP-J901K23 (0.3 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-J901K23', 1850000, 'credit', 'completed', 'Paystack deposit', '2024-02-03 09:58:42.678901', '2024-02-03 09:58:42.678901'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-J901K23', 1850000, 'credit', 'completed', 'Paystack deposit', '2024-02-03 09:58:42.978234', '2024-02-03 09:58:42.978234');

-- Duplicate Pair 21: DEP-L234M56 (0.5 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-L234M56', 720000, 'credit', 'completed', 'Paystack deposit', '2024-02-04 14:11:36.456789', '2024-02-04 14:11:36.456789'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-L234M56', 720000, 'credit', 'completed', 'Paystack deposit', '2024-02-04 14:11:36.956123', '2024-02-04 14:11:36.956123');

-- Duplicate Pair 22: DEP-N567P89 (0.2 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-N567P89', 1620000, 'credit', 'completed', 'Paystack deposit', '2024-02-05 12:49:28.234567', '2024-02-05 12:49:28.234567'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-N567P89', 1620000, 'credit', 'completed', 'Paystack deposit', '2024-02-05 12:49:28.434890', '2024-02-05 12:49:28.434890');

-- Duplicate Pair 23: DEP-Q890R12 (0.4 seconds apart)
INSERT INTO wallet_transactions (id, user_id, reference, amount, type, status, description, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-Q890R12', 890000, 'credit', 'completed', 'Paystack deposit', '2024-02-06 16:24:51.567890', '2024-02-06 16:24:51.567890'),
    (gen_random_uuid(), 'usr_test_race_001', 'DEP-Q890R12', 890000, 'credit', 'completed', 'Paystack deposit', '2024-02-06 16:24:51.967234', '2024-02-06 16:24:51.967234');

-- =====================================================
-- VERIFICATION QUERIES
-- =====================================================
-- After import, run these to verify the data:

-- 1. Count total duplicates (should be 23)
-- SELECT COUNT(*) FROM (
--     SELECT reference 
--     FROM wallet_transactions 
--     WHERE reference LIKE 'DEP-%' 
--     GROUP BY reference 
--     HAVING COUNT(*) > 1
-- ) AS duplicates;

-- 2. View all duplicates with timing
-- SELECT 
--     reference, 
--     COUNT(*) as occurrence_count,
--     MAX(created_at) - MIN(created_at) as time_gap,
--     MIN(created_at) as first_occurrence,
--     MAX(created_at) as last_occurrence
-- FROM wallet_transactions 
-- WHERE reference LIKE 'DEP-%' 
-- GROUP BY reference 
-- HAVING COUNT(*) > 1
-- ORDER BY time_gap ASC;

-- 3. Check specific duplicate details
-- SELECT 
--     id,
--     reference,
--     amount,
--     created_at,
--     type,
--     status
-- FROM wallet_transactions 
-- WHERE reference = 'DEP-A7F3D92'
-- ORDER BY created_at;

-- =====================================================
-- CLEANUP (Optional - run if you need to remove the data)
-- =====================================================
-- DELETE FROM wallet_transactions WHERE reference LIKE 'DEP-%';
-- DELETE FROM wallets WHERE id = 'wlt_test_race_001';
-- DELETE FROM users WHERE id = 'usr_test_race_001';
