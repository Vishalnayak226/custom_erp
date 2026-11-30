package engines

// Items 323.3-323.29 (asks 323 and 331): the client's own figures for
// inventory planning. What the owner has not given yet - the pilot, what one
// tag marks, lane costs, ageing thresholds - is a setting with a default, so
// nothing is guessed in code and every number can be changed in Settings
// without a release.

const (
	PlanningRunEnabledSetting       = "planning.run_enabled"
	PlanningRunHourSetting          = "planning.run_hour"
	PlanningPilotEntitySetting      = "planning.pilot_entity"
	PlanningFeedMaxAgeSetting       = "planning.feed_max_age_hours"
	PlanningDefaultLeadSetting      = "planning.default_lead_days"
	PlanningDefaultReviewSetting    = "planning.default_review_days"
	PlanningLaneNearKmSetting       = "planning.lane_near_km"
	PlanningLaneMidKmSetting        = "planning.lane_mid_km"
	PlanningLaneCostNearSetting     = "planning.lane_cost_near"
	PlanningLaneCostMidSetting      = "planning.lane_cost_mid"
	PlanningLaneCostFarSetting      = "planning.lane_cost_far"
	PlanningAgeSlowSetting          = "planning.age_slow_days"
	PlanningAgeDeadSetting          = "planning.age_dead_days"
	PlanningOutcomeDaysSetting      = "planning.outcome_days"
	PlanningHistoryDaysSetting      = "planning.history_days"
	PlanningTagMarksSetting         = "planning.tag_marks"
	PlanningLaunchRampSetting       = "planning.launch_ramp"
	PlanningOutlierFactorSetting    = "planning.outlier_factor"
	PlanningServiceTargetSetting    = "planning.service_target"
	planningDefaultLaunchRamp       = "60,80,100"
	planningDefaultOutlierFactor    = 5.0
	planningDefaultServiceTarget    = 95.0
	CrossEntityTransferSetting      = "inventory.cross_entity_transfer"
	planningTagMarksPiece           = "Piece"
	planningTagMarksCombination     = "Combination"
	crossEntityTransferWarn         = "Warn"
	crossEntityTransferRefuse       = "Refuse"
	planningDefaultLeadDays         = 7
	planningDefaultReviewDays       = 7
	planningDefaultFeedMaxAgeHours  = 24
	planningDefaultHistoryDays      = 400
	planningDefaultOutcomeDays      = 30
	planningDefaultAgeSlowDays      = 90
	planningDefaultAgeDeadDays      = 180
	planningDefaultLaneNearKm       = 50
	planningDefaultLaneMidKm        = 300
	planningDefaultRunHour          = 2
	planningDefaultLaneCostNearRupe = 20
	planningDefaultLaneCostMidRupe  = 40
	planningDefaultLaneCostFarRupe  = 80
)

func init() {
	for _, d := range []SettingDefinition{
		{Key: PlanningRunEnabledSetting, Label: "Planning: nightly run", Type: SettingTypeBool, Default: "false",
			Description: "Runs network planning once a night. Run now works either way."},
		{Key: PlanningRunHourSetting, Label: "Planning: hour of the nightly run", Type: SettingTypeInt, Default: "2",
			Min: settingBound(0), Max: settingBound(23), Description: "Hour of day, your business time."},
		{Key: PlanningPilotEntitySetting, Label: "Planning: pilot legal entity", Type: SettingTypeString, Default: "",
			Description: "Code of the legal entity the run plans. Blank plans every entity, each on its own."},
		{Key: PlanningFeedMaxAgeSetting, Label: "Planning: oldest Unicommerce stock feed", Type: SettingTypeInt, Default: "24",
			Unit: "hours", Min: settingBound(0), Max: settingBound(720),
			Description: "A store whose Unicommerce stock is older than this is held. 0 skips the check."},
		{Key: PlanningDefaultLeadSetting, Label: "Planning: lead time when none is measured", Type: SettingTypeInt, Default: "7",
			Unit: "days", Min: settingBound(0), Max: settingBound(365)},
		{Key: PlanningDefaultReviewSetting, Label: "Planning: review period when a policy leaves it blank", Type: SettingTypeInt, Default: "7",
			Unit: "days", Min: settingBound(1), Max: settingBound(90)},
		{Key: PlanningLaunchRampSetting, Label: "Planning: launch ramp", Type: SettingTypeString, Default: planningDefaultLaunchRamp,
			Description: "Percent of the analogue's sales, per two weeks after launch."},
		{Key: PlanningOutlierFactorSetting, Label: "Planning: outlier day above", Type: SettingTypeFloat, Default: "5",
			Unit: "x a usual day", Min: settingBound(2), Max: settingBound(100),
			Description: "A day selling more than this is left out of the forecast."},
		{Key: PlanningServiceTargetSetting, Label: "Planning: service target", Type: SettingTypeFloat, Default: "95",
			Unit: "%", Min: settingBound(50), Max: settingBound(99.9),
			Description: "Used by a Computed safety stock whose policy sets no target."},
		{Key: PlanningLaneNearKmSetting, Label: "Transfer lanes: near up to", Type: SettingTypeInt, Default: "50",
			Unit: "km", Min: settingBound(1), Max: settingBound(5000)},
		{Key: PlanningLaneMidKmSetting, Label: "Transfer lanes: mid up to", Type: SettingTypeInt, Default: "300",
			Unit: "km", Min: settingBound(1), Max: settingBound(5000)},
		{Key: PlanningLaneCostNearSetting, Label: "Transfer lanes: cost per piece, near", Type: SettingTypeFloat, Default: "20",
			Unit: "₹", Min: settingBound(0), Max: settingBound(100000)},
		{Key: PlanningLaneCostMidSetting, Label: "Transfer lanes: cost per piece, mid", Type: SettingTypeFloat, Default: "40",
			Unit: "₹", Min: settingBound(0), Max: settingBound(100000)},
		{Key: PlanningLaneCostFarSetting, Label: "Transfer lanes: cost per piece, far", Type: SettingTypeFloat, Default: "80",
			Unit: "₹", Min: settingBound(0), Max: settingBound(100000),
			Description: "Also used when the distance is not known."},
		{Key: PlanningAgeSlowSetting, Label: "Stock health: slow after", Type: SettingTypeInt, Default: "90",
			Unit: "days", Min: settingBound(1), Max: settingBound(3650)},
		{Key: PlanningAgeDeadSetting, Label: "Stock health: dead after", Type: SettingTypeInt, Default: "180",
			Unit: "days", Min: settingBound(1), Max: settingBound(3650)},
		{Key: PlanningOutcomeDaysSetting, Label: "Planning: outcome window", Type: SettingTypeInt, Default: "30",
			Unit: "days", Min: settingBound(7), Max: settingBound(365),
			Description: "How long after a move the outcome report looks for its sales."},
		{Key: PlanningHistoryDaysSetting, Label: "Planning: history kept for forecasts", Type: SettingTypeInt, Default: "400",
			Unit: "days", Min: settingBound(60), Max: settingBound(1500)},
		{Key: PlanningTagMarksSetting, Label: "Planning: one tag marks", Type: SettingTypeSelect, Default: planningTagMarksCombination,
			Options:     []SettingOption{{Value: planningTagMarksCombination, Label: "An item at a location"}, {Value: planningTagMarksPiece, Label: "One piece (a serial)"}},
			Description: "One piece makes the readiness check compare in-stock serials with on hand."},
		{Key: CrossEntityTransferSetting, Label: "Transfers between legal entities", Type: SettingTypeSelect, Default: crossEntityTransferWarn,
			Options:     []SettingOption{{Value: crossEntityTransferWarn, Label: "Allow, as intercompany at cost"}, {Value: crossEntityTransferRefuse, Label: "Refuse"}},
			Description: "Each receipt books an intercompany sale at cost."},
	} {
		d.Module = "Inventory"
		RegisterSetting(d)
	}
}

// planningIntSetting reads an int setting, falling back to def when it is not
// a usable number (a client may clear an optional field).
func planningIntSetting(tenantID, key string, def int) int {
	if v := GetSettingInt(tenantID, key); v > 0 {
		return v
	}
	return def
}
