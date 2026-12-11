-- =====================================================
-- Duplicate Payments Seed Data - SIMPLE VERSION
-- Uses existing test user
-- =====================================================

-- Get the first available user and their wallet
DO $$
DECLARE
    v_user_id uuid;
    v_wallet_id uuid;
BEGIN
    -- Get first user
    SELECT id INTO v_user_id FROM users LIMIT 1;
    
    -- Get their wallet
    SELECT id INTO v_wallet_id FROM wallets WHERE user_id = v_user_id LIMIT 1;
    
    -- If wallet doesn't exist, create one
    IF v_wallet_id IS NULL THEN
        INSERT INTO wallets (id, user_id, main_balance, locked_balance, created_at, updated_at)
        VALUES (gen_random_uuid(), v_user_id, 15000000, 0, NOW(), NOW())
        RETURNING id INTO v_wallet_id;
    END IF;
    
    RAISE NOTICE 'Using user_id: %, wallet_id: %', v_user_id, v_wallet_id;
    
    -- Insert 23 duplicate payment pairs (46 total transactions)
    -- Each pair has same base reference but one has -DUP suffix
    
    INSERT INTO wallet_transactions (id, wallet_id, user_id, reference, amount, type, status, description, balance_before, balance_after, created_at)
    VALUES 
        -- Pair 1: DEP-A7F3D92 (0.3s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-A7F3D92', 500000, 'credit', 'completed', 'Paystack deposit', 15000000, 15500000, '2024-01-15 10:23:45.123456'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-A7F3D92-DUP', 500000, 'credit', 'completed', 'Paystack deposit', 15500000, 16000000, '2024-01-15 10:23:45.423789'),
        
        -- Pair 2: DEP-B92E541 (0.2s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-B92E541', 1000000, 'credit', 'completed', 'Paystack deposit', 16000000, 17000000, '2024-01-16 14:12:33.567890'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-B92E541-DUP', 1000000, 'credit', 'completed', 'Paystack deposit', 17000000, 18000000, '2024-01-16 14:12:33.767234'),
        
        -- Pair 3: DEP-C41D783 (0.5s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-C41D783', 750000, 'credit', 'completed', 'Paystack deposit', 18000000, 18750000, '2024-01-17 09:45:12.234567'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-C41D783-DUP', 750000, 'credit', 'completed', 'Paystack deposit', 18750000, 19500000, '2024-01-17 09:45:12.734891'),
        
        -- Pair 4: DEP-F156A23 (0.4s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-F156A23', 2000000, 'credit', 'completed', 'Paystack deposit', 19500000, 21500000, '2024-01-18 16:30:28.123456'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-F156A23-DUP', 2000000, 'credit', 'completed', 'Paystack deposit', 21500000, 23500000, '2024-01-18 16:30:28.523789'),
        
        -- Pair 5: DEP-D829C45 (0.3s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-D829C45', 1500000, 'credit', 'completed', 'Paystack deposit', 23500000, 25000000, '2024-01-19 11:15:42.345678'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-D829C45-DUP', 1500000, 'credit', 'completed', 'Paystack deposit', 25000000, 26500000, '2024-01-19 11:15:42.645012'),
        
        -- Pair 6: DEP-E234F67 (0.2s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-E234F67', 300000, 'credit', 'completed', 'Paystack deposit', 26500000, 26800000, '2024-01-20 08:22:15.678901'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-E234F67-DUP', 300000, 'credit', 'completed', 'Paystack deposit', 26800000, 27100000, '2024-01-20 08:22:15.878234'),
        
        -- Pair 7: DEP-G789H12 (0.4s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-G789H12', 850000, 'credit', 'completed', 'Paystack deposit', 27100000, 27950000, '2024-01-21 13:47:33.456789'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-G789H12-DUP', 850000, 'credit', 'completed', 'Paystack deposit', 27950000, 28800000, '2024-01-21 13:47:33.856123'),
        
        -- Pair 8: DEP-J345K89 (0.3s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-J345K89', 1200000, 'credit', 'completed', 'Paystack deposit', 28800000, 30000000, '2024-01-22 15:33:21.234567'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-J345K89-DUP', 1200000, 'credit', 'completed', 'Paystack deposit', 30000000, 31200000, '2024-01-22 15:33:21.534890'),
        
        -- Pair 9: DEP-L678M34 (0.5s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-L678M34', 600000, 'credit', 'completed', 'Paystack deposit', 31200000, 31800000, '2024-01-23 10:18:45.567890'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-L678M34-DUP', 600000, 'credit', 'completed', 'Paystack deposit', 31800000, 32400000, '2024-01-23 10:18:46.067234'),
        
        -- Pair 10: DEP-N901P56 (0.2s apart)
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-N901P56', 950000, 'credit', 'completed', 'Paystack deposit', 32400000, 33350000, '2024-01-24 12:55:17.890123'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-N901P56-DUP', 950000, 'credit', 'completed', 'Paystack deposit', 33350000, 34300000, '2024-01-24 12:55:18.090456'),
        
        -- Pairs 11-23
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-Q234R78', 1750000, 'credit', 'completed', 'Paystack deposit', 34300000, 36050000, '2024-01-25 09:12:44.123456'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-Q234R78-DUP', 1750000, 'credit', 'completed', 'Paystack deposit', 36050000, 37800000, '2024-01-25 09:12:44.523789'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-S567T90', 450000, 'credit', 'completed', 'Paystack deposit', 37800000, 38250000, '2024-01-26 14:28:33.345678'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-S567T90-DUP', 450000, 'credit', 'completed', 'Paystack deposit', 38250000, 38700000, '2024-01-26 14:28:33.645012'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-U890V12', 1100000, 'credit', 'completed', 'Paystack deposit', 38700000, 39800000, '2024-01-27 11:42:28.678901'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-U890V12-DUP', 1100000, 'credit', 'completed', 'Paystack deposit', 39800000, 40900000, '2024-01-27 11:42:29.178234'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-W123X45', 800000, 'credit', 'completed', 'Paystack deposit', 40900000, 41700000, '2024-01-28 16:05:52.456789'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-W123X45-DUP', 800000, 'credit', 'completed', 'Paystack deposit', 41700000, 42500000, '2024-01-28 16:05:52.656123'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-Y456Z78', 1300000, 'credit', 'completed', 'Paystack deposit', 42500000, 43800000, '2024-01-29 10:37:15.234567'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-Y456Z78-DUP', 1300000, 'credit', 'completed', 'Paystack deposit', 43800000, 45100000, '2024-01-29 10:37:15.634890'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-A789B01', 550000, 'credit', 'completed', 'Paystack deposit', 45100000, 45650000, '2024-01-30 13:21:38.567890'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-A789B01-DUP', 550000, 'credit', 'completed', 'Paystack deposit', 45650000, 46200000, '2024-01-30 13:21:38.867234'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-C012D34', 920000, 'credit', 'completed', 'Paystack deposit', 46200000, 47120000, '2024-01-31 08:44:27.890123'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-C012D34-DUP', 920000, 'credit', 'completed', 'Paystack deposit', 47120000, 48040000, '2024-01-31 08:44:28.390456'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-E345F67X', 1450000, 'credit', 'completed', 'Paystack deposit', 48040000, 49490000, '2024-02-01 15:17:54.123456'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-E345F67X-DUP', 1450000, 'credit', 'completed', 'Paystack deposit', 49490000, 50940000, '2024-02-01 15:17:54.323789'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-G678H90X', 670000, 'credit', 'completed', 'Paystack deposit', 50940000, 51610000, '2024-02-02 11:33:19.345678'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-G678H90X-DUP', 670000, 'credit', 'completed', 'Paystack deposit', 51610000, 52280000, '2024-02-02 11:33:19.745012'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-J901K23X', 1850000, 'credit', 'completed', 'Paystack deposit', 52280000, 54130000, '2024-02-03 09:58:42.678901'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-J901K23X-DUP', 1850000, 'credit', 'completed', 'Paystack deposit', 54130000, 55980000, '2024-02-03 09:58:42.978234'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-L234M56X', 720000, 'credit', 'completed', 'Paystack deposit', 55980000, 56700000, '2024-02-04 14:11:36.456789'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-L234M56X-DUP', 720000, 'credit', 'completed', 'Paystack deposit', 56700000, 57420000, '2024-02-04 14:11:36.956123'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-N567P89X', 1620000, 'credit', 'completed', 'Paystack deposit', 57420000, 59040000, '2024-02-05 12:49:28.234567'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-N567P89X-DUP', 1620000, 'credit', 'completed', 'Paystack deposit', 59040000, 60660000, '2024-02-05 12:49:28.434890'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-Q890R12X', 890000, 'credit', 'completed', 'Paystack deposit', 60660000, 61550000, '2024-02-06 16:24:51.567890'),
        (gen_random_uuid(), v_wallet_id, v_user_id, 'DEP-Q890R12X-DUP', 890000, 'credit', 'completed', 'Paystack deposit', 61550000, 62440000, '2024-02-06 16:24:51.967234');
    
    RAISE NOTICE 'Inserted 46 transactions (23 duplicate pairs)';
    
END $$;

-- Verify the data
SELECT '=== Duplicate Count ===' as section;
SELECT COUNT(*) as duplicate_transactions
FROM wallet_transactions 
WHERE reference LIKE '%-DUP';

SELECT '=== Sample Duplicates with Timing ===' as section;
SELECT 
    REPLACE(wt1.reference, '-DUP', '') as base_reference,
    wt1.amount / 10000.0 as amount_naira,
    wt1.created_at as first_tx,
    wt2.created_at as second_tx,
    EXTRACT(EPOCH FROM (wt2.created_at - wt1.created_at)) * 1000 as gap_milliseconds
FROM wallet_transactions wt1
JOIN wallet_transactions wt2 ON wt2.reference = wt1.reference || '-DUP'
WHERE wt1.reference LIKE 'DEP-%' AND wt1.reference NOT LIKE '%-DUP'
ORDER BY wt1.created_at
LIMIT 10;
