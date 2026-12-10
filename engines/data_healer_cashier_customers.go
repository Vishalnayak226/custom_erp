package engines

import (
	"context"
	"fmt"
)

// The cashier-adds-customers heal (472.6, decided 2026-12-08). The till offers
// + New Customer for a mobile it does not know, but a client set up before
// 55.5a (2026-11-15) still has the seed's Cashier, which could only read
// customers (Stage 24 addendum), so the cashier's save was refused ("You do
// not have permission"). A newer client's Cashier comes from its role template
// (CRM at operate: add and edit). The heal lists the client's Cashier role
// while it still has the seed's read-only grant, and Run heal adds create -
// not edit or delete, as decided - through ChangeRoleGrants, so the change has
// its evidence row and audit line like any Roles save. A client that changed
// the Cashier's customer rights itself is left as it chose; Roles, or the
// Cashier's role-template plan, still give edit as well.

const healCashierCustomers = "cashier-adds-customers"

// cashierReadOnlyCustomerSQL finds the shipped Cashier role still on read-only customers.
const cashierReadOnlyCustomerSQL = `SELECT COUNT(*) FROM %s.role_permissions WHERE role = 'Cashier' AND doctype_name = 'Customer'
	AND allow_read AND NOT allow_create AND NOT allow_update AND NOT allow_delete`

func cashierCustomersHeal() healDef {
	return healDef{
		ID: healCashierCustomers, Item: "472.6", Title: "Cashiers add customers at the till", FieldLabel: "Becomes",
		Doctypes: []string{},
		ReadOnly: true,
		count: func(q healQuerier, schema string) (int, error) {
			var n int
			err := q.QueryRow(fmt.Sprintf(cashierReadOnlyCustomerSQL, schema)).Scan(&n)
			return n, err
		},
		records: func(q healQuerier, schema string, limit int) ([]HealRecord, error) {
			var n int
			if err := q.QueryRow(fmt.Sprintf(cashierReadOnlyCustomerSQL, schema)).Scan(&n); err != nil || n == 0 {
				return []HealRecord{}, err
			}
			return []HealRecord{{Doctype: "Role", ID: "Cashier", Label: "Cashier · Customers", Current: "See", Proposed: "See and add"}}, nil
		},
		check: func(r HealRecord, typed string) error {
			return &ValidationError{Code: "GLOBAL-0002", SubFor: "Becomes", Message: "This heal takes no typed value."}
		},
		apply: applyCashierCustomersHeal,
	}
}

func applyCashierCustomersHeal(q healQuerier, schema string, typed map[string]string) (fixed, typedUsed int, err error) {
	var n int
	if err := q.QueryRow(fmt.Sprintf(cashierReadOnlyCustomerSQL, schema)).Scan(&n); err != nil || n == 0 {
		return 0, 0, err
	}
	tenantID, err := tenantIDForSchema(schema)
	if err != nil {
		return 0, 0, err
	}
	res, err := ChangeRoleGrants(context.Background(), tenantID, RoleGrantChangeRequest{Role: "Cashier",
		Grants: []RoleGrantInput{{Doctype: "Customer", Read: true, Create: true}},
		Actor:  "data_healer", Reason: "Data Healer 472.6: cashiers add the customer at the till (+ New Customer); edit and delete stay off"})
	if err != nil {
		return 0, 0, err
	}
	if res.ChangeID == "" {
		return 0, 0, nil
	}
	return 1, 0, nil
}
