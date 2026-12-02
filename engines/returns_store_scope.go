package engines

import (
	"errors"
	"fmt"
	"strings"
)

// Item 370.21: a return or refund is decided only at one of the user's
// stores. The 370.3 store-scope walk on 0.34.0 found a Store Manager approving
// another store's return; reject, receive, QC, reverse pickup and the refund
// steps had no store check either. The rule is the transfer one (193.3,
// transfer_store_scope.go): Super Admin / full-access roles, a role whose
// template grants global location scope and "All stores" users pass; anyone
// else needs one of the return's stores - its return_location, or the store
// that took a centralised return (collected_at, 77.8), which lists it
// (store_view.go) and pays its cash. A refund is judged at its return's stores.
//
// It is checked at the HTTP steps (handlers_returns.go) as the signed-in user.
// The engine's own callers - the till exchange and bill cancel (at the till's
// store, already checked at checkout), a marketplace return and the synthetic
// tenant - pass a name, not a signed-in user, and are unchanged.
//
// Also unchanged: an empty user id, a user the system does not know (not a
// signed-in person), a return that names no store, and a return or refund
// that is not found (the step itself says so).

// CheckReturnStoreAccess refuses a step on a return ("approve", "receive", ...)
// at a store the user does not work at.
func CheckReturnStoreAccess(tenantID, userID, returnRequestID, what string) error {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	_, data, err := fetchReturnRequest(tenantID, returnRequestID)
	if err != nil {
		return nil // the step reports a missing return itself
	}
	return checkReturnStore(tenantID, userID, returnStores(data), what+" a return at")
}

// CheckRefundStoreAccess is the same rule for a refund, at its return's stores.
func CheckRefundStoreAccess(tenantID, userID, refundRequestID, what string) error {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	_, refund, err := fetchRefundRequest(tenantID, refundRequestID)
	if err != nil {
		return nil
	}
	_, ret, err := fetchReturnRequest(tenantID, strField(refund, "return_request_id"))
	if err != nil {
		return nil
	}
	return checkReturnStore(tenantID, userID, returnStores(ret), what+" a refund at")
}

// returnStores is where a return is booked, then the store that took it.
func returnStores(data map[string]interface{}) []string {
	return []string{strField(data, "return_location"), strField(data, "collected_at")}
}

func checkReturnStore(tenantID, userID string, stores []string, what string) error {
	if strings.TrimSpace(strings.Join(stores, "")) == "" {
		return nil
	}
	live, err := ResolveLiveUserState(tenantID, userID)
	if err != nil {
		if errors.Is(err, errUserNotActive) {
			return nil // not a signed-in person (a system actor)
		}
		return err // fail closed
	}
	return returnStoreDecision(live, stores, what)
}

// returnStoreDecision is the rule itself, on an already-resolved user: any one
// of the return's stores is enough.
func returnStoreDecision(live LiveUserState, stores []string, what string) error {
	if HasFullAccess(live.Role) || roleTemplateGrantsGlobalScope(live.Role, ScopeLocation) || live.Access.All {
		return nil
	}
	named := ""
	for _, s := range stores {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		if live.Access.Allows(s) {
			return nil
		}
		if named == "" {
			named = s
		}
	}
	if named == "" {
		return nil
	}
	return &ValidationError{Code: "STORE-0850", Message: fmt.Sprintf("You may not %s %s - it is not one of your stores.", what, named)}
}
