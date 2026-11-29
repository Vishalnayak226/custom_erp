package engines

// Item 323.7 (asks 323 and 331, decision D4): legal entities stay apart.
//
// Planning and the stock-request sourcing never pair two locations of
// different legal entities. A transfer someone raises by hand between two
// entities is allowed and listed on Planning (the readiness check's
// cross_entity issue) while the setting says Warn - the default - and refused
// when it says Refuse. Refuse is meant for when intercompany stock moves
// (323.8) exist. A location with no legal entity pairs with anything: the
// readiness check lists it instead.

import (
	"custom_erp/db"
	"fmt"
	"strings"
)

// crossesEntities says whether a move between a and b crosses legal entities:
// both are known and they differ.
func crossesEntities(a, b *requestLocation) bool {
	return a != nil && b != nil && a.LegalEntity != "" && b.LegalEntity != "" && !strings.EqualFold(a.LegalEntity, b.LegalEntity)
}

// validateCrossEntityTransfer refuses a transfer between two entities when
// the client has said so.
func validateCrossEntityTransfer(tenantID, from, to string) error {
	if from == "" || to == "" || GetSettingString(tenantID, CrossEntityTransferSetting) != crossEntityTransferRefuse {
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
	if crossesEntities(f, t) {
		return &ValidationError{Code: "STOCKT-0111", SubFor: "To location", Message: fmt.Sprintf(
			"%s belongs to %s and %s to %s - stock does not move between legal entities by transfer", f.label(), f.LegalEntity, t.label(), t.LegalEntity)}
	}
	return nil
}
