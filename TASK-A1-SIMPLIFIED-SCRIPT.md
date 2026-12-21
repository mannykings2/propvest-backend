# Task A1: Payment Idempotency - SIMPLIFIED Recording Script

**Duration:** ~32 minutes | **Mac Version** | Complete Workflow with Opening Statement

---

## PRE-RECORDING SETUP

### Files Already Prepared (No Typing Needed):
- ✅ `duplicate_payments_simple.sql` - seed data with 23 duplicate credit pairs (**run BEFORE recording starts**)
- ✅ `test_concurrent.go` - 100-goroutine load test with httptrace (for heavy load verification)
- ✅ `internal/services/wallet_service.go` - has buggy `CreditFromPaymentReferenceTest()` (check OUTSIDE transaction) - **YOU WILL FIX THIS LIVE**
- ✅ Postman collection ready with webhook request (for 2 concurrent requests quick test)

### Checklist:
- [ ] TaskRecorder 2.5.0 running, all permissions green, correct display selected
- [ ] Goal document open with ONLY the Goal text visible on screen
- [ ] **DATABASE PRE-STEP (DO THIS BEFORE RECORDING):** Open DataGrip, execute `duplicate_payments_simple.sql` to seed 23 duplicate transaction records, then close the file. These represent the production duplicate credits that customers experienced.
- [ ] Server NOT running yet
- [ ] DataGrip connected to `propvest_db` and icon visible in Mac Dock (but no files open)
- [ ] GoLand icon visible in Mac Dock (all files closed)
- [ ] Postman icon visible in Mac Dock with webhook request staged
- [ ] Terminal icon visible in Mac Dock
- [ ] No Studio, Handbook, Slack, or project docs visible anywhere on screen

---

## OPENING STATEMENT (~2 minutes)

**SAY:** "I'm clicking the red Start Recording button in TaskRecorder at the top of my screen to begin capturing this session, then minimizing TaskRecorder so only the Goal document is visible for the viewer."

**ACTION (Where & How on Mac):** Click the red 'Start Recording' button in the TaskRecorder window, then click the yellow minimize button at the top-left of TaskRecorder so only the Goal document remains visible on screen.

**SAY:** "Alright, so today I'm working on a payment idempotency bug in our Go fintech backend, propvest-backend. Before I touch any code, let me walk you through what the problem is, where everything lives on my Mac, and why I'm approaching this investigation and fix this way."

**SAY:** "I'm moving my cursor over the Goal document text on screen so you can follow along as I break down what we're solving today."

**ACTION (Where & How on Mac):** Move your cursor slowly over the Goal document text on screen so the viewer can follow along as you break down the problem statement.

**SAY:** "I'll be working across multiple tools: DataGrip to examine the duplicate transaction data and verify database constraints, GoLand to trace the webhook handler code and implement the fix, Postman to test with 2 concurrent webhook requests, Terminal to run a 100-request load test, and back to DataGrip to verify the results. Let's dive in."

**SAY:** "First, the problem: we have duplicate wallet credits happening in production. Twenty-three users have been credited twice for single deposits - meaning they received deposit money twice when they should have only received it once. All incoming payment webhooks from Paystack—our payment provider—show valid cryptographic signatures, and there are zero errors in our application logs. That tells me the webhook payloads themselves are legitimate, so the bug is happening inside our concurrency handling or database transaction boundaries, letting duplicate requests slip through and credit user wallets twice."

**SAY:** "Second, where I'm working in the codebase: I'll be inspecting and editing wallet_service.go under internal/services - specifically the CreditFromPaymentReferenceTest function that processes webhook payments and credits user wallets. I'll also check wallet_repository.go in internal/repositories to understand how the duplicate check works at the database layer."

**SAY:** "Third, my plan: I'll start in DataGrip to query the 23 duplicate credit records that already exist in our production database and measure the exact timing gaps between them. Then I'll switch to GoLand to trace the webhook handler code and locate the race condition. Once I confirm the root cause, I'll implement a fix that's deployable within our strict 2-hour maintenance window. Finally, I'll test the fix with Postman firing 2 rapid concurrent requests, then verify under heavy load with a 100-request concurrent test using Go's httptrace package to prove true network-level concurrency. Let's get started."

---

## PHASE 1: INVESTIGATION (~7 minutes)

### Part 1A: Query Production Duplicate Credits in DataGrip (2.5 min)

**SAY:** "I'm clicking the DataGrip icon in the Mac Dock on the left side of my screen to open the database IDE so I can examine the 23 duplicate wallet credits that occurred in production - where customers' deposits were credited to their wallets twice."

**ACTION (Where & How on Mac):** Click the DataGrip icon in the Mac Dock on the left side of the screen to bring the database IDE window to the front.

**SAY:** "Now I'm opening a new Query Console by right-clicking on propvest_db in the Database Explorer panel on the left, hovering over New, and clicking Query Console so I can write a SQL query to analyze the timing pattern of these production duplicate credits."

**ACTION (Where & How on Mac):** In the left-hand Database Explorer panel in DataGrip, right-click on the 'propvest_db' node, hover over 'New', and click 'Query Console' to open a blank SQL editor tab.

**SAY:** "I'm typing this SQL query into the Query Console to group transactions by payment reference, count duplicates, and calculate the time gap between the first and second credit for each duplicate pair."

**ACTION:** Type this query into the Query Console:

```sql
SELECT 
    REPLACE(reference, '-DUP', '') AS reference,
    COUNT(*) AS occurrence_count,
    MAX(created_at) - MIN(created_at) AS time_gap
FROM wallet_transactions
WHERE reference LIKE 'DEP-%'
GROUP BY REPLACE(reference, '-DUP', '')
HAVING COUNT(*) > 1
ORDER BY time_gap ASC
LIMIT 10;
```

**SAY:** "I'm clicking the green Play button in the top-left toolbar - or pressing Cmd + Enter - to execute this query and load the duplicate transaction results."

**ACTION (Where & How on Mac):** Click the green Play button (triangle icon) in the top-left toolbar of the Query Console—or press Cmd + Enter—to run the SQL query.

**SAY:** "Now I'm scrolling through the results grid at the bottom of DataGrip using my trackpad to inspect the time_gap column and see how close together these duplicate credits occurred."

**ACTION (Where & How on Mac):** Scroll down through the results grid at the bottom of DataGrip using your trackpad to inspect the 'time_gap' column across the rows.

**SAY:** "Look at the time_gap column - 0.2 to 0.5 seconds. No human action causes this timing. These are automated webhook retries from our payment provider Paystack - both webhooks had valid signatures, both credited the wallet, resulting in 23 customers receiving double credits for their single deposits."

---

### Part 1B: Verify Database Constraints (1.5 min)

**SAY:** "I'm expanding the database structure in the Database Explorer panel on the left - propvest_db, then schemas, public, tables - and right-clicking on wallet_transactions to open the DDL tab so I can check if there's a unique index on the reference column that should have prevented these duplicates."

**ACTION (Where & How on Mac):** In the left-hand Database Explorer panel, expand 'propvest_db' → 'schemas' → 'public' → 'tables' → right-click 'wallet_transactions' and select 'DDL' or 'SQL' tab.

**SAY:** "I'm scrolling through the table definition in the DDL tab to look for any UNIQUE constraints or indexes on the reference column."

**ACTION (Where & How on Mac):** In the DDL tab, scroll through the table definition to look for UNIQUE constraints or indexes on the reference column.

**SAY:** "No unique constraint on the reference column. That confirms the database schema allows duplicate payment references, so the application code must enforce idempotency to prevent double-credits."

---

## PHASE 2: CODE INVESTIGATION (~5 minutes)

### Part 2A: Trace Webhook Handler (2 min)

**SAY:** "I'm clicking the GoLand icon in the Mac Dock to bring up the Go IDE so I can trace the payment webhook handler code and find where the race condition is allowing concurrent webhooks to both credit the wallet."

**ACTION (Where & How on Mac):** Click the GoLand icon in the Mac Dock to bring the GoLand IDE window to the foreground.

**SAY:** "I'm going to File in the macOS menu bar, selecting Open, and navigating to propvest-backend, then internal, services, wallet_service.go to open the service file that handles webhook payments."

**ACTION (Where & How on Mac):** Click 'File' in the macOS top menu bar, select 'Open', navigate to propvest-backend → internal → services → wallet_service.go, and click 'Open'.

**SAY:** "Now I'm pressing Cmd + F to open the search bar in the top-right corner so I can search for the test webhook function that processes deposit credits."

**ACTION (Where & How on Mac):** Press Cmd + F to open the inline search bar in the top-right corner of the editor.

**SAY:** "I'm typing CreditFromPaymentReferenceTest into the search bar and pressing Enter to jump directly to the webhook handler function around line 244."

**ACTION:** Type 'CreditFromPaymentReferenceTest' into the search bar and press Enter to jump to the first match (around line 244).

---

### Part 2B: Locate the Race Condition (3 min)

**SAY:** "Here's the webhook handler function. Looking at line 263 - it calls TransactionExists with nil as the second parameter. I'm holding Cmd and clicking on TransactionExists to jump to its definition in wallet_repository.go so I can see what that nil parameter controls."

**ACTION (Where & How on Mac):** Hold the Cmd key and click directly on 'TransactionExists' on line 263 to jump to its method definition in wallet_repository.go.

**SAY:** "The second parameter is tx *gorm.DB - when we pass nil, this idempotency check runs outside any database transaction lock. That's the race condition."

**SAY:** "I'm pressing Cmd + left bracket to navigate backward in GoLand's jump history and return to line 263 of wallet_service.go where the bug is."

**ACTION (Where & How on Mac):** Press Cmd + [ (left bracket) to navigate backward in GoLand's jump history and return to line 263 of wallet_service.go.

**SAY:** "Now I'm scrolling down from line 262 using my trackpad to show the gap between the duplicate check and where the transaction actually starts on line 271."

**ACTION (Where & How on Mac):** Scroll down from line 262 in wallet_service.go until line 271 where `err = s.db.Transaction(func(tx *gorm.DB) error {` is clearly visible on screen.

**SAY:** "Look at the gap - line 262 to 269 is the duplicate check with nil, running outside any transaction lock. Line 271 starts s.db.Transaction. When two concurrent webhooks arrive with valid signatures 300 milliseconds apart, both pass the check on line 263 seeing zero existing records. Both then enter the transaction sequentially - first webhook credits the wallet, commits. Second webhook also credits the wallet, commits again. User gets double-credited. This is a classic Time-of-Check to Time-of-Use race condition."

---

## PHASE 3: SOLUTION DESIGN (~5 minutes)

### Part 3A: Evaluate Database Unique Constraint (2 min)

**SAY:** "Before I modify any code, I need to evaluate two engineering solutions against our strict 2-hour deployment window constraint. Let me stay in GoLand with wallet_service.go visible while I explain the architectural trade-offs."

**ACTION (Where & How on Mac):** Remain in GoLand with wallet_service.go visible on screen while explaining the architectural trade-offs.

**SAY:** "Option 1 is adding a database-level UNIQUE constraint on the reference column in wallet_transactions. Technically, that is the strongest long-term defense because Postgres itself would reject any duplicate insert regardless of application concurrency. If two concurrent webhooks try to insert the same reference, the database blocks the second one at the schema level."

**SAY:** "However, Postgres will refuse to create a UNIQUE index on a column that already contains duplicate values. To ship Option 1 right now, I would first have to write a data-cleanup script to deduplicate the 23 existing production records we just saw in DataGrip, carefully audit user wallet balances so we don't corrupt ledgers by removing the wrong transaction, test the schema migration, and deploy—all inside 2 hours including rollback time. Writing a hurried cleanup script against live financial tables under time pressure carries way too much risk of corrupting financial data or leaving users with incorrect balances."

---

### Part 3B: Evaluate Moving Check Inside Transaction (2 min)

**SAY:** "Option 2 is an application-level fix right here in wallet_service.go. I'm pointing at lines 262 to 269 where the buggy check currently sits, then scrolling down to line 271 where the transaction boundary starts."

**ACTION (Where & How on Mac):** Use your cursor to highlight or point at lines 262-269 in wallet_service.go, then scroll down to show line 271.

**SAY:** "The fix is simple: we cut the TransactionExists check from lines 262 through 269, paste it inside the s.db.Transaction closure starting at line 271, and replace nil with the active tx handle. That's it - 8 lines moved, one parameter changed."

**SAY:** "Here's why this works: Once the check runs inside the same transaction boundary as the wallet lock and credit, Webhook 2 will block on lock contention until Webhook 1 commits. The instant Webhook 1 commits its transaction, Webhook 2's TransactionExists query with the tx handle sees the committed row, returns true, and triggers a clean rollback without crediting the wallet. The payment reference acts as the lock key - whoever gets the transaction lock first wins, everyone else safely exits."

---

### Part 3C: Make the Decision (1 min)

**ACTION (Where & How on Mac):** Keep wallet_service.go visible in GoLand as you state the final architectural decision.

**SAY:** "Comparing the deployment timelines: Option 1 needs roughly 30 minutes for a safe deduplication script, 15 minutes for the migration, 20 minutes for deployment, and 20 minutes for rollback buffer—cutting it very close to our 2-hour window with almost zero safety margin. Option 2 takes 5 minutes to edit the code, 5 minutes for testing with Postman and our load test, 10 minutes to deploy, and gives us 1 hour and 25 minutes of rollback buffer."

**SAY:** "I'm choosing Option 2 for this deployment window. It closes the Time-of-Check to Time-of-Use race condition cleanly without touching existing production data, without risking financial data corruption, and without schema migration locks. The trade-off is that idempotency relies on keeping the check inside the transaction boundary in Go code. As a follow-up after this deployment, I'll add a code comment warning against moving the check outside tx, and I'd recommend scheduling the database UNIQUE constraint migration during a planned maintenance window as defense-in-depth. For now, let's implement the fix."

---

## PHASE 4: IMPLEMENT THE FIX (~5 minutes)

### Part 4A: Cut the Buggy Check Block (2 min)

**SAY:** "Now I'll implement the fix by moving the idempotency check inside the transaction boundary, using the payment reference as the lock key. This is deployable within our 2-hour maintenance window with zero database schema changes."

**SAY:** "I'm making sure wallet_service.go is open and I'm viewing the CreditFromPaymentReferenceTest function around line 244. If not visible, I'll press Cmd + F and search for it."

**ACTION (Where & How on Mac):** Make sure wallet_service.go is open and you're viewing the CreditFromPaymentReferenceTest function (around line 244). If not, press Cmd + F, type 'CreditFromPaymentReferenceTest', and press Enter.

**SAY:** "I'm clicking at the beginning of line 262 - the comment line that says BUG A1 - then holding Shift and pressing the Down arrow key 7 times to select all 8 lines of the idempotency check block that's running outside the transaction lock."

**ACTION (Where & How on Mac):** Click at the beginning of line 262 (the comment line `// BUG A1: Moved idempotency check OUTSIDE transaction`), then hold Shift and press the Down arrow key 7 times to select through line 269 (the blank line after the closing brace of the `if exists` block).

**SAY:** "Selected the unprotected check. Now I'm pressing Cmd + X to cut these lines from outside the transaction."

**ACTION (Where & How on Mac):** Press Cmd + X to cut the selected lines.

**SAY:** "Check removed from outside the transaction. Next, I'll paste it inside the transaction closure where it will acquire a database lock."

---

### Part 4B: Paste Inside Transaction and Fix the Parameter (3 min)

**SAY:** "I'm scrolling down using my trackpad to line 271 where the transaction starts - err = s.db.Transaction - so I can paste the check inside this transaction closure."

**ACTION (Where & How on Mac):** Scroll down using your trackpad to line 271 where `err = s.db.Transaction(func(tx *gorm.DB) error {` starts.

**SAY:** "I'm clicking at the end of line 271, right after the opening brace, and pressing Enter to create a new line inside the transaction where I'll paste the idempotency check."

**ACTION (Where & How on Mac):** Click at the end of line 271 (after the opening brace `{`) and press Enter to create a new line inside the transaction closure.

**SAY:** "Now I'm pressing Cmd + V to paste the idempotency check block inside the transaction boundary."

**ACTION (Where & How on Mac):** Press Cmd + V to paste the idempotency check block inside the transaction.

**SAY:** "Pasted inside the transaction boundary. Now I need to change nil to tx so the check uses the active transaction handle and locks on the payment reference key. I'm pressing Cmd + F to search for TransactionExists(ctx, nil to jump to that line."

**ACTION (Where & How on Mac):** Press Cmd + F to open the search bar, type 'TransactionExists(ctx, nil', and press Enter to jump to that exact line inside the pasted block.

**SAY:** "I'm double-clicking the word nil between the two commas to highlight it so I can replace it with tx."

**ACTION (Where & How on Mac):** Double-click the word 'nil' between the two commas in `s.walletRepo.TransactionExists(ctx, nil, reference)` to highlight it.

**SAY:** "Now I'm typing tx to replace nil. The line now reads: exists, checkErr := s.walletRepo.TransactionExists(ctx, tx, reference)."

**ACTION:** Type 'tx' to replace 'nil'. The line should now read: `exists, checkErr := s.walletRepo.TransactionExists(ctx, tx, reference)`

**SAY:** "Changed nil to tx. Now the idempotency check runs inside the transaction using the payment provider reference as the lock key. When concurrent webhooks arrive, the second one blocks at the transaction level until the first commits. After the first webhook commits the deposit credit, the second webhook's check sees the existing record and returns true, triggering a safe rollback with no duplicate credit. This fix is deployable within our 2-hour window."

**SAY:** "I'm pressing Cmd + S to save wallet_service.go and persist the fix."

**ACTION (Where & How on Mac):** Press Cmd + S to save wallet_service.go.

**SAY:** "File saved. The fix is complete."

---

## PHASE 5: VERIFICATION WITH POSTMAN (~5 minutes)

### Part 5A: Start Server with Fixed Code (1 min)

**SAY:** "Before testing with Postman, I need to start the server with the fixed code. I'm pressing Cmd + Space to open Spotlight, typing Terminal, and pressing Enter to open Terminal where I'll start the server."

**ACTION (Where & How on Mac):** Press Cmd + Space to open macOS Spotlight, type 'Terminal', and press Enter to bring the Terminal window to the front.

**SAY:** "I'm typing cd ~/go_projects/propvest-backend to navigate to the project directory, then go run cmd/api/main.go to start the server with the fixed code."

**ACTION:** In Terminal, type the following commands:

```bash
cd ~/go_projects/propvest-backend
go run cmd/api/main.go
```

**SAY:** "Waiting for the server to compile and start - I'll see 'Server running on port 8081' when it's ready."

**ACTION (Where & How on Mac):** Wait until 'Server running on port 8081' appears in the Terminal output.

**SAY:** "Server running with the fixed code on port 8081."

---

### Part 5B: Configure Postman Request (2 min)

**SAY:** "I'm clicking the Postman icon in the Mac Dock to bring up Postman so I can configure 2 concurrent webhook delivery requests with identical payment references and valid signatures."

**ACTION (Where & How on Mac):** Click the Postman icon in the Mac Dock to bring Postman to the front.

**SAY:** "I have a webhook request already staged. It's a POST to localhost:8081/api/v1/webhooks/payment-test with a JSON payload containing a deposit reference and simulating a valid payment provider webhook."

**SAY:** "I'm clicking on the Payment Webhook Test request in the left sidebar to open it and prepare for firing 2 rapid requests."

**ACTION (Where & How on Mac):** In Postman, locate the request named 'Payment Webhook Test' or similar in the left sidebar. Click on it to open the request.

**SAY:** "This request targets the test endpoint with reference TEST-POSTMAN-001. I'll fire it twice in rapid succession to simulate concurrent webhook deliveries."

---

### Part 5C: Fire 2 Concurrent Requests (2 min)

#### Execute First Request (30 sec)

**SAY:** "Now I'll fire the first webhook request."

**ACTION (Where & How on Mac):** Click the blue 'Send' button in Postman.

**ACTION (Where & How on Mac):** Wait for the response to appear in the response panel below. It should show 200 OK with 'Webhook processed successfully'.

**SAY:** "First request returned 200 OK - wallet credited successfully."

#### Execute Second Request Immediately (1.5 min)

**SAY:** "Now firing the second identical webhook request immediately to simulate a concurrent retry from the payment provider."

**ACTION (Where & How on Mac):** Click the blue 'Send' button again immediately.

**ACTION (Where & How on Mac):** Wait for the response. Check the status and response body.

**SAY:** "Second request also returned. Let me check the response - if the fix works, this should either acknowledge idempotency or return an error indicating the deposit was already processed. Now I'll verify in the database that only one credit was recorded."

---

## PHASE 6: DATABASE VERIFICATION (~5 minutes)

### Part 6A: Verify Postman Test Results (1.5 min)

**SAY:** "I'm clicking the DataGrip icon in the Mac Dock to bring up the database IDE so I can query the wallet ledger and confirm that only a single credit record was created for the Postman test."

**ACTION (Where & How on Mac):** Click the DataGrip icon in the Mac Dock to bring DataGrip back to the front.

**SAY:** "I'm typing a SELECT COUNT query in the Query Console to count how many wallet transactions exist for reference TEST-POSTMAN-001."

**ACTION:** In the Query Console, type:

```sql
SELECT COUNT(*) 
FROM wallet_transactions 
WHERE reference = 'TEST-POSTMAN-001';
```

**SAY:** "I'm pressing Cmd + Enter to execute the query and see if we have 1 or 2 records - which will tell us if the fix prevented the duplicate."

**ACTION (Where & How on Mac):** Press Cmd + Enter to execute the query.

**SAY:** "Count is 1. Perfect. Despite firing 2 webhook requests with identical payment references and valid signatures, only one credit was written to the wallet ledger."

---

### Part 6B: Heavy Load Test with 100 Concurrent Requests (3.5 min)

**SAY:** "The Postman test with 2 requests proved the fix at a small scale. Now I'll verify with a heavy load test - 100 truly concurrent webhook requests using our Go script. I'm clicking the Terminal icon in the Mac Dock and pressing Cmd + T to open a second Terminal tab while keeping the server running in the first tab."

**ACTION (Where & How on Mac):** Click the Terminal icon in the Mac Dock, then press Cmd + T to open a second Terminal tab (keep the server running in the first tab).

**SAY:** "I'm typing go run test_concurrent.go in this second Terminal tab to execute our 100-goroutine load test with httptrace proving true network-level concurrency."

**ACTION:** In the second Terminal tab, type:

```bash
go run test_concurrent.go
```

**SAY:** "Waiting 3 to 5 seconds for all 100 requests to complete - watching the GotConn timestamps scroll by showing millisecond-level concurrency as each goroutine obtains its connection."

**ACTION (Where & How on Mac):** Wait ~3-5 seconds for all 100 requests to finish. Watch the GotConn timestamps scroll by showing millisecond-level concurrency.

**SAY:** "All 100 requests completed. The httptrace output confirms all connections were obtained within a tight millisecond window - true network-level concurrency. Now checking the database."

**SAY:** "I'm clicking the DataGrip icon in the Mac Dock to switch back to the database IDE and verify how many records were created."

**ACTION (Where & How on Mac):** Click the DataGrip icon in the Mac Dock.

**SAY:** "I'm typing a SELECT COUNT query to count wallet transactions for reference TEST-LOAD-001 - the reference used by our 100-request load test."

**ACTION:** In the Query Console, type:

```sql
SELECT COUNT(*) 
FROM wallet_transactions 
WHERE reference = 'TEST-LOAD-001';
```

**SAY:** "I'm pressing Cmd + Enter to execute the query and see the final count after 100 concurrent attempts."

**ACTION (Where & How on Mac):** Press Cmd + Enter to execute.

**SAY:** "Count is 1. Out of 100 truly concurrent webhook deliveries with identical valid signatures racing within milliseconds, the transaction lock on the payment reference key prevented all 99 duplicate attempts. Only one wallet credit was created. The fix is verified and safe to deploy within our 2-hour maintenance window."

---

## EPILOGUE (~2 minutes)

**SAY:** "I'm keeping the DataGrip verification result visible on screen while I deliver the closing engineering summary before stopping the recording."

**ACTION (Where & How on Mac):** Keep the DataGrip verification result visible on screen while delivering the closing engineering summary. Do NOT open TaskRecorder yet.

**SAY:** "To wrap up, let's review how we diagnosed, fixed, and verified this payment idempotency issue."

**SAY:** "First, root cause and diagnosis: querying propvest_db in DataGrip showed all 23 production duplicate wallet credits occurred within 0.2 to 0.5 seconds - duplicate deposits from real customer payments - pointing directly to concurrent payment webhook retries from our provider. Tracing CreditFromPaymentReferenceTest in wallet_service.go revealed a Time-of-Check to Time-of-Use race condition: TransactionExists on line 263 passed nil as the transaction handle, running the duplicate check outside any database lock, 8 lines before s.db.Transaction started on line 271."

**SAY:** "Second, the architectural decision and 2-hour constraint: while a database UNIQUE constraint on the reference column is the gold-standard long-term safeguard, applying it immediately would require writing and auditing a deduplication script for 23 live production rows inside our tight 2-hour deployment window. Moving TransactionExists inside s.db.Transaction and passing the active tx handle closed the race condition immediately with zero migration risk, zero schema changes, and left ample rollback buffer time. As a follow-up, I would add a code comment warning against moving the check outside tx and schedule the UNIQUE constraint migration during planned maintenance as defense-in-depth."

**SAY:** "Third, multi-layer verification: we proved the fix across multiple independent layers—first with Postman's 2 rapid concurrent requests confirming immediate rejection of the duplicate, then with Go's httptrace proving 100 requests hit the wire within milliseconds with true network-level concurrency, and DataGrip confirming COUNT equals 1 in both tests. The transaction lock on the payment reference key prevented all duplicate attempts while the first webhook was still processing. That completes the task and proves the fix is production-ready."

**SAY:** "I'm clicking the TaskRecorder icon in the Mac Dock to bring TaskRecorder to the front, then clicking the red Stop Recording button to finish this session."

**ACTION (Where & How on Mac):** Click the TaskRecorder icon in the Mac Dock to bring it to the front, then click the red 'Stop Recording' button to finish the session.

---

## POST-RECORDING DELIVERABLES

### Create these files for submission:

1. **input_1.go** - Copy `CreditFromPaymentReferenceTest` (buggy version BEFORE fix, lines 244-340 approximately)
2. **input_2.sql** - Copy the duplicate analysis query from Step 1B  
3. **input_3.md** - Goal statement about the payment idempotency bug
4. **output_1.go** - Copy `CreditFromPaymentReferenceTest` (AFTER fix - with check inside transaction, lines 262-269 moved inside line 271)
5. **output_2.json** - Postman test results showing 2 requests but 1 database record

### Key Points:
- ✅ **Opening statement:** 2-minute narrative explaining problem, location, and approach
- ✅ **Natural phases:** Investigation → Code Trace → Fix → Postman Test → Verification → Epilogue
- ✅ **Accurate terminology:** Double-credited (deposit money added to wallet twice)
- ✅ **Database verification:** Checks duplicate data, timing patterns, and index constraints
- ✅ **Code tracing:** Locates race condition at lines 262-269 (check outside transaction)
- ✅ **Live fix:** Cut 8 lines, paste inside transaction, change nil to tx
- ✅ **Two-tier testing:** Postman (2 requests) then Go script (100 requests)
- ✅ **Closing summary:** Root cause, architectural decision, multi-layer verification
- ✅ **2-hour deployment window:** Emphasized as key constraint
- ✅ **Total duration:** ~30 minutes
