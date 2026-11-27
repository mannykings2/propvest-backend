package services

import (
	"testing"
	"time"
)

// The schedule is a disclosure, so its maths has to hold for every input: the
// rows must sum to exactly the outstanding balance, and due dates must stay in
// the month they claim even at month ends.

func TestBuildInstalmentSchedule_SumsToBalance(t *testing.T) {
	start := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)

	balances := []int64{1, 7, 12, 999, 100_000, 12_400_000_00 / 4, 80_000_000_00}
	months := []int{1, 2, 3, 6, 12, 18, 24, 36}

	for _, balance := range balances {
		for _, m := range months {
			rows := buildInstalmentSchedule(balance, m, start)

			// One row per month — except when the balance has fewer kobo than the
			// plan has months, where a ₦0 due date is skipped instead of
			// scheduled, so there is one row per kobo.
			wantRows := m
			if balance < int64(m) {
				wantRows = int(balance)
			}
			if len(rows) != wantRows {
				t.Fatalf("balance=%d months=%d: got %d rows, want %d", balance, m, len(rows), wantRows)
			}

			var sum int64
			for i, r := range rows {
				if r.Seq != i+1 {
					t.Fatalf("balance=%d months=%d: row %d has seq %d", balance, m, i, r.Seq)
				}
				if r.AmountKobo <= 0 {
					t.Fatalf("balance=%d months=%d: row %d has non-positive amount %d", balance, m, i, r.AmountKobo)
				}
				sum += r.AmountKobo
			}
			if sum != balance {
				t.Fatalf("balance=%d months=%d: schedule sums to %d", balance, m, sum)
			}
		}
	}
}

func TestBuildInstalmentSchedule_SpreadsRemainderOnEarliestRows(t *testing.T) {
	// 10,000 over 12 months: 833 each leaves 4 kobo, so the first 4 rows carry
	// 834 and the rest 833. No row drifts by more than one kobo from another.
	rows := buildInstalmentSchedule(10_000, 12, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if len(rows) != 12 {
		t.Fatalf("got %d rows, want 12", len(rows))
	}
	for i, r := range rows {
		want := int64(833)
		if i < 4 {
			want = 834
		}
		if r.AmountKobo != want {
			t.Errorf("row %d: amount %d, want %d", i+1, r.AmountKobo, want)
		}
	}
}

func TestBuildInstalmentSchedule_MonthlyMilestones(t *testing.T) {
	rows := buildInstalmentSchedule(6_000, 3, time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC))
	want := []string{"2026-04-30", "2026-05-31", "2026-06-30"}
	for i, r := range rows {
		if got := r.DueDate.Format("2006-01-02"); got != want[i] {
			t.Errorf("row %d due %s, want %s", i+1, got, want[i])
		}
	}
}

func TestAddMonthsClamped(t *testing.T) {
	cases := []struct {
		start time.Time
		n     int
		want  string
	}{
		// 31 Jan + 1 month must not normalise into March.
		{time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), 1, "2026-02-28"},
		{time.Date(2028, 1, 31, 0, 0, 0, 0, time.UTC), 1, "2028-02-29"}, // leap year
		{time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), 1, "2027-01-15"},
		{time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC), 13, "2027-06-30"},
		{time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), 12, "2027-03-05"},
	}
	for _, c := range cases {
		if got := addMonthsClamped(c.start, c.n).Format("2006-01-02"); got != c.want {
			t.Errorf("addMonthsClamped(%s, %d) = %s, want %s",
				c.start.Format("2006-01-02"), c.n, got, c.want)
		}
	}
}

func TestBuildInstalmentSchedule_NoRowsWhenNothingIsOwed(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if rows := buildInstalmentSchedule(0, 12, start); rows != nil {
		t.Errorf("zero balance: got %d rows, want none", len(rows))
	}
	if rows := buildInstalmentSchedule(1_000, 0, start); rows != nil {
		t.Errorf("zero months: got %d rows, want none", len(rows))
	}
}
