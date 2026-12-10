package engines

// Ask 495.22 (roadmap 482.2): a loyalty / store-credit OTP is used once, even
// when the same code is sent four times at once. Before the fix each caller
// read verified = false and set it with no condition, so all could pass.

import (
	"fmt"
	"sync"
	"testing"
	"wholeops_erp/db"
)

func TestLoyaltyOTPUsedOnceWhenConfirmsRace(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.loyalty_redemption_otp_challenges WHERE id LIKE 'T495-OTP-%%'`, schema))
	})
	// The window is a few milliseconds, so several rounds of eight.
	const rounds, n = 6, 8
	for r := 0; r < rounds; r++ {
		id := fmt.Sprintf("T495-OTP-%s-%d", fiUnique(), r)
		if _, err := db.DB.Exec(fmt.Sprintf(`
			INSERT INTO %s.loyalty_redemption_otp_challenges (id, customer_id, points, reference_id, initiated_by, otp_hash, expires_at)
			VALUES ($1, 'T495-CUST', 50, 'T495-REF', 'manager1', $2, NOW() + INTERVAL '5 minutes')`, schema), id, hashOTP("495495")); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make([]error, n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				_, _, _, _, errs[i] = verifyLoyaltyOTPChallenge("default", id, "495495")
			}(i)
		}
		close(start)
		wg.Wait()
		ok := 0
		for _, err := range errs {
			if err == nil {
				ok++
			}
		}
		if ok != 1 {
			t.Fatalf("round %d: %d of %d confirms with one code at once got through, want exactly 1 (errors: %v)", r+1, ok, n, errs)
		}
		// Used: a later try is refused.
		if _, _, _, _, err := verifyLoyaltyOTPChallenge("default", id, "495495"); err == nil {
			t.Fatalf("round %d: a used code was accepted again", r+1)
		}
	}
}
