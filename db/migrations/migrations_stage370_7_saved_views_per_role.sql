-- ---------------------------------------------------------------------------
-- 370.7 - saved views per role: columns, filters, density.
--
-- ReportColumnProfile (Stage 28.3, lists since 276.2) is a list's saved view.
-- It gains a third level between a person's own and the default for everyone:
-- scope Role, for every user of one role (the new `role` field). A view also
-- keeps its row density (`density`: Comfortable or Compact), and a shared
-- saved search (report_id "view:<list>") keeps its search text in `filter`.
-- Who may write a Role or Universal view is unchanged: a full-access role or
-- a Store Manager (engines.ColumnProfileWriteAllowed).
--
-- Additive and idempotent, replayed into every tenant schema. The scope
-- options change only where they are still the Stage 28.3 pair.
-- ---------------------------------------------------------------------------
UPDATE tenant_default.doctype_fields SET options = 'Personal,Role,Universal'
WHERE doctype_name = 'ReportColumnProfile' AND fieldname = 'scope' AND options = 'Personal,Universal';

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('ReportColumnProfile', 'role', 'Role', 'Data', FALSE, NULL, 7),
('ReportColumnProfile', 'density', 'Rows', 'Select', FALSE, 'Comfortable,Compact', 8),
('ReportColumnProfile', 'filter', 'Search', 'Data', FALSE, NULL, 9)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;
