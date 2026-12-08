package engines

// Item 323.7 (asks 323 and 331, decision D4): legal entities stay apart.
//
// Planning and the stock-request sourcing never pair two locations of
// different legal entities. A transfer someone raises by hand between two
// entities is allowed while the setting says Warn - the default - and listed on
// Planning (the readiness check's cross_entity issue); its receipts book an
// intercompany sale and purchase at cost (323.8, inventory_intercompany_stock.go),
// so both entities must be set up and Active. It is refused when the setting
// says Refuse. A location with no legal entity pairs with anything: the
// readiness check lists it instead.

import (
	"fmt"
	"strings"
	"wholeops_erp/db"
)

// crossesEntities says whether a move between a and b crosses legal entities:
// both are known and they differ.
func crossesEntities(a, b *requestLocation) bool {
	return a != nil && b != nil && a.LegalEntity != "" && b.LegalEntity != "" && !strings.EqualFold(a.LegalEntity, b.LegalEntity)
}

// validateCrossEntityTransfer refuses a transfer between two entities when
// the client has said so, or when its intercompany entry could not be booked.
func validateCrossEntityTransfer(tenantID, from, to string) error {
	if from == "" || to == "" {
		return nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return err
	}
	f, t := locs.get(from), locs.get(to)
	mv, err := resolveEntityMove(schema, f, t)
	if err != nil || !mv.crosses {
		return err
	}
	if GetSettingString(tenantID, CrossEntityTransferSetting) == crossEntityTransferRefuse {
		return &ValidationError{Code: "STOCKT-0111", SubFor: "To location", Message: fmt.Sprintf(
			"%s belongs to %s and %s to %s - stock does not move between legal entities by transfer", f.label(), f.LegalEntity, t.label(), t.LegalEntity)}
	}
	if mv.problem != "" {
		return &ValidationError{Code: "STOCKT-0111", SubFor: "To location", Message: mv.problem +
			" - stock moves between legal entities as an intercompany sale at cost, so both must be set up and Active"}
	}
	return nil
}
