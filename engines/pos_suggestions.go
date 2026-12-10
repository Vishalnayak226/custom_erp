package engines

// Ask 346.14 (user, 2026-11-29: "I need in pos everything suggestive ... each
// and every search, Item customer, bill ... This should be in config. Some
// client don't want."): the till's boxes list matches as the cashier types -
// a contains match after a short pause, at most 10 rows, through the search
// each box already uses. On by default. Off, the item, mobile and bill boxes
// search only on Enter; the customer name box stays a picker.
const SettingPOSSuggest = "pos.suggestions"

func init() {
	RegisterSetting(SettingDefinition{Key: SettingPOSSuggest, Module: "Point of Sale", Label: "Suggest as you type at the till",
		Type: SettingTypeBool, Default: "true",
		Description: "On: the item, mobile and bill boxes in sale, return and exchange list up to 10 matches as the cashier types. Off: they search only on Enter. The customer name box always lists names. On also shows up to three items often bought with the one scanned, and a known customer's favourite category and bill items (496.10)."})
}
