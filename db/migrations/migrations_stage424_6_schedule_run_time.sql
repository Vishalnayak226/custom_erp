-- 424.6 / 424.7: a scheduled report starts on a date, goes out at a time of
-- day and either runs until it is stopped or ends on a date (blank = never).
-- next_run_date is worked out from these on save (engines/report_schedule_form.go).
-- Additive and safe to run twice.
INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('ScheduledReport', 'start_date', 'Starts On', 'Date', FALSE, NULL, 11),
('ScheduledReport', 'run_time', 'Time', 'Data', FALSE, NULL, 12),
('ScheduledReport', 'end_date', 'Ends On', 'Date', FALSE, NULL, 13)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;
