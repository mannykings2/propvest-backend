# ✅ READY TO RECORD - 3 INDEPENDENT TASKS

## 🎉 Bugs Successfully Applied

You now have **3 independent bugs** in your `training-baseline` branch, each one ready to become a separate Dawn task video.

```
33fcb23 BUG D2: Remove minimum withdrawal amount validation
f981dad BUG A2: Remove FOR UPDATE lock in TransferEarnings (negative balance race)  
3f9eb0b BUG A1: Move TransactionExists outside transaction (idempotency race)
```

---

## 📋 Your 3 Tasks

### **TASK 1: Fix Payment Webhook Idempotency Race** (Bug A1) ⭐⭐⭐
**Recommended First Task - Best Starter**

**What's broken**: Two concurrent payment webhooks with the same reference can both credit the wallet because the idempotency check runs outside the transaction.

**How to demonstrate**:
1. Send 2 identical payment webhook POSTs concurrently (same reference)
2. Query database → see 2 ledger entries instead of 1
3. Wallet balance = 2x the payment amount (should be 1x)

**The fix**: Move `TransactionExists(ctx, nil, reference)` → `TransactionExists(ctx, tx, reference)` inside the transaction

**Recording time**: 40-45 minutes

**Main app**: GoLand  
**Supporting**: DataGrip, Bruno

---

### **TASK 2: Prevent Negative Earnings Balance** (Bug A2) ⭐⭐⭐

**What's broken**: Two concurrent earnings transfers can both read the same balance, both pass the check, and both deduct, driving earnings negative.

**How to demonstrate**:
1. User has exactly 100,000 kobo in earnings
2. Send 2 transfer requests for 100,000 kobo concurrently
3. Query database → earnings_balance = -100,000 or worse

**The fix**: Change `FindByUserID` → `FindByUserIDForUpdate` to lock the row before the balance check

**Recording time**: 42-48 minutes

**Main app**: GoLand  
**Supporting**: DataGrip, Bruno

---

### **TASK 3: Enforce Minimum Withdrawal Amount** (Bug D2) ⭐⭐

**What's broken**: Users can withdraw tiny amounts (₦1 = 100 kobo) where bank fees (₦50+) exceed the withdrawal.

**How to demonstrate**:
1. Send withdrawal request for 100 kobo (₦1)
2. Request succeeds
3. User loses money because fees > withdrawal

**The fix**: Uncomment the minimum withdrawal check and enforce MinWithdrawalAmount (typically ₦100 = 10,000 kobo)

**Recording time**: 35-40 minutes

**Main app**: GoLand  
**Supporting**: Bruno, DataGrip

---

## 🎬 Recording Order Recommendation

**Start with Task 1 (Bug A1 - Payment Idempotency)**:
- Clearest demonstration (see duplicate rows)
- Classic concurrency bug everyone understands
- Perfect complexity for first task
- Sets you up well for Task 2 (similar pattern, different entity)

**Then Task 2 (Bug A2 - Earnings)**:
- Reinforces the FOR UPDATE pattern from Task 1
- Shows you can apply the same technique to different scenarios
- Good chain: "continues the concurrency fixes from Task 1"

**Then Task 3 (Bug D2 - Minimum Withdrawal)**:
- Change of pace (validation instead of concurrency)
- Easier than 1 & 2, good confidence builder
- Shows different type of expertise (business rules, fees, UX)

---

## 🚀 Next Steps

### Option 1: Start Recording Now
If you're ready to record Task 1 immediately, tell me:
> **"give me the script for Task A1"**

I'll provide:
- Complete 40-45 minute narration script (word-for-word what to say)
- Screen-by-screen choreography (what to click, when to pause)
- Exact Bruno requests and SQL queries to run
- Timing breakdown for each phase

### Option 2: Apply More Bugs First
If you want 5-10 tasks ready before recording, tell me:
> **"apply more bugs"**

I'll help you add:
- A3 (Property over-investment)
- A5 (Withdrawal lock not released)
- B1 (Property N+1 query)
- B2 (Missing index on reference)
- D1 (Negative investment amounts)
- D3 (Investment in inactive properties)

This would give you **9 total tasks** ready to record.

### Option 3: Understand the Tasks Better
If you want to see exactly what each task will look like, tell me:
> **"show me the full Studio submission for Task A1"**

I'll provide the complete Goal/Apps/Chain/Expertise/Workflow text you'll paste into Studio.

---

## 📊 Task Independence Verification

✅ All 3 bugs are **completely independent**:
- Fixing A1 doesn't affect A2 or D2
- Fixing A2 doesn't affect A1 or D2  
- Fixing D2 doesn't affect A1 or A2

You can:
- Record them in any order
- Fix them in any order
- Submit them in any order
- Have multiple "in progress" at once

Each has its own:
- Reproduction script (Bruno requests)
- Verification queries (SQL)
- Fix location (different methods/files)
- Demonstration evidence (different symptoms)

---

## 🎯 What to Tell Me

Just say one of these:
1. **"give me the script for Task A1"** → Get the 40-45 min narration script
2. **"apply more bugs"** → Add 6 more bugs (9 tasks total)
3. **"show me the Studio submission for A1"** → See the full idea template
4. **"I want to test the bugs first"** → I'll create Bruno collection & SQL tests

**You're ready to start recording whenever you are!** 🎬

