package engines

import (
	"fmt"
	"strings"
	"testing"
)

// 424.5: the store filter is the several-store picker (all stores, chosen
// stores, a region, a state - 389.5) on every catalog report whose rows say
// which store they belong to. The log lists the store filters that keep one
// store: a required store is the one store the report works out for, and a
// report whose rows carry no store cannot be cut by a list.
func TestReportStoreFiltersTakeAList(t *testing.T) {
	var single []string
	for _, d := range ListReportDefinitions() {
		for _, p := range d.Params {
			if !isReportStoreKey(p.Key) || p.Multi {
				continue
			}
			if strings.HasPrefix(d.ID, "cat-") && reportTakesStoreList(d) && !p.Required {
				t.Errorf("%s (%s): store filter %q takes one store", d.Number, d.ID, p.Key)
			}
			single = append(single, fmt.Sprintf("%s %s: %s required=%v rows-carry-store=%v", d.Number, d.ID, p.Key, p.Required, reportTakesStoreList(d)))
		}
	}
	t.Logf("%d store filters keep one store:\n%s", len(single), strings.Join(single, "\n"))
}
