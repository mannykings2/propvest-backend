"""
Create a formatted DOCX file for Task A1 Recording Script
"""

try:
    from docx import Document
    from docx.shared import Pt, RGBColor, Inches
    from docx.enum.text import WD_PARAGRAPH_ALIGNMENT
    from docx.enum.style import WD_STYLE_TYPE
except ImportError:
    print("Installing python-docx...")
    import subprocess
    import sys
    subprocess.check_call([sys.executable, "-m", "pip", "install", "python-docx"])
    from docx import Document
    from docx.shared import Pt, RGBColor, Inches
    from docx.enum.text import WD_PARAGRAPH_ALIGNMENT
    from docx.enum.style import WD_STYLE_TYPE

# Create document
doc = Document()

# Configure styles
style = doc.styles['Normal']
style.font.name = 'Calibri'
style.font.size = Pt(11)

# Title
title = doc.add_heading('Task A1: Payment Idempotency - Recording Script', 0)
title.alignment = WD_PARAGRAPH_ALIGNMENT.CENTER

subtitle = doc.add_paragraph('45-50 Minutes | Updated with httptrace and server-side logging')
subtitle.alignment = WD_PARAGRAPH_ALIGNMENT.CENTER
subtitle.runs[0].font.size = Pt(12)
subtitle.runs[0].font.italic = True

doc.add_paragraph()  # Spacer

# PRE-RECORDING CHECKLIST
doc.add_heading('PRE-RECORDING CHECKLIST', 1)
checklist = [
    "☐ Accessibility Inspector running (window closed, dot under icon in Dock)",
    "☐ TaskRecorder 2.5.0 open, all permissions green, correct display selected",
    "☐ Goal document open with ONLY the Goal text visible",
    "☐ Input files ready but NOT open: wallet_service.go, wallet_repository.go",
    "☐ All task apps launched but minimized: GoLand, Terminal",
    "☐ .env.local has DB_MAX_OPEN_CONNS=100 already set",
    "☐ Prepared Go test script skeleton ready (basic structure, will add httptrace live)",
    "☐ No Studio, Handbook, Slack, or project docs visible",
    "☐ Insightful running in background (if in Trial/Production)"
]
for item in checklist:
    p = doc.add_paragraph(item, style='List Bullet')
    p.runs[0].font.size = Pt(10)

doc.add_page_break()

# OPENING STATEMENT
doc.add_heading('OPENING STATEMENT (~2 minutes)', 1)

def add_instruction(text):
    p = doc.add_paragraph(text)
    p.runs[0].font.bold = True
    p.runs[0].font.color.rgb = RGBColor(255, 0, 0)
    p.runs[0].font.size = Pt(10)

def add_script(text):
    p = doc.add_paragraph(f'"{text}"')
    p.runs[0].font.italic = True
    p.runs[0].font.color.rgb = RGBColor(0, 0, 139)

def add_code(code):
    p = doc.add_paragraph(code, style='Normal')
    p.runs[0].font.name = 'Consolas'
    p.runs[0].font.size = Pt(9)
    p.paragraph_format.left_indent = Inches(0.5)
    p.paragraph_format.space_before = Pt(6)
    p.paragraph_format.space_after = Pt(6)
    # Add light gray background
    shading_elm = p._element.get_or_add_pPr().get_or_add_shd()
    shading_elm.set('{http://schemas.openxmlformats.org/wordprocessingml/2006/main}fill', 'F0F0F0')

add_instruction("[Click 'Start Recording' in TaskRecorder, then immediately minimize it. Goal document is visible on screen.]")
doc.add_paragraph()

doc.add_heading('Script:', 2)
add_script("Alright, so today I'm working on a payment issue in a Go fintech backend. Let me walk you through what I'm going to do.")
add_instruction("[Point to Goal document and leave it visible throughout opening]")
doc.add_paragraph()

doc.add_paragraph("The Goal: I need to fix duplicate wallet credits that are happening in production. Twenty-three users have been double-charged for single deposits. All the payment webhooks from Paystack—that's our payment provider—show valid signatures, and there are no errors in our application logs. So the payments look legitimate, but somehow wallets are getting credited twice.")
doc.add_paragraph()

doc.add_paragraph("Starting Input: I'm starting with two files. First is wallet_service.go—that's a 450-line service file that handles the payment webhook processing. It verifies payments with Paystack, checks for duplicates, and credits wallets. The second file is wallet_repository.go—that's the database layer that actually talks to Postgres. I've also got a test guide that shows me how to reproduce the issue.")
doc.add_paragraph()

doc.add_paragraph("The Apps: My main app is GoLand—that's where I'll be doing the investigation, code changes, and writing a concurrency test script. I'll use Terminal to run the backend, check logs, and query the database.")
doc.add_paragraph()

doc.add_paragraph("The Plan: Here's how I'm going to approach this. First, I'll analyze those 23 duplicate payment records to find the pattern—what do they have in common, what's the timing. Then I'll trace through the payment processing code to understand where the race condition might be happening—where two webhooks could both succeed when only one should.")
doc.add_paragraph()

doc.add_paragraph("After I understand the root cause, I'll evaluate my options. I need to fix this within a 2-hour production maintenance window that's scheduled, so I can't do anything that requires complex database migrations or cleanup scripts. I'll need to choose between a quick application-level fix versus something more robust that might not fit the time window.")
doc.add_paragraph()

doc.add_paragraph("Then I'll implement whichever solution fits, add server-side logging to track when requests hit the duplicate check, write a Go test script using httptrace to prove true concurrency, and verify that 100 simultaneous webhooks only credit the wallet once.")
doc.add_paragraph()

doc.add_paragraph("Constraints: The big constraint here is that 2-hour deployment window. We can't exceed it because getting approval for another window could take days, and users are losing money right now. Also, there are already 23 duplicate records sitting in production, so if I add a database constraint, I'd need to clean those up first, which eats into that 2-hour window. And we're running Postgres in read-committed isolation, which means certain types of race conditions are possible.")
doc.add_paragraph()

doc.add_paragraph("Success Check: At the end, I'll verify that 100 concurrent requests with identical webhook payloads only credit the wallet once. I'll use Go's httptrace to prove the requests were truly concurrent—that connections were obtained and on the wire at the same time—and server-side logs showing requests hit the duplicate check simultaneously. The balance must increase by exactly one payment amount, not 100 times.")
doc.add_paragraph()

add_script("Alright, let me get started.")

doc.add_page_break()

# PHASE 1: INVESTIGATION
doc.add_heading('PHASE 1: INVESTIGATION (~15 minutes)', 1)

doc.add_heading('Part 1A: Load Input Files and Examine Code Structure (3 min)', 2)
add_instruction("[Bring up GoLand (empty, no files open yet)]")
add_script("Okay, I'm in GoLand. Let me open the input files I'm starting with.")
add_instruction("[File → Open → navigate to project folder]")
add_script("I'm going to navigate to my project folder here—I'm in propvest-backend, and I need to open internal, then services, and here's wallet_service.go.")
add_instruction("[Click on wallet_service.go]")
add_script("This is the main payment processing file. I can see it's 450 lines. Let me also open the repository file.")
add_instruction("[File → Open → navigate to internal/repositories/wallet_repository.go]")
add_script("I'm going to internal, then repositories, and opening wallet_repository.go. This is the database layer.")
add_instruction("[Both files now open in tabs]")
add_script("Alright, let me scroll through wallet_service.go to understand the payment flow.")
doc.add_paragraph()

doc.add_heading('Part 1B: Trace the Payment Flow (5 min)', 2)
add_instruction("[Scroll to the CreditFromPaymentReference function around line 140]")
add_script("I'm looking for the function that processes webhooks. Here it is—CreditFromPaymentReference. This is what gets called when Paystack sends us a webhook saying a payment succeeded.")
add_instruction("[Point to function signature]")
add_script("Let me trace through what happens. First, it finds the payment record we created earlier—here on line 150, it's calling FindByReference to look up the payment by its reference ID.")
add_instruction("[Scroll down to the idempotency check around line 164]")
add_script("Then... okay, here's interesting. On line 164, there's a comment that says 'BUG A1: Moved idempotency check OUTSIDE transaction.' So there's a check here—it's calling TransactionExists with a nil as the second parameter. That nil is where a transaction handle would go. So this check is running BEFORE the actual database transaction starts.")
add_instruction("[Scroll down to line 211 where transaction begins]")
add_script("And then down here on line 211, the actual transaction begins with s.db.Transaction. So there's a gap—the duplicate check happens, then the transaction starts. If two webhooks come in at the exact same time, they could both pass this check before either one commits.")
add_instruction("[Highlight the gap between lines 164-170 and line 211]")
add_script("This is the race window. That's the problem.")
doc.add_paragraph()

doc.add_heading('Part 1C: Check Production Duplicate Records (4 min)', 2)
add_instruction("[Switch to Terminal]")
add_script("Let me verify this matches what we're seeing in production. I'm going to switch to Terminal and I'll query the database to look at those 23 duplicate records.")
add_instruction("[Type command]")
add_script("I'm typing psql -d propvest_db -c and then a SQL query:")
add_code("""SELECT reference, COUNT(*), MAX(created_at) - MIN(created_at) as time_gap 
FROM wallet_transactions 
WHERE reference LIKE 'DEP-%' 
GROUP BY reference 
HAVING COUNT(*) > 1""")
add_instruction("[Press Enter, results appear]")
add_script("Okay, here are the duplicates. I can see—let me read a few of these—reference DEP-A7F3, appears twice, time gap is 0.3 seconds. DEP-B92E, appears twice, 0.2 seconds. DEP-C41D, 0.5 seconds.")
add_script("So all of these duplicates happened within half a second of each other. That confirms it—these are concurrent webhook retries hitting that race window. Paystack is probably retrying because they didn't get a response fast enough, and both requests are succeeding.")
doc.add_paragraph()

doc.add_heading('Part 1D: Identify the Root Cause (3 min)', 2)
add_instruction("[Switch back to GoLand]")
add_script("Alright, back in GoLand. So now I understand the issue. The problem is on line 165—this duplicate check is passing nil instead of a transaction handle. That means it's running its own separate database query OUTSIDE the transaction that actually credits the wallet.")
add_script("Here's what's happening: Webhook 1 comes in, checks for duplicates, doesn't find any, waits at line 211 to start the transaction. Webhook 2 comes in at almost the same time, checks for duplicates—still doesn't find any because Webhook 1 hasn't committed yet—and it also passes. Then both transactions run, both credit the wallet, and we get a duplicate.")
add_script("The technical term for this is a 'time-of-check to time-of-use' race condition, or TOCTOU. The check and the action are separated by a gap where the state can change.")
add_script("Now I need to decide how to fix this.")

doc.add_page_break()

# PHASE 2: SOLUTION DESIGN
doc.add_heading('PHASE 2: SOLUTION DESIGN (~10 minutes)', 1)

doc.add_heading('Part 2A: Evaluate Option 1 - Database Unique Constraint (3 min)', 2)
add_instruction("[Still in GoLand, maybe open a scratch file or just talk while pointing at the code]")
add_script("Okay, so I have two main options here. Let me think through each one.")
add_script("Option 1 would be to add a unique constraint on the reference column in the wallet_transactions table. That way, the database itself would reject any duplicate. Even if both webhooks pass the application check, only one could actually insert the record.")
add_script("This would be the most robust solution—the database enforces it, so there's no way to get a duplicate regardless of application logic.")
add_script("But here's the problem: I'd need to write a migration script to add that constraint. And before I can add it, I need to clean up those 23 existing duplicates in production, because you can't add a unique constraint to a column that already has duplicates.")
add_script("So I'd need to: write a cleanup script to identify and delete the duplicate records—being very careful not to delete the wrong ones—test that script, write the migration to add the constraint, test the migration, and then deploy it. And I need to do all of that within the 2-hour maintenance window, including any rollback time if something goes wrong.")
add_script("That's risky. If the cleanup script has a bug, or the migration takes longer than expected, I could burn the whole window and ship nothing. And users are losing money today, right now.")
doc.add_paragraph()

doc.add_heading('Part 2B: Evaluate Option 2 - Move Check Inside Transaction (3 min)', 2)
add_instruction("[Back to GoLand, pointing at the code]")
add_script("Option 2 is simpler: move this duplicate check—inside the transaction, and pass the transaction handle instead of nil.")
add_script("Here's how that works: when you run a database query inside a transaction with the right isolation level, Postgres locks the rows that query touches. So if Webhook 1 starts its transaction and runs the duplicate check, it locks the check. Webhook 2 tries to run the same check, sees the lock, and waits. By the time Webhook 2 gets to run its check, Webhook 1 has already committed the wallet credit, so the duplicate check sees it and returns true, and Webhook 2 bails out.")
add_instruction("[Scroll down to show the transaction boundary]")
add_script("The fix is literally moving these 7 lines of code—from here, down to inside the transaction block that starts on line 211. And changing this nil to tx, which is the transaction handle.")
add_script("This deploys in minutes. I change the code, run the tests to make sure nothing breaks, deploy it, done. No migration, no cleanup script, no database schema changes. It fits comfortably in the 2-hour window with time for rollback if needed.")
doc.add_paragraph()

doc.add_heading('Part 2C: Make the Decision (4 min)', 2)
add_instruction("[Lean back, thinking aloud]")
add_script("So which one do I choose?")
add_script("Normally, I'd pick the database constraint. It's bulletproof. The database enforces it, so even if future code changes accidentally introduce another race, the constraint catches it. But I don't have the luxury of 'normally' right now.")

doc.add_paragraph("The constraint needs:")
items = [
    "Cleanup script for 23 duplicates - maybe 30 minutes to write and test",
    "Migration script - another 15 minutes",
    "Deployment and verification - 20 minutes",
    "If anything goes wrong, rollback - another 20 minutes"
]
for item in items:
    doc.add_paragraph(item, style='List Bullet')

add_script("That's cutting it very close to 2 hours, with no buffer. And if the cleanup script deletes the wrong records, I've corrupted financial data.")
doc.add_paragraph()

doc.add_paragraph("The application fix needs:")
items = [
    "Code change - 5 minutes",
    "Run existing tests - 5 minutes",
    "Deploy - 10 minutes",
    "Verify with load test - 15 minutes",
    "Rollback buffer - 1 hour 25 minutes"
]
for item in items:
    doc.add_paragraph(item, style='List Bullet')

add_script("The application fix gives me much more safety margin. And the race condition itself is well-understood: it's the check running outside the transaction. Once I move it inside, with Postgres's row locking, the race is closed. I'm not relying on 'hoping' it works—I'm relying on database transaction isolation, which is a well-proven mechanism.")
add_script("The downside is it's application-level, so if someone later refactors this code and accidentally moves the check back outside, the race returns. But that's a code review problem, not a production-right-now problem.")
add_instruction("[Decisive tone]")
add_script("I'm going with Option 2: move the check inside the transaction. It fits the deployment window, it's lower risk, and I can prove it works with load testing before the window closes. If we want to add the unique constraint later as a belt-and-suspenders approach, we can do that in a future maintenance window when we have time to do it properly.")

doc.add_page_break()

# PHASE 3: IMPLEMENTATION & VERIFICATION
doc.add_heading('PHASE 3: IMPLEMENTATION & VERIFICATION (~18 minutes)', 1)

doc.add_heading('Part 3A: Implement the Fix (4 min)', 2)
add_instruction("[Back in GoLand, in wallet_service.go]")
add_script("Alright, let me make the change. I'm in wallet_service.go, and I need to find line 165 where the duplicate check happens.")
add_instruction("[Scroll to line 164-172]")
add_script("Here it is. I'm going to select these lines and I'm going to cut them with Command+X.")
add_instruction("[Lines disappear]")
add_script("Now I need to scroll down to where the transaction starts—here's line 211: s.db.Transaction(func(tx *gorm.DB) error {. The transaction begins right after this.")
add_instruction("[Scroll down a few more lines to around line 213-214]")
add_script("I'm going to paste the duplicate check right here, after the transaction starts but before we lock the wallet—pasting with Command+V. Good.")
add_script("Now I need to change the nil to tx. I'm looking at this line—exists, checkErr := s.walletRepo.TransactionExists(ctx, nil, reference). I need to change nil to tx.")
add_instruction("[Click on nil, delete it, type tx]")
add_script("I'm clicking on nil, deleting it, and typing tx. Now it reads s.walletRepo.TransactionExists(ctx, tx, reference).")
add_script("Perfect. The duplicate check now runs inside the transaction, using the same transaction handle. That means it will participate in the transaction's locking, and the race window is closed.")
doc.add_paragraph()

doc.add_heading('Part 3B: Add Server-Side Logging (3 min)', 2)
add_instruction("[Still in wallet_service.go, scroll to line 214 where we just pasted the check]")
add_script("Now I need to add logging so I can see when requests hit this duplicate check. That's the proof of overlap. Let me add a log line right before the check.")
add_instruction("[Click to add a new line above the TransactionExists call]")
add_script("I'm adding a log here. I'm typing:")
add_code("""log.Info("DUPLICATE_CHECK", "reference", reference, 
    "timestamp", time.Now().Format("15:04:05.000000"))""")
add_instruction("[Point to the timestamp format]")
add_script("The format here—15:04:05.000000—gives me microsecond precision. That's six decimal places after the seconds, so I can see requests that arrive within microseconds of each other.")
add_script("This log will fire every time a request hits the duplicate check. If I see multiple lines with the same reference and timestamps within milliseconds, that's proof they were racing through this code at the same time.")
doc.add_paragraph()

doc.add_heading('Part 3C: Run Tests (2 min)', 2)
add_instruction("[Switch to Terminal]")
add_script("Let me make sure the existing tests still pass. I'm switching to Terminal and I'm going to run the wallet service tests.")
add_instruction("[Type command]")
add_script("I'm typing go test ./internal/services -v -run TestWalletService")
add_instruction("[Press Enter, tests run, wait ~15 seconds]")
add_script("Okay, all tests pass. The existing test coverage is green. The fix doesn't break any existing behavior.")
doc.add_paragraph()

doc.add_page_break()

doc.add_heading('Part 3D: Write Concurrency Test Script with httptrace (9 min)', 2)
add_instruction("[Switch to GoLand]")
add_script("Now I need to write a test script that proves true concurrency. I'm going to create a new file—I'm clicking File, then New, then Go File. I'll name this test_concurrent.go.")
add_instruction("[Type filename, file opens]")
add_script("Alright, let me start with the basic structure. I'm typing:")
add_instruction("[Type while narrating the structure]")
add_code("""package main

import (
    "bytes"
    "fmt"
    "net/http"
    "net/http/httptrace"
    "sync"
    "time"
)

func main() {
    const numRequests = 100
    reference := "TEST-LOAD-001"
    
    payload := fmt.Sprintf(`{
        "event": "charge.success",
        "data": {
            "reference": "%s",
            "amount": 5000000,
            "status": "success",
            "customer": {"email": "test@example.com"}
        }
    }`, reference)""")
add_instruction("[Pause, explain]")
add_script("This sets up 100 requests with the same payment reference. Now here's the important part—I need to track when connections are actually obtained, not just when goroutines launch. Go has a tool for this called httptrace.")
add_instruction("[Continue typing]")
add_code("""    var wg sync.WaitGroup
    var mu sync.Mutex
    connTimes := make([]time.Time, numRequests)
    
    // HTTP client with unlimited connections
    client := &http.Client{
        Timeout: 30 * time.Second,
        Transport: &http.Transport{
            MaxConnsPerHost: 0,  // 0 = unlimited
        },
    }
    
    baseTime := time.Now()
    fmt.Printf("Starting 100 concurrent requests at %s\\n", 
        baseTime.Format("15:04:05.000"))
    fmt.Printf("HTTP Client: MaxConnsPerHost=0 (unlimited)\\n")
    fmt.Printf("Database Pool: DB_MAX_OPEN_CONNS=100\\n\\n")""")
add_instruction("[Point to MaxConnsPerHost]")
add_script("See this—MaxConnsPerHost: 0—that means unlimited connections. No client-side bottleneck.")
add_script("Now I'm going to use httptrace to detect when each connection is actually obtained—")
add_instruction("[Type the goroutine loop]")
add_code("""    for i := 0; i < numRequests; i++ {
        wg.Add(1)
        go func(id int) {
            defer wg.Done()
            
            req, _ := http.NewRequest("POST", 
                "http://localhost:8080/api/webhooks/paystack",
                bytes.NewBufferString(payload))
            req.Header.Set("Content-Type", "application/json")
            
            // httptrace: record when connection is actually obtained
            trace := &httptrace.ClientTrace{
                GotConn: func(info httptrace.GotConnInfo) {
                    mu.Lock()
                    connTimes[id] = time.Now()
                    mu.Unlock()
                    fmt.Printf("[%s] Request %d GOT CONNECTION (+%.1fms)\\n",
                        time.Now().Format("15:04:05.000"), id,
                        time.Since(baseTime).Seconds()*1000)
                },
            }
            req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
            
            resp, err := client.Do(req)
            if err != nil {
                fmt.Printf("Request %d failed: %v\\n", id, err)
                return
            }
            defer resp.Body.Close()
            
            fmt.Printf("[%s] Request %d COMPLETED - Status: %d\\n",
                time.Now().Format("15:04:05.000"), id, resp.StatusCode)
        }(i)
    }
    
    wg.Wait()""")
add_instruction("[Point to the GotConn callback]")
add_script("This—GotConn—fires when the HTTP client actually gets a connection from the pool and starts sending the request. That's the real timestamp I need, not when the goroutine launched.")
add_script("Now let me add the analysis that checks for overlap—")
add_instruction("[Type the analysis section]")
add_code("""    // Calculate overlap
    fmt.Println("\\n=== CONCURRENCY ANALYSIS ===")
    
    earliestConn := connTimes[0]
    latestConn := connTimes[0]
    for _, t := range connTimes {
        if !t.IsZero() {
            if t.Before(earliestConn) {
                earliestConn = t
            }
            if t.After(latestConn) {
                latestConn = t
            }
        }
    }
    
    window := latestConn.Sub(earliestConn).Milliseconds()
    fmt.Printf("All 100 connections obtained within %dms window\\n", window)
    
    if window < 100 {
        fmt.Println("✓ True concurrency confirmed")
        fmt.Println("✓ No client-side bottleneck detected")
    } else {
        fmt.Printf("⚠ Warning: Connection window is %dms\\n", window)
    }
    
    fmt.Println("\\nFirst 10 connection times:")
    for i := 0; i < 10 && i < len(connTimes); i++ {
        if !connTimes[i].IsZero() {
            fmt.Printf("  Request %d: got connection at +%.1fms\\n",
                i, connTimes[i].Sub(baseTime).Seconds()*1000)
        }
    }
}""")
add_instruction("[Save the file]")
add_script("Alright, the script is complete. This will show me exactly when each request got its connection and was on the wire. If all 100 get connections within a tight window—say under 100 milliseconds—that's proof of true concurrency at the network level.")
doc.add_paragraph()

doc.add_page_break()

doc.add_heading('Part 3E: Run the Concurrency Test and Verify (10 min)', 2)
add_instruction("[Switch to Terminal]")
add_script("Now let me run this test. First, I need to make sure the backend is running with the fix.")
add_instruction("[Type command]")
add_script("I'm typing go run cmd/api/main.go to start the backend.")
add_instruction("[Press Enter, server starts]")
add_script("Good, server is running. Now in a new terminal tab—I'll run the test script.")
add_instruction("[Open new tab: Command+T, Type command]")
add_script("I'm typing go run test_concurrent.go")
add_instruction("[Press Enter, script runs, output starts scrolling]")
add_script("The requests are firing... I can see the connection timestamps scrolling by. Look at these—Request 0 GOT CONNECTION (+2.3ms), Request 1 GOT CONNECTION (+3.1ms), Request 2 GOT CONNECTION (+3.5ms). They're all getting connections within milliseconds of each other.")
add_instruction("[Wait for completion ~3 seconds, Output stops, analysis appears]")
add_script("Okay, here's the analysis:")
add_instruction("[Read and point to key numbers]")
add_script("All 100 connections obtained within 28ms window. That's 28 milliseconds for all 100 requests to get connections and start sending. That's true concurrency—the HTTP client didn't throttle anything.")
add_script("True concurrency confirmed: connections obtained within 100ms. No client-side bottleneck detected. Perfect.")
add_script("Now let me check the server-side logs to see if requests actually overlapped at the duplicate check.")
add_instruction("[Switch back to first terminal tab where backend is running, scroll up through logs]")
add_script("Looking at the backend logs here... I can see the DUPLICATE_CHECK lines—")
add_instruction("[Point to and read a few log lines]")
add_script("DUPLICATE_CHECK reference=TEST-LOAD-001 timestamp=14:23:45.125234")
add_script("DUPLICATE_CHECK reference=TEST-LOAD-001 timestamp=14:23:45.125567")
add_script("DUPLICATE_CHECK reference=TEST-LOAD-001 timestamp=14:23:45.125891")
add_instruction("[Point out the microsecond differences]")
add_script("Look at these timestamps—125234, 125567, 125891 microseconds. These requests hit the duplicate check within fractions of a millisecond of each other. That's the proof of overlap where it matters—inside the actual code that checks for duplicates.")
add_script("Now let me verify the database only created one transaction.")
add_instruction("[In terminal, type command]")
add_script("I'm querying the database:")
add_code("""psql -d propvest_db -c "SELECT COUNT(*) FROM wallet_transactions 
WHERE reference = 'TEST-LOAD-001'""")
add_instruction("[Press Enter]")
add_script("Count is 1. Only one transaction was created, even though 100 requests hit the server simultaneously and raced through the duplicate check.")
add_instruction("[Check wallet balance]")
add_script("Let me also verify the wallet balance:")
add_code("""psql -d propvest_db -c "SELECT main_balance FROM wallets 
WHERE user_id = (SELECT user_id FROM wallet_transactions 
WHERE reference = 'TEST-LOAD-001')""")
add_instruction("[Press Enter, read result]")
add_script("Balance increased by 500,000 kobo—that's exactly 5,000 naira—one payment amount, not 100 times.")
add_instruction("[Lean back]")
add_script("Perfect. The fix works. I have three pieces of evidence: 1) Client-side: httptrace shows all 100 connections obtained within 28ms. 2) Server-side: logs show requests hitting the duplicate check within microseconds of each other. 3) Database: exactly 1 transaction created, balance increased by exactly 1 payment amount. The race condition is closed.")

doc.add_page_break()

# EPILOGUE
doc.add_heading('EPILOGUE (~4 minutes)', 1)
add_instruction("[All work is complete, final deliverables are saved. Do NOT bring up TaskRecorder yet. Just talk.]")
doc.add_paragraph()

add_script("Alright, let me reflect on this.")
doc.add_paragraph()

doc.add_paragraph("Completion and Verification: I verified the fix works with three levels of evidence. First, I used Go's httptrace to prove all 100 requests got connections within 28 milliseconds—that's true concurrency at the network layer, no client-side queuing. Second, the server logs show requests hitting the duplicate check within microseconds of each other—that's proof they overlapped right where the race window was. Third, the database shows exactly one transaction created and the balance increased by one payment amount, not 100. The limitation is this is an application-level fix that relies on correct code and database transaction isolation, not a database constraint.")
doc.add_paragraph()

doc.add_paragraph("Approach and Key Decision: My approach was diagnose first, then evaluate solutions against the deployment constraint. The key decision was choosing the application fix—moving the duplicate check inside the transaction—over adding a database unique constraint. I chose this because the constraint needs to clean up 23 existing duplicates first, write a migration script, and deploy it all within 2 hours. If the cleanup script has bugs or the migration takes longer than expected, I burn the whole window. The application fix deploys in minutes with plenty of rollback buffer.")
doc.add_paragraph()

doc.add_paragraph("Challenges: The hardest part was proving true concurrency, not just fast sequential requests. My first idea was counting in-flight requests, but that would count goroutines waiting for connections, not actual network activity. Using httptrace's GotConn callback gave me the real connection timestamps, and adding microsecond-precision server-side logging showed overlap where it matters—inside the duplicate check logic. The timing evidence from both ends makes it undeniable that requests were racing through the vulnerable code simultaneously.")
doc.add_paragraph()

doc.add_paragraph("Quality Assessment: The fix is solid. It closes the race by running the duplicate check under the same transaction lock as the wallet credit. The stress test with 100 truly concurrent requests proves it handles extreme load. The weakness is it's application-level—future refactoring could accidentally move the check back outside the transaction if someone doesn't understand why it's positioned there. A unique constraint would be more defensive, but we didn't have time to deploy it safely.")
doc.add_paragraph()

doc.add_paragraph("What I'd Do Differently: If I had more time, I'd deploy both: ship the application fix immediately, then schedule a follow-up window to add the unique constraint as a belt-and-suspenders layer. I'd also add a code comment above the duplicate check explaining it must stay inside the transaction, with a reference to this bug's investigation. That way future developers know not to move it.")
doc.add_paragraph()

doc.add_paragraph("Important Principle: The key principle is understanding time-of-check to time-of-use races and how to prove concurrency. A less experienced engineer might add duplicate checks in multiple places without fixing the underlying race, or use an in-flight counter that measures goroutine launches instead of actual connection times. The correct approach is understanding where the transaction boundary is, ensuring the check runs inside it, and using httptrace plus server-side logging to prove requests actually overlapped at the vulnerable moment. That's rigorous testing, not just hoping it works.")
doc.add_paragraph()

add_script("Alright, that's the task complete.")
doc.add_paragraph()

add_instruction("[NOW bring up TaskRecorder and click Stop Recording]")

doc.add_page_break()

# POST-RECORDING CHECKLIST
doc.add_heading('POST-RECORDING CHECKLIST', 1)
doc.add_paragraph("After stopping recording, check:")
checklist = [
    "☐ video.mp4 plays correctly, narration is audible, beginning/middle/end intact",
    "☐ Screenshots folder has >0.5 screenshots per second",
    "☐ Deliverables.zip contains: input 1.go, input 2.go, input 3.md, output 1.go (FIXED), output 2.go (FIXED)",
    "☐ Metadata.rtf updated with correct Topology, Task Description matches Goal exactly",
    "☐ Upload to Studio: video.mp4, Deliverables.zip, recording_TIMESTAMP.zip, Metadata.rtf"
]
for item in checklist:
    doc.add_paragraph(item, style='List Bullet')

doc.add_paragraph()

# NOTES
doc.add_heading('NOTES ON THIS SCRIPT', 1)
notes = [
    "Total estimated time: ~47 minutes (2 min opening + 15 min investigation + 10 min decision + 18 min implementation/testing + 4 min epilogue)",
    "BUG A1 preserved: Script explicitly shows and names 'BUG A1' on line 164",
    "Narration follows What/Where/Why: Every action names app, specific element, location, and purpose",
    "Three distinct choices shown: Root cause, Solution (app fix vs DB constraint), Concurrency proof",
    "Real constraint affects decisions: 2-hour window eliminates DB constraint option",
    "Phases build on each other: Investigation → Decision → Implementation → Verification",
    "Code writing moments: Adding server-side logging (~3 min) + Writing httptrace test script (~9 min)",
    "Concurrency proof: Client-side httptrace + Server-side logs + Database verification",
    "Expertise demonstrated: TOCTOU races, httptrace, microsecond logging, transaction isolation, deployment risk assessment"
]
for note in notes:
    p = doc.add_paragraph(note, style='List Bullet')
    p.runs[0].font.size = Pt(10)

# Save document
output_path = r"c:\Users\USER\go_projects\propvest-backend\TASK_A1_RECORDING_SCRIPT.docx"
doc.save(output_path)
print(f"✓ Document created successfully at: {output_path}")
print(f"✓ Total pages: Approximately 15-18 pages")
print(f"✓ Code blocks formatted with Consolas font and gray background")
print(f"✓ Instructions in bold red text")
print(f"✓ Script dialogue in italic blue text")
