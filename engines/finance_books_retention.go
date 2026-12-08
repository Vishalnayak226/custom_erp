package engines

import (
	"fmt"

	"wholeops_erp/db"
)

// Item 340.21 (Companies Act 2013 s.128(5)): the books of account and the
// vouchers behind them are kept for eight years after the end of their
// financial year. Most of that already holds: the ledger cannot be deleted or
// changed (gl_postings_guard, control C11), a posted voucher cannot be deleted
// (C6), an attachment is only ever hidden, never removed from storage, and the
// audit trail has its own floor (C14). What was left is the retention table
// (data_retention.go): an admin could add a rule that clears a field on a
// voucher, or purges one, sooner. A rule on a books record is now refused
// below the floor, and the hourly sweep reads an older, shorter row as the
// floor. A client's own data reset and the removal of a client who has left
// stay as they are: both are operator-run with a second admin's approval.

// BooksMinRetentionDays is the floor in days from the day a record was made,
// which is what a retention rule counts from. Eight years after the end of
// the financial year is at most eight years and twelve months after the
// record: 2,922 days (two leap days) plus 366.
const BooksMinRetentionDays = AuditLogMinRetentionDays + 366

// booksRecordTypes are the ledger tables, attachments and the vouchers and
// registers the books are built from. A doctype not listed here still counts
// once the ledger names it (isBooksRecord).
var booksRecordTypes = map[string]bool{
	"gl_postings": true, "stored_value_ledger": true, "document_attachments": true,
	"SalesInvoice": true, "POSCart": true, "POSInvoice": true, "SalesReturn": true,
	"CreditNote": true, "DebitNote": true, "RefundRequest": true, "ExchangeCredit": true,
	"VendorInvoice": true, "VendorCreditNote": true, "PurchaseReturn": true, "GRN": true,
	"LandedCostVoucher": true, "JournalVoucher": true, "GLPost": true, "SetOffVoucher": true,
	"ExpenseClaim": true, "StaffAdvance": true, "VendorAdvance": true, "CustomerWriteOff": true, "TallyOpening": true,
	"TDSDeposit": true, "TDSCertificate": true, "Gstr2bLine": true, "IRNCancellation": true,
	"MarketplaceSettlement": true, "AcquirerSettlement": true, "BankStatementLine": true,
	"CardStatementLine": true, "POSCashMovement": true, "POSSession": true,
	"IntercompanyTransaction": true, "TradeChargeEntry": true, "Asset": true,
	"DeferredRevenueSchedule": true, "PrepaidExpenseSchedule": true, "PaymentProposal": true,
	"ProjectRevenueEntry": true, "DocumentEditHistory": true,
}

// isBooksRecord reports whether a retention record type is part of the books:
// listed above, or a document type the ledger has postings for.
func isBooksRecord(schema, recordType string) bool {
	if booksRecordTypes[recordType] {
		return true
	}
	var posted bool
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s.gl_postings WHERE document_type = $1)`, schema), recordType).Scan(&posted)
	return posted
}

// booksRuleLongEnough compares in the rule's own unit, so 9 years or 108
// months pass although 365-day years make 9 years 3,285 days.
func booksRuleLongEnough(n int, unit string) bool {
	switch unit {
	case "years":
		return n >= 9
	case "months":
		return n >= 108
	}
	return n >= BooksMinRetentionDays
}

// checkBooksRetention refuses a rule that would clear, purge or anonymise a
// books record inside the floor. Keep for 0 on a clear-field rule is "off"
// and passes; 0 on a purge or anonymise rule means "no wait" and does not.
func checkBooksRetention(schema string, p RetentionPolicy) error {
	if !isBooksRecord(schema, p.RecordType) {
		return nil
	}
	if (p.KeepFor == 0 && p.ThenAction == "clear field") || (p.KeepFor > 0 && booksRuleLongEnough(p.KeepFor, p.KeepUnit)) {
		return nil
	}
	return &ValidationError{Code: "SEC-1702", Message: "Books are kept 8 years after their year ends. Set at least 9 years."}
}

// booksClearingDays is the days the sweep waits before clearing a field on a
// record type: a books record never goes below the floor, whatever an older
// row says.
func booksClearingDays(schema, recordType string, days int) int {
	if days > 0 && days < BooksMinRetentionDays && isBooksRecord(schema, recordType) {
		return BooksMinRetentionDays
	}
	return days
}
