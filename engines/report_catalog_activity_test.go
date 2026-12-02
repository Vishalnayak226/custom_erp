package engines

import "testing"

// 424.3: R9008 rows read in plain words - the action, the kind of record and
// its number, and a short remark - for the row shapes the audit log holds.
func TestDescribeActivityPlainWords(t *testing.T) {
	cases := []struct {
		action, status, details, entType, entID string
		want                                    activityLine
	}{
		{"CREATE_Item", "", `Created Document ID: I01053 with data: {"id": "I01053", "name": "Antique Tikka", "mrp": 2000}`, "", "",
			activityLine{record: "Item", action: "Created", doctype: "Item", docID: "I01053", remarks: "Antique Tikka"}},
		{"UPDATE_Item", "", `Fields changed: {"standard_cost": {"new": 95.24, "old": 100}} for Document ID: INSPECT-ITEM-1`, "", "",
			activityLine{record: "Item", action: "Changed", doctype: "Item", docID: "INSPECT-ITEM-1", remarks: "standard_cost: 100 → 95.24"}},
		{"UPDATE_POSCart", "", `Fields changed: {"status": {"new": "Paid", "old": "Open"}} for Document ID: POS-HO-1`, "POSCart", "POS-HO-1",
			activityLine{record: "POSCart", action: "Changed", doctype: "POS Cart", docID: "POS-HO-1", remarks: "status: Open → Paid"}},
		{"SENSITIVE_READ", "", "Vendor rows=26 fields=bank_account_number,bank_ifsc filter=limit=1000", "", "",
			activityLine{action: "Viewed protected data", doctype: "Vendor", remarks: "26 rows: bank account number, bank ifsc"}},
		{"LOGIN", "", "Password correct; awaiting TOTP code", "", "",
			activityLine{action: "Signed in", doctype: "Sign-in", remarks: "Password correct; awaiting TOTP code"}},
		{"AUTH", "SIGNED_OUT", "Signed out", "", "",
			activityLine{action: "Signed out", doctype: "Sign-in", remarks: "Signed out"}},
		{"APPROVAL_DECISION", "", "TransferOrder TO/HO/26-27/000006: Approved", "", "",
			activityLine{action: "Approved", doctype: "Transfer Order", docID: "TO/HO/26-27/000006", remarks: "TransferOrder TO/HO/26-27/000006: Approved"}},
		{"RECEIVE_TRANSFER_ORDER", "", `Receipt 1 of transfer order TO/HO/26-27/000006 at GUIDE-TS (now Received): [{"sku":"INSPECT-ITEM-1","received":6}]`, "", "",
			activityLine{action: "Receive transfer order", doctype: "Transfer Order", docID: "TO/HO/26-27/000006", remarks: "Receipt 1 of transfer order TO/HO/26-27/000006 at GUIDE-TS (now Received)"}},
		{"BATCH_REGISTER", "", "Registered batch B-261127-0001 of INSPECT-ITEM-1 (expiry -)", "", "",
			activityLine{action: "Batch register", doctype: "Batch", docID: "B-261127-0001", remarks: "Registered batch B-261127-0001 of INSPECT-ITEM-1 (expiry -)"}},
		{"CREATE_VENDOR_INVOICE_FROM_GRN", "", "Vendor bill VI-17957 made from GRN GRNHO00005/2627 for 600.00", "", "",
			activityLine{action: "Create vendor invoice from GRN", doctype: "Vendor Invoice", docID: "VI-17957", remarks: "Vendor bill VI-17957 made from GRN GRNHO00005/2627 for 600.00"}},
		{"ORDER_RELEASED_TO_FULFILLMENT", "", "Order SO-1793 released: 1 pick task(s) [TSK-1796]", "", "",
			activityLine{action: "Order released to fulfillment", doctype: "Sales Order", docID: "SO-1793", remarks: "Order SO-1793 released: 1 pick task(s)"}},
		{"POST_SALES_INVOICE", "", "Posted sales invoice SINV-1795 amount=598, AR recognized", "", "",
			activityLine{action: "Post sales invoice", doctype: "Sales Invoice", docID: "SINV-1795", remarks: "Posted sales invoice SINV-1795 amount=598, AR recognized"}},
		{"DATA_HEAL_RUN", "", "heal=discount-types fixed=17 typed=0", "", "",
			activityLine{action: "Data heal run", doctype: "Data Heal", remarks: "heal=discount-types fixed=17 typed=0"}},
	}
	for _, c := range cases {
		if got := describeActivity(c.action, c.status, c.details, c.entType, c.entID); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.action, got, c.want)
		}
	}
}
