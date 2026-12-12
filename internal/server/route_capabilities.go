package server

import (
	"net/http"
	"sync"

	"wholeops_erp/engines"
)

// Stage 47.1.1 - route-capability registry (audit findings A-01/A-09,
// docs/audits/ERP_DEEP_PERSONA_AUDIT_2026-09-01.md, "Required closure").
//
// Before this file, apiMiddleware authenticated every request (resolved
// tenant/user/role from the bearer token) but never checked whether the
// resolved ROLE was allowed to call the specific route it authenticated
// for - authorization was left to "enforced in each handler", and A-01
// proved that promise wasn't kept: a signed Cashier token got HTTP 200 from
// the trial balance, the audit log and the system log (see
// redteam_authz_test.go, which this file is built to flip from
// red to green).
//
// routeCapabilities classifies every route registered through apiMiddleware
// in routes.go: RouteAccessLevel is the coarse tier (public/authenticated/
// admin), Capability is the business concept the route belongs to. The
// completeness test (route_capabilities_test.go) parses routes.go itself
// and fails the build if any apiMiddleware-wrapped route has no entry here -
// so a new route ships classified or the build breaks, per this item's own
// acceptance text ("Registration/test must fail for an authenticated route
// with no classification").
//
// The map below was bootstrapped mechanically (moduleGate name, or the
// first /api/v1/ path segment, or /admin/<segment> for admin routes) rather
// than hand-typed per route - 454 routes make individual review of every
// entry impractical in one pass, and a systematic rule is more auditable
// than 454 separate judgment calls. LevelAdmin is reused for every
// /api/v1/admin/* route (matching routes.go's own repeated "HR/Admin-only,
// enforced in each handler" comments - now actually enforced in one place
// instead of trusted per handler) - this changes no legitimate behavior,
// since none of those routes ever had a non-admin caller. Real enforcement
// beyond "authenticated" is added deliberately and narrowly for now, only
// for the categories 47.1.2 names explicitly (financial statements/
// registers, audit logs, system logs, assets, payroll/HR) via
// capabilityRoleAllowlist below - every other Authenticated-level route
// keeps exactly today's behavior (any signed-in role). Loosening/tightening
// the rest by real task (47.1.5's "safe role templates... from actual
// tasks") is deliberately follow-up work, not guessed here.
type RouteAccessLevel int

const (
	LevelPublic RouteAccessLevel = iota
	LevelAuthenticated
	LevelAdmin
	// LevelBackground is reserved for a route reachable only by this
	// process's own workers/webhooks, never a human session - unused today
	// (nothing in routes.go's apiMiddleware-wrapped surface qualifies; the
	// curated integration surface in routes_public_api_v1.go already has
	// its own separate, purpose-built scope system - see that file).
	LevelBackground
)

type RouteClassification struct {
	Level      RouteAccessLevel
	Capability string
}

// routeCapabilities is keyed by the exact pattern string passed to
// http.HandleFunc in routes.go (e.g. "POST /api/v1/checkout", or a bare
// "/api/v1/logs/audit" for a route registered with no method prefix, which
// Go's ServeMux matches against every method). checkRouteCapability recovers
// the matched pattern for an in-flight request via
// http.DefaultServeMux.Handler(r) - the same (Handler, pattern) lookup the
// mux itself already does to dispatch - so this file needs no change to any
// of routes.go's ~450 registration lines.
//
// Intentionally NOT covered here (never reach this map's lookup):
//   - GET /internal/tls-ask - registered without apiMiddleware at all (Caddy's
//     on_demand_tls ask hook, mid-TLS-handshake, no bearer token possible);
//     already Public in effect, just via a different mechanism.
//   - GET /media/{tenant}/{id}/{sig} (146.5.9) - a product image at its signed
//     public address; no apiMiddleware (the marketplace fetching it has no
//     login), so no session, role or token is read. The HMAC signature over
//     the client and media id is the credential, checked in handlePublicMedia.
//   - The SPA shell / static file routes (routes.go's spaShell/http.FileServer
//     registrations) - serve static content only, no apiMiddleware, no data.
//   - registerPublicAPIV1Routes()'s surface (routes_public_api_v1.go) - a
//     deliberately separate integration-credential auth model with its own
//     mandatory per-route scope declaration (publicAPIMiddleware panics at
//     registration for an unscoped route) - already closes this file's own
//     "must classify or fail" requirement for that surface, independently.
var routeCapabilities = map[string]RouteClassification{
	"/api/v1/approval/rules":         {LevelAuthenticated, "approval.default"},
	"/api/v1/crm/loyalty-tier-rules": {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/debug/panic":            {LevelAuthenticated, "debug.default"},
	"/api/v1/doc/{doctype}":          {LevelAuthenticated, "doc.default"},
	"/api/v1/doc/{doctype}/{id}":     {LevelAuthenticated, "doc.default"},
	"/api/v1/labels":                 {LevelAuthenticated, "labels.default"},
	// Stage 47.1.5: these two moved from LevelAdmin to capability-gated.
	// LevelAdmin is Super-Admin-only by construction, which made the
	// Auditor template's audit.logs/system.logs capabilities unreachable -
	// the role whose entire job is reading these logs could not read them.
	// Capability gating is the stricter statement anyway (an explicit
	// allowlist, still denying every other role including Cashier, which is
	// what A-01 tests), and it keeps one mechanism instead of two.
	"/api/v1/logs/audit":                                               {LevelAuthenticated, "audit.logs"},
	"/api/v1/logs/system":                                              {LevelAuthenticated, "system.logs"},
	"/api/v1/prefix":                                                   {LevelAuthenticated, "prefix.default"},
	"/api/v1/sequence":                                                 {LevelAuthenticated, "sequence.default"},
	"GET /api/v1/api-access/modules":                                   {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/keys":                                      {LevelAdmin, "api.share"},
	"POST /api/v1/api-access/keys":                                     {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/keys/{id}":                                 {LevelAdmin, "api.share"},
	"PUT /api/v1/api-access/keys/{id}/modules":                         {LevelAdmin, "api.share"},
	"POST /api/v1/api-access/keys/{id}/rotate":                         {LevelAdmin, "api.share"},
	"DELETE /api/v1/api-access/keys/{id}":                              {LevelAdmin, "api.share"},
	"POST /api/v1/api-access/keys/{id}/take-over":                      {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/keys/{id}/activity":                        {LevelAdmin, "api.share"},
	"PUT /api/v1/api-access/keys/{id}/limits":                          {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/openapi.json":                              {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/keys/{id}/openapi.json":                    {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/openapi.pdf":                               {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/keys/{id}/openapi.pdf":                     {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/keys/{id}/postman.json":                    {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/keys/{id}/share-docs":                      {LevelAdmin, "api.share"},
	"POST /api/v1/api-access/keys/{id}/share-docs":                     {LevelAdmin, "api.share"},
	"DELETE /api/v1/api-access/keys/{id}/share-docs":                   {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/keys/{id}/webhooks":                        {LevelAdmin, "api.share"},
	"POST /api/v1/api-access/keys/{id}/webhooks":                       {LevelAdmin, "api.share"},
	"DELETE /api/v1/api-access/keys/{id}/webhooks/{sub}":               {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/keys/{id}/webhooks/deliveries":             {LevelAdmin, "api.share"},
	"POST /api/v1/api-access/keys/{id}/webhooks/deliveries/{d}/resend": {LevelAdmin, "api.share"},
	"GET /api/v1/api-access/attention":                                 {LevelAdmin, "api.share"},
	"POST /api/v1/api-access/keys/{id}/fix":                            {LevelAdmin, "api.share"},
	"GET /api/v1/addons":                                               {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/addons":                                              {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/addons/check":                                        {LevelAdmin, "admin.api-credentials"},
	"GET /api/v1/addons/{id}":                                          {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/addons/{id}/pause":                                   {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/addons/{id}/resume":                                  {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/addons/{id}/revoke":                                  {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/addons/{id}/rollback":                                {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/addons/{id}/handover":                                {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/addons/{id}/secret":                                  {LevelAdmin, "admin.api-credentials"}, // 370.18
	"GET /api/v1/addons/{id}/export":                                   {LevelAdmin, "admin.api-credentials"},
	"GET /api/v1/addon-notes/{doctype}/{id}":                           {LevelAuthenticated, "addons.notes"}, // 370.20: the record's own read rule applies
	"DELETE /api/v1/admin/api-credentials/{id}":                        {LevelAdmin, "admin.api-credentials"},
	"DELETE /api/v1/admin/extension/hooks/{id}":                        {LevelAdmin, "admin.extension"},
	"DELETE /api/v1/admin/sandbox-tenants/{id}":                        {LevelAdmin, "admin.sandbox-tenants"},
	"DELETE /api/v1/dashboards/layouts/{id}":                           {LevelAuthenticated, "reports.default"},
	"DELETE /api/v1/meta/{doctype}/fields/{id}":                        {LevelAuthenticated, "meta.default"},
	"DELETE /api/v1/oms/views/{id}":                                    {LevelAuthenticated, "oms.default"},
	"GET /api/v1/admin/api-credentials":                                {LevelAdmin, "admin.api-credentials"},
	"GET /api/v1/admin/api-credentials/{id}/traffic":                   {LevelAdmin, "admin.api-credentials"},
	"GET /api/v1/admin/api-traffic":                                    {LevelAdmin, "admin.api-traffic"},
	"GET /api/v1/admin/audit-logs/evidence":                            {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/audit-logs/checkpoint":                         {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/audit-logs/seal-legacy":                        {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/audit-logs/verify":                              {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/audit-logs/archive":                            {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/audit-logs/archives":                            {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/audit-logs/archives/{id}":                       {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/audit-logs/archives/{id}/export":                {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/audit-logs/archives/{id}/restore":              {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/audit-logs/forensic-export":                     {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/security/posture":                               {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/security/access-reviews":                        {LevelAdmin, "admin.users"}, // Stage 49.2.1
	"POST /api/v1/admin/security/access-reviews":                       {LevelAdmin, "admin.users"}, // Stage 49.2.1
	"GET /api/v1/admin/security/trail":                                 {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/detections/run":                       {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/sign-out-user":                        {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/sign-out-all":                         {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/freeze-exports":                       {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/freeze-integrations":                  {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/read-only":                            {LevelAdmin, "admin.audit-logs"}, // 49.12.3
	"GET /api/v1/admin/security/sessions":                              {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/sessions/end":                         {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/security/export":                                {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/export":                               {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/export/test":                          {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/export/backfill":                      {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/security/notify/matrix":                         {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/notify/matrix":                        {LevelAdmin, "admin.audit-logs"},
	"GET /api/v1/admin/security/notify/decisions":                      {LevelAdmin, "admin.privacy-approval"},
	"POST /api/v1/admin/security/notify/incidents":                     {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/notify/decide":                        {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/security/notify/review":                        {LevelAdmin, "admin.privacy-approval"},
	"GET /api/v1/admin/security/notify/approvers":                      {LevelAdmin, "admin.audit-logs"},
	"POST /api/v1/admin/privacy/requests":                              {LevelAdmin, "admin.privacy"},
	"GET /api/v1/admin/privacy/requests":                               {LevelAdmin, "admin.privacy"},
	"POST /api/v1/admin/privacy/requests/{id}/decide":                  {LevelAdmin, "admin.privacy"},
	"POST /api/v1/admin/privacy/requests/{id}/execute":                 {LevelAdmin, "admin.privacy"},
	"POST /api/v1/admin/privacy/legal-hold":                            {LevelAdmin, "admin.privacy"},
	"GET /api/v1/admin/data-governance/retention":                      {LevelAdmin, "admin.privacy"},
	"PUT /api/v1/admin/data-governance/retention":                      {LevelAdmin, "admin.privacy"},
	"POST /api/v1/admin/data-governance/masked-copy":                   {LevelAdmin, "admin.privacy"},
	"GET /api/v1/data-quality":                                         {LevelAuthenticated, "master.data-quality"},
	"POST /api/v1/data-quality/scan":                                   {LevelAuthenticated, "master.data-quality"},
	"POST /api/v1/data-quality/{id}/status":                            {LevelAuthenticated, "master.data-quality"},
	"GET /api/v1/heals":                                                {LevelAuthenticated, "master.data-healer"},
	"GET /api/v1/heals/{id}/records":                                   {LevelAuthenticated, "master.data-healer"},
	"POST /api/v1/heals/{id}/run":                                      {LevelAuthenticated, "master.data-healer"},
	"POST /api/v1/heals/past-names/preview":                            {LevelAdmin, "master.data-healer"},
	"POST /api/v1/heals/past-names/apply":                              {LevelAdmin, "master.data-healer"},
	"GET /api/v1/import/{doctype}/load-order":                          {LevelAuthenticated, "import.default"},
	"GET /api/v1/admin/extension/hooks":                                {LevelAdmin, "admin.extension"},
	"GET /api/v1/admin/extension/hooks/{id}/log":                       {LevelAdmin, "admin.extension"},
	"GET /api/v1/admin/industries":                                     {LevelAdmin, "admin.industries"},
	"GET /api/v1/admin/modules":                                        {LevelAdmin, "admin.modules"},
	"GET /api/v1/admin/packages":                                       {LevelAdmin, "admin.packages"},
	"GET /api/v1/admin/patch/proposals":                                {LevelAdmin, "admin.patch"},
	"GET /api/v1/admin/public-api/openapi.json":                        {LevelAdmin, "admin.public-api"},
	"GET /api/v1/admin/access-preview":                                 {LevelAdmin, "admin.access-preview"},
	"GET /api/v1/admin/role-permissions":                               {LevelAdmin, "admin.role-permissions"},
	"GET /api/v1/admin/role-permissions/changes":                       {LevelAdmin, "admin.role-permissions"},
	"GET /api/v1/admin/role-templates":                                 {LevelAdmin, "admin.role-templates"},
	"GET /api/v1/admin/role-templates/migrations":                      {LevelAdmin, "admin.role-templates"},
	"GET /api/v1/admin/role-templates/plan":                            {LevelAdmin, "admin.role-templates"},
	"GET /api/v1/admin/roles":                                          {LevelAdmin, "admin.roles"},
	"GET /api/v1/admin/roles/stores":                                   {LevelAdmin, "admin.roles"},
	"GET /api/v1/admin/roles/landing":                                  {LevelAdmin, "admin.roles"},
	"GET /api/v1/admin/sod-conflicts":                                  {LevelAdmin, "admin.sod-conflicts"},
	"POST /api/v1/admin/role-templates/apply":                          {LevelAdmin, "admin.role-templates"},
	"POST /api/v1/admin/role-templates/revert":                         {LevelAdmin, "admin.role-templates"},
	"GET /api/v1/admin/sandbox-tenants":                                {LevelAdmin, "admin.sandbox-tenants"},
	"GET /api/v1/admin/settings":                                       {LevelAdmin, "admin.settings"},
	"GET /api/v1/admin/tenant-usage":                                   {LevelAdmin, "admin.tenant-usage"},
	"GET /api/v1/admin/tenant/module-entitlements":                     {LevelAdmin, "admin.tenant"},
	"GET /api/v1/admin/tenant/version":                                 {LevelAdmin, "admin.tenant"},
	"GET /api/v1/admin/tenants":                                        {LevelAdmin, "admin.tenants"},
	"GET /api/v1/admin/users":                                          {LevelAdmin, "admin.users"},
	"GET /api/v1/admin/users/stores":                                   {LevelAdmin, "admin.users"},
	"GET /api/v1/approval/log":                                         {LevelAuthenticated, "approval.default"},
	"GET /api/v1/finance/dry-run":                                      {LevelAuthenticated, "approval.default"}, // 340.16
	"GET /api/v1/approval/pending":                                     {LevelAuthenticated, "approval.default"},
	"GET /api/v1/assets/register":                                      {LevelAuthenticated, "assets.manage"},
	"GET /api/v1/assets/{id}/lifecycle":                                {LevelAuthenticated, "assets.manage"},
	"GET /api/v1/assets/{id}/disposal-preview":                         {LevelAuthenticated, "assets.manage"},
	"GET /api/v1/assets/{id}/cwip":                                     {LevelAuthenticated, "assets.manage"},
	"GET /api/v1/availability":                                         {LevelAuthenticated, "availability.default"},
	"GET /api/v1/items/describe":                                       {LevelAuthenticated, "availability.default"}, // ask 363.1
	"GET /api/v1/items/search-by":                                      {LevelAuthenticated, "availability.default"}, // ask 363.4
	"GET /api/v1/store-app/item":                                       {LevelAuthenticated, "availability.default"},
	"GET /api/v1/store-app/push/key":                                   {LevelAuthenticated, "store_app.default"},
	"GET /api/v1/store-app/push":                                       {LevelAuthenticated, "store_app.default"},
	"POST /api/v1/store-app/push":                                      {LevelAuthenticated, "store_app.default"},
	"POST /api/v1/store-app/push/off":                                  {LevelAuthenticated, "store_app.default"},
	"GET /api/v1/store-app/devices":                                    {LevelAuthenticated, "store_app.devices"},
	"POST /api/v1/store-app/devices":                                   {LevelAuthenticated, "store_app.devices"},
	"POST /api/v1/store-app/devices/{id}/remove":                       {LevelAuthenticated, "store_app.devices"},
	"POST /api/v1/store-app/device/check":                              {LevelPublic, "login.default"},
	"POST /api/v1/store-app/pin/login":                                 {LevelPublic, "login.default"},
	"GET /api/v1/store-app/pin":                                        {LevelAuthenticated, "store_app.default"},
	"POST /api/v1/store-app/pin":                                       {LevelAuthenticated, "store_app.default"},
	"POST /api/v1/store-app/pin/remove":                                {LevelAuthenticated, "store_app.default"},
	"GET /api/v1/store-app/today":                                      {LevelAuthenticated, "store_app.default"},
	"GET /api/v1/store-app/earnings":                                   {LevelAuthenticated, "store_app.default"},
	"GET /api/v1/store-app/low-stock":                                  {LevelAuthenticated, "availability.default"},
	"GET /api/v1/store-app/receive":                                    {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/store-app/receive/{kind}/{id}":                        {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/store-app/inspections":                                {LevelAuthenticated, "quality.default"},
	"POST /api/v1/store-app/inspections/result":                        {LevelAuthenticated, "quality.default"},
	"POST /api/v1/store-app/inspections/dispose":                       {LevelAuthenticated, "quality.default"},
	"GET /api/v1/stock-age-inspections":                                {LevelAuthenticated, "quality.default"},
	"POST /api/v1/stock-age-inspections":                               {LevelAuthenticated, "quality.default"},
	"GET /api/v1/store-app/counts":                                     {LevelAuthenticated, "wms.default"},
	"POST /api/v1/store-app/counts":                                    {LevelAuthenticated, "wms.default"},
	"GET /api/v1/store-app/sources":                                    {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/store-app/labels":                                     {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/store-app/labels":                                    {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/store-app/orders":                                    {LevelAuthenticated, "oms.default"},
	"GET /api/v1/clevertap/credentials":                                {LevelAuthenticated, "clevertap.default"},
	"GET /api/v1/clevertap/logs":                                       {LevelAuthenticated, "clevertap.default"},
	"GET /api/v1/dashboards/layouts":                                   {LevelAuthenticated, "reports.default"},
	"GET /api/v1/dashboards/datasets":                                  {LevelAuthenticated, "reports.default"}, // Stage 100
	"POST /api/v1/dashboards/query":                                    {LevelAuthenticated, "reports.default"},
	"POST /api/v1/dashboards/export":                                   {LevelAuthenticated, "reports.default"},
	"GET /api/v1/dashboards/custom":                                    {LevelAuthenticated, "reports.default"},
	"POST /api/v1/dashboards/custom":                                   {LevelAuthenticated, "reports.default"},
	"GET /api/v1/dashboards/custom/{id}":                               {LevelAuthenticated, "reports.default"},
	"DELETE /api/v1/dashboards/custom/{id}":                            {LevelAuthenticated, "reports.default"},
	"POST /api/v1/dashboards/custom/{id}/copy":                         {LevelAuthenticated, "reports.default"},
	"POST /api/v1/dashboards/custom/{id}/digest":                       {LevelAuthenticated, "reports.default"},
	"GET /api/v1/dashboards/home":                                      {LevelAuthenticated, "reports.default"},
	"GET /api/v1/doc/{doctype}/meta":                                   {LevelAuthenticated, "doc.default"},
	"POST /api/v1/unusual-values/check":                                {LevelAuthenticated, "doc.default"}, // 496.6
	"GET /api/v1/hsn/suggest":                                          {LevelAuthenticated, "doc.default"}, // Stage 66
	"GET /api/v1/finance/fx-revaluation":                               {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/payment-proposal/{id}/payment-file":           {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/payment-proposal/{id}/utrs":                   {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/tds/due":                                      {LevelAuthenticated, "finance.default"}, // 340.8
	"GET /api/v1/finance/tds/certificates":                             {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/periods":                                      {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/gstr1-filed":                                  {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/set-off/suggestions":                          {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/set-off/pairs/{id}/balances":                  {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/set-off/{id}/statement":                       {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/periods/{id}/close-checklist":                 {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/periods/{id}/close-board":                     {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/bank-reconciliation/workbench":                {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/bank-reconciliation/lines/{id}/candidates":    {LevelAuthenticated, "finance.default"},
	"GET /api/v1/finance/trial-balance":                                {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/finance/auditor-pack":                                 {LevelAuthenticated, "finance.statements"}, // 340.7
	"GET /api/v1/finance/trial-balance/presentation":                   {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/health":                                               {LevelPublic, "health.default"},
	"GET /api/v1/ready":                                                {LevelPublic, "health.default"},
	"GET /api/v1/help/article/{slug}":                                  {LevelAuthenticated, "help.default"},
	"GET /api/v1/help/img/{name}":                                      {LevelAuthenticated, "help.default"},
	"GET /api/v1/help/index":                                           {LevelAuthenticated, "help.default"},
	"GET /api/v1/help/public/article":                                  {LevelPublic, "help.default"},
	"GET /api/v1/help/public/index":                                    {LevelPublic, "help.default"},
	"GET /api/v1/help/public/search-index":                             {LevelPublic, "help.default"},
	"GET /api/v1/help/search-index":                                    {LevelAuthenticated, "help.default"},
	"GET /api/v1/hr/my-employee":                                       {LevelAuthenticated, "hr.default"},
	"GET /api/v1/hr/leave-balance":                                     {LevelAuthenticated, "hr.default"},
	"GET /api/v1/hr/grievance-access":                                  {LevelAuthenticated, "hr.default"},
	"GET /api/v1/hr/payroll-export":                                    {LevelAuthenticated, "hr.payroll"},
	"GET /api/v1/hr/salary-components":                                 {LevelAuthenticated, "hr.payroll"},
	"GET /api/v1/hr/appraisal-cycles/{id}/rating-spread":               {LevelAuthenticated, "hr.default"},
	"GET /api/v1/hr/pf-ecr":                                            {LevelAuthenticated, "hr.payroll"},
	"GET /api/v1/hr/form-24q":                                          {LevelAuthenticated, "hr.payroll"},
	"GET /api/v1/hr/salary-revisions/{id}/arrears":                     {LevelAuthenticated, "hr.payroll"},
	"GET /api/v1/import/{doctype}/template":                            {LevelAuthenticated, "import.default"},
	"GET /api/v1/doc-find":                                             {LevelAuthenticated, "doc.default"},      // Stage 139.3
	"GET /api/v1/inbox":                                                {LevelAuthenticated, "approval.default"}, // Stage 73.3.3
	"GET /api/v1/integration/logs":                                     {LevelAuthenticated, "integration.default"},
	"GET /api/v1/jobs":                                                 {LevelAuthenticated, "jobs.view"}, // 49.3.1
	"GET /api/v1/localization":                                         {LevelAuthenticated, "localization.default"},
	"GET /api/v1/loyalty/ledger":                                       {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/loyalty/adjustments":                                      {LevelAuthenticated, "crm_loyalty.default"}, // Stage 73.2.11, manager-only to post
	"/api/v1/loyalty/transfers":                                        {LevelAuthenticated, "crm_loyalty.default"}, // Stage 146.2.6, manager-only to start
	"POST /api/v1/loyalty/transfers/{id}/confirm":                      {LevelAuthenticated, "crm_loyalty.default"}, // Stage 146.2.6
	"GET /api/v1/loyalty/vouchers":                                     {LevelAuthenticated, "crm_loyalty.default"}, // Stage 55.17
	"GET /api/v1/loyalty/campaigns":                                    {LevelAuthenticated, "crm_loyalty.default"}, // Stage 55.17
	"POST /api/v1/loyalty/coupons/generate":                            {LevelAuthenticated, "crm_loyalty.default"}, // 397.3, Voucher create + sees codes
	"GET /api/v1/loyalty/coupons/{id}/slip":                            {LevelAuthenticated, "crm_loyalty.default"}, // 397.3, sees codes
	"POST /api/v1/loyalty/coupons/export":                              {LevelAuthenticated, "crm_loyalty.default"}, // 403.6, logs a coupon list export
	"GET /api/v1/manufacturing/active-bom":                             {LevelAuthenticated, "manufacturing.default"},
	"GET /api/v1/manufacturing/confirmations":                          {LevelAuthenticated, "manufacturing.default"}, // 170.10
	"GET /api/v1/manufacturing/material-plan":                          {LevelAuthenticated, "manufacturing.default"}, // Stage 55.12
	"GET /api/v1/manufacturing/mrp-suggestions":                        {LevelAuthenticated, "manufacturing.default"},
	"GET /api/v1/manufacturing/production-schedule":                    {LevelAuthenticated, "manufacturing.default"},
	"GET /api/v1/marketplace/channels/{channel}/credentials":           {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/connectors":                               {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/connectors/health":                        {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/couriers/rates":                           {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/couriers/{provider}/credentials":          {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/logistics/label":                          {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/logistics/label.pdf":                      {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/logistics/serviceability":                 {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/sku-exceptions":                           {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/sku-mappings":                             {LevelAuthenticated, "oms.default"},
	"GET /api/v1/me":                                                   {LevelAuthenticated, "me.default"},
	"GET /api/v1/me/mfa/recovery-codes":                                {LevelAuthenticated, "me.default"},
	"GET /api/v1/me/modules":                                           {LevelAuthenticated, "me.default"},
	"GET /api/v1/me/permissions":                                       {LevelAuthenticated, "me.default"},
	"GET /api/v1/me/stores":                                            {LevelAuthenticated, "me.default"},
	"GET /api/v1/me/tasks":                                             {LevelAuthenticated, "me.default"}, // 297.3: own tasks only
	"POST /api/v1/me/tasks/{id}/cancel":                                {LevelAuthenticated, "me.default"}, // 297.3: own tasks only
	"GET /api/v1/stock-locations":                                      {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/pos/customer-lookup":                                  {LevelAuthenticated, "pos.default"},
	"GET /api/v1/pos/advances":                                         {LevelAuthenticated, "pos.default"},
	"GET /api/v1/pos/bills":                                            {LevelAuthenticated, "pos.default"},
	"GET /api/v1/pos/sales-history":                                    {LevelAuthenticated, "pos.default"}, // ask 215 (215.12)
	"GET /api/v1/pos/lost-sales/offer":                                 {LevelAuthenticated, "pos.default"}, // 323.17
	"GET /api/v1/pos/salesmen":                                         {LevelAuthenticated, "pos.default"},
	"GET /api/v1/pos/tenders":                                          {LevelAuthenticated, "pos.default"},
	"GET /api/v1/pos/high-value-policy":                                {LevelAuthenticated, "pos.default"},
	"GET /api/v1/stock-locations/balance":                              {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/stock-locations/txn-header":                           {LevelAuthenticated, "inventory.default"}, // Stage 106.5
	"GET /api/v1/stock-locations/doc-lines":                            {LevelAuthenticated, "inventory.default"}, // ask 432
	"GET /api/v1/meta/doctypes":                                        {LevelAuthenticated, "meta.default"},
	"GET /api/v1/meta/field-formats":                                   {LevelAuthenticated, "meta.default"},
	"GET /api/v1/master-codes/{doctype}":                               {LevelAuthenticated, "meta.default"},
	"GET /api/v1/master-codes/{doctype}/clean":                         {LevelAdmin, "admin.master-codes"}, // Stage 93.11
	"POST /api/v1/master-codes/{doctype}/clean":                        {LevelAdmin, "admin.master-codes"},
	"GET /api/v1/master-codes/Location/code":                           {LevelAdmin, "admin.master-codes"}, // Stage 123.3
	"POST /api/v1/master-codes/Location/code":                          {LevelAdmin, "admin.master-codes"},
	"GET /api/v1/oms/bundles/{sku}/availability":                       {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/gate-passes":                                      {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/orders":                                           {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/orders/search":                                    {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/orders/{id}":                                      {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/promise":                                          {LevelAuthenticated, "oms.default"}, // Stage 148.27
	"POST /api/v1/oms/backorders/release":                              {LevelAuthenticated, "oms.default"}, // 73.4.2.2
	"GET /api/v1/oms/pick-queue":                                       {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/queues":                                           {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/queues/{queue}":                                   {LevelAuthenticated, "oms.default"},
	"GET /api/v1/service/desk":                                         {LevelAuthenticated, "service.default"}, // Stage 55.18
	"GET /api/v1/service/contracts/{id}":                               {LevelAuthenticated, "service.default"}, // Stage 55.18
	"GET /api/v1/projects/{id}/ledger":                                 {LevelAuthenticated, "finance.default"}, // Stage 55.18
	"GET /api/v1/oms/shipping-packages":                                {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/tiles":                                            {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/views":                                            {LevelAuthenticated, "oms.default"},
	"GET /api/v1/ops/alerting-status":                                  {LevelAuthenticated, "ops.default"}, // Stage 55.21
	"GET /api/v1/ops/backup-status":                                    {LevelAuthenticated, "ops.default"},
	"GET /api/v1/ops/deployment-status":                                {LevelAuthenticated, "ops.default"},
	"GET /api/v1/optimization/replenishment-suggestions":               {LevelAuthenticated, "optimization.default"},
	"GET /api/v1/optimization/sla-breaches":                            {LevelAuthenticated, "optimization.default"},
	"GET /api/v1/pim/assignable-users":                                 {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/catalog-share":                                    {LevelPublic, "pim.default"},
	"GET /api/v1/pim/completeness/{itemCode}":                          {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/content-assist-shapes":                            {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/content-assist/{itemCode}":                        {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/content/{id}/versions":                            {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/dashboard":                                        {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/import-jobs/{id}/errors.csv":                      {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/import-schedules":                                 {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/import-templates":                                 {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/import-templates/{id}/preview-mapping":            {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/media":                                            {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/media/bulk-download":                              {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/media/search":                                     {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/media/transform-presets":                          {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/media/{id}/file":                                  {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/media/{id}/thumbnail":                             {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/media/{id}/transform/{preset}":                    {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/product-groups/{id}/export.csv":                   {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/product-groups/{id}/members":                      {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/listing-drift":                                    {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/markdown-calendar":                                {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/markdowns/aged-stock-drafts":                     {LevelAuthenticated, "pim.default"}, // 496.8
	"GET /api/v1/pim/publish-log":                                      {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/publish-preview":                                  {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/publish/{jobID}":                                  {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/related-products/{itemCode}":                      {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/live-on/{itemCode}":                               {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/reports/{name}":                                   {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/search-feed.csv":                                  {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/task-templates":                                   {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/tasks":                                            {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/taxonomy-history/{doctype}/{id}":                  {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/transform-rules":                                  {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/workbench":                                        {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/workflow-runs":                                    {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/workflows":                                        {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pinelabs/credentials":                                 {LevelAuthenticated, "pinelabs.default"},
	"GET /api/v1/integrations/credentials":                             {LevelAdmin, "admin.integrations"},
	"POST /api/v1/integrations/credentials/active":                     {LevelAdmin, "admin.integrations"},
	"POST /api/v1/integrations/credentials/disconnect":                 {LevelAdmin, "admin.integrations"},
	"POST /api/v1/integrations/credentials/rotate":                     {LevelAdmin, "admin.integrations"},
	"GET /api/v1/pinelabs/transactions":                                {LevelAuthenticated, "pinelabs.default"},
	"GET /api/v1/pos/session/current":                                  {LevelAuthenticated, "pos.default"},
	"GET /api/v1/print/qz/certificate":                                 {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/print/agent/certificate":                              {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/print/qz/log":                                         {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/print/agent/log":                                      {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/print/qz/printers":                                    {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/print/agent/printers":                                 {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/print/qz/assignments":                                 {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/print/agent/assignments":                              {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/procurement/purchase-order/{id}/print":                {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/design-matrix":                            {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/design/{code}":                            {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/purchase-rate-history":                    {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/vendor-scorecard":                         {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/design/match":                            {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/vendor-onboarding/request":               {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/supplier-portal/orders":                               {LevelAuthenticated, "supplier_portal.default"},
	"GET /api/v1/supplier-portal/asns":                                 {LevelAuthenticated, "supplier_portal.default"},
	"GET /api/v1/supplier-portal/bills":                                {LevelAuthenticated, "supplier_portal.default"},
	"GET /api/v1/supplier-portal/payments":                             {LevelAuthenticated, "supplier_portal.default"},
	"POST /api/v1/supplier-portal/asn":                                 {LevelAuthenticated, "supplier_portal.default"},
	"GET /api/v1/reason-codes":                                         {LevelAuthenticated, "doc.default"},
	"GET /api/v1/grn-steps":                                            {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/grn-steps/open-pos":                                   {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/grn-steps/{id}":                                       {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/grn-steps/{id}/charges":                               {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/grn-steps/{id}/receive":                              {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/grn-steps/{id}/piece-codes":                           {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/grn-steps/{id}/piece-codes":                          {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/grn-steps/{id}/verify":                               {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/grn-steps/{id}/price":                                {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/grn-steps/{id}/post/{child}":                         {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/grn-steps/{id}/post-all":                             {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/grn-steps/{id}/pay":                                  {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/grn-steps/{id}/correct":                              {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/design-attribute":                        {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/bulk-upload/template":                     {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/bulk-upload/preview":                     {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/bulk-upload/apply":                       {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/bulk-upload/runs":                         {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/bulk-upload/runs/{id}":                    {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/bulk-upload/runs/{id}/file":               {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/bulk-upload/runs/{id}/errors":             {LevelAuthenticated, "procurement.default"},
	// Stage 142.3: the sales upload - the same gate as the Sales Invoice list.
	"GET /api/v1/sales/bulk-upload/template":                     {LevelAuthenticated, "finance.default"},
	"POST /api/v1/sales/bulk-upload/preview":                     {LevelAuthenticated, "finance.default"},
	"POST /api/v1/sales/bulk-upload/apply":                       {LevelAuthenticated, "finance.default"},
	"GET /api/v1/sales/bulk-upload/runs":                         {LevelAuthenticated, "finance.default"},
	"GET /api/v1/sales/bulk-upload/runs/{id}":                    {LevelAuthenticated, "finance.default"},
	"GET /api/v1/sales/bulk-upload/runs/{id}/file":               {LevelAuthenticated, "finance.default"},
	"GET /api/v1/sales/custom-orders/choices":                    {LevelAuthenticated, "custom_orders.default"}, // Stage 148.36
	"POST /api/v1/sales/custom-orders/quote":                     {LevelAuthenticated, "custom_orders.default"}, // Stage 148.36
	"POST /api/v1/sales/custom-orders":                           {LevelAuthenticated, "custom_orders.default"}, // Stage 148.36
	"GET /api/v1/procurement/purchase-order/{id}/images":         {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/images":        {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/images/main":   {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/images/remove": {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/images":                                         {LevelAuthenticated, "images.default"},
	"POST /api/v1/images":                                        {LevelAuthenticated, "images.default"},
	"POST /api/v1/images/main":                                   {LevelAuthenticated, "images.default"},
	"POST /api/v1/images/remove":                                 {LevelAuthenticated, "images.default"},
	"GET /api/v1/images/drop":                                    {LevelAuthenticated, "images.default"},
	"POST /api/v1/images/drop":                                   {LevelAuthenticated, "images.default"},
	"GET /api/v1/images/{id}/thumbnail":                          {LevelAuthenticated, "images.default"},
	"GET /api/v1/images/{id}/file":                               {LevelAuthenticated, "images.default"},
	"GET /api/v1/admin/image-drive":                              {LevelAdmin, "admin.image_drive"},
	"POST /api/v1/admin/image-drive":                             {LevelAdmin, "admin.image_drive"},
	"POST /api/v1/admin/image-drive/test":                        {LevelAdmin, "admin.image_drive"},
	"GET /api/v1/admin/ai-photos":                                {LevelAdmin, "admin.ai_photos"},        // ask 413
	"POST /api/v1/admin/ai-photos":                               {LevelAdmin, "admin.ai_photos"},        // ask 413
	"POST /api/v1/admin/ai-photos/test":                          {LevelAdmin, "admin.ai_photos"},        // ask 413
	"GET /api/v1/admin/ai-photos/models":                         {LevelAdmin, "admin.ai_photos"},        // ask 413
	"GET /api/v1/pim/products":                                   {LevelAuthenticated, "pim.default"},    // 500.2
	"GET /api/v1/pim/products/{design}":                          {LevelAuthenticated, "pim.default"},    // 500.4
	"GET /api/v1/pim/ai-photos/status":                           {LevelAuthenticated, "pim.default"},    // ask 413
	"GET /api/v1/pim/ai-photos/usage":                            {LevelAuthenticated, "pim.default"},    // ask 413
	"POST /api/v1/pim/ai-photos/runs":                            {LevelAuthenticated, "images.default"}, // ask 413: the owner's update permission
	"GET /api/v1/pim/ai-photos/runs/{id}":                        {LevelAuthenticated, "pim.default"},    // ask 413
	"GET /api/v1/pim/ai-photos/drafts":                           {LevelAuthenticated, "images.default"}, // ask 413
	"GET /api/v1/pim/ai-photos/drafts/{id}/thumbnail":            {LevelAuthenticated, "images.default"}, // ask 413
	"GET /api/v1/pim/ai-photos/drafts/{id}/file":                 {LevelAuthenticated, "images.default"}, // ask 413
	"POST /api/v1/pim/ai-photos/drafts/{id}/approve":             {LevelAuthenticated, "images.default"}, // ask 413
	"POST /api/v1/pim/ai-photos/drafts/{id}/reject":              {LevelAuthenticated, "images.default"}, // ask 413
	"GET /api/v1/admin/image-drive/copy":                         {LevelAdmin, "admin.image_drive"},
	"POST /api/v1/admin/image-drive/copy":                        {LevelAdmin, "admin.image_drive"},
	"POST /api/v1/finance/vendor-credit-note/{id}/post":          {LevelAuthenticated, "finance.post"},
	"GET /api/v1/print/document/{txn}/{id}":                      {LevelAuthenticated, "doc.default"},
	"POST /api/v1/print/document/{txn}/{id}/send":                {LevelAuthenticated, "doc.default"},
	"POST /api/v1/print/document/{txn}/{id}/log":                 {LevelAuthenticated, "doc.default"},
	"POST /api/v1/print/document/{txn}/{id}/reprint-request":     {LevelAuthenticated, "doc.default"}, // Stage 130.16
	"GET /api/v1/print/templates/{id}/versions":                  {LevelAuthenticated, "doc.default"}, // Stage 130.16
	"GET /api/v1/gst/ewaybills":                                  {LevelAuthenticated, "doc.default"}, // Stage 130.16
	"GET /api/v1/marketplace/channels/{channel}/setup-check":     {LevelAuthenticated, "oms.default"}, // Stage 130.19
	"POST /api/v1/gst/ewaybills/{doctype}/{id}/{action}":         {LevelAuthenticated, "doc.default"}, // Stage 130.16
	"POST /api/v1/print/templates/{id}/versions/{version}":       {LevelAuthenticated, "doc.default"}, // Stage 130.16
	"GET /api/v1/print/history":                                  {LevelAuthenticated, "doc.default"},
	"GET /api/v1/print/catalog":                                  {LevelAuthenticated, "doc.default"},
	"GET /api/v1/procurement/purchase-order/{id}/excel":          {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/purchase-order/{id}/reconciliation": {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/purchase-jobs":                      {LevelAuthenticated, "procurement.default"}, // 474.8
	"GET /api/v1/procurement/purchase-jobs/{id}":                 {LevelAuthenticated, "procurement.default"}, // 474.8
	"GET /api/v1/reports/ask":                                    {LevelAuthenticated, "reports.default"},
	"GET /api/v1/reports/ask/words":                              {LevelAdmin, "reports.ask_words"},
	"POST /api/v1/reports/ask/words":                             {LevelAdmin, "reports.ask_words"},
	"DELETE /api/v1/reports/ask/words/{word}":                    {LevelAdmin, "reports.ask_words"},
	"GET /api/v1/reports/catalog":                                {LevelAuthenticated, "reports.default"},
	"GET /api/v1/reports/current-stock":                          {LevelAuthenticated, "reports.default"},
	"GET /api/v1/reports/drilldown/{id}":                         {LevelAuthenticated, "reports.default"},
	"GET /api/v1/reports/export/{id}":                            {LevelAuthenticated, "reports.default"},
	"GET /api/v1/reports/exports":                                {LevelAuthenticated, "reports.default"},
	"GET /api/v1/reports/gst-return-summary":                     {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/reports/gstr1-json":                             {LevelAuthenticated, "finance.statements"},
	"POST /api/v1/gstr2b/import":                                 {LevelAuthenticated, "finance.post"},
	"POST /api/v1/gstr2b/reconcile":                              {LevelAuthenticated, "finance.post"},
	"POST /api/v1/gstr2b/lines/{id}/decision":                    {LevelAuthenticated, "finance.post"},
	"GET /api/v1/einvoice/profiles":                              {LevelAuthenticated, "finance.statements"},
	"POST /api/v1/einvoice/profiles":                             {LevelAdmin, "admin.einvoice"},
	"POST /api/v1/einvoice/profiles/{gstin}/test":                {LevelAdmin, "admin.einvoice"},
	"GET /api/v1/einvoice/documents":                             {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/einvoice/documents/{id}":                        {LevelAuthenticated, "finance.statements"},
	"POST /api/v1/einvoice/documents/{id}/{action}":              {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/einvoice/badges/{doctype}":                      {LevelAuthenticated, ""},
	"GET /api/v1/einvoice/reconciliation":                        {LevelAuthenticated, "finance.statements"},
	"POST /api/v1/einvoice/run":                                  {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/reports/payables-ageing":                        {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/reports/receivables-ageing":                     {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/reports/run/{id}":                               {LevelAuthenticated, "reports.default"},
	"GET /api/v1/reports/runs/{id}":                              {LevelAuthenticated, "reports.default"},
	"GET /api/v1/reports/schedules":                              {LevelAuthenticated, "reports.default"},
	"GET /api/v1/reports/sales-register":                         {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/reports/vendor-ledger":                          {LevelAuthenticated, "finance.statements"},
	"GET /api/v1/rfq/quotes":                                     {LevelAuthenticated, "rfq.default"},
	"GET /api/v1/rfq/{id}/comparison":                            {LevelAuthenticated, "rfq.default"},
	"GET /api/v1/setup/status":                                   {LevelAuthenticated, "setup.default"},
	"GET /api/v1/admin/master-merges":                            {LevelAdmin, "admin.master-merges"},
	"POST /api/v1/admin/master-merges":                           {LevelAdmin, "admin.master-merges"},
	"POST /api/v1/admin/master-merges/{id}/undo":                 {LevelAdmin, "admin.master-merges"},
	"GET /api/v1/setup/path":                                     {LevelAuthenticated, "setup.default"}, // Stage 55.3
	"GET /api/v1/setup/path/{step}/history":                      {LevelAuthenticated, "setup.default"},
	"POST /api/v1/setup/path/{step}/note":                        {LevelAdmin, "admin.setup-path"},
	"GET /api/v1/golive/scope":                                   {LevelAdmin, "admin.golive"}, // Stage 47.12 / 49.17.3
	"POST /api/v1/golive/scope":                                  {LevelAdmin, "admin.golive"},
	"GET /api/v1/golive/graph":                                   {LevelAdmin, "admin.golive"},
	"POST /api/v1/golive/graph/scope":                            {LevelAdmin, "admin.golive"},
	"GET /api/v1/golive/packs/{pack}":                            {LevelAdmin, "admin.golive"},
	"POST /api/v1/golive/packs/{pack}/evidence":                  {LevelAdmin, "admin.golive"},
	"POST /api/v1/golive/packs/{pack}/waive":                     {LevelAdmin, "admin.golive"},
	"POST /api/v1/golive/packs/{pack}/waive/end":                 {LevelAdmin, "admin.golive"},
	"POST /api/v1/golive/packs/{pack}/signoff":                   {LevelAdmin, "admin.golive"},
	"GET /api/v1/stickers/documents":                             {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/stickers/history":                               {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/stickers/preview":                               {LevelAuthenticated, "stickers.default"},
	"GET /api/v1/system/environment":                             {LevelAuthenticated, "system.default"},
	"GET /api/v1/transfer/detail":                                {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/stock-requests":                                 {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/stock-requests/reasons":                         {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/transfer/allocation":                            {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/transfer/allocation/grn-sheet":                  {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/planning/proposals":                             {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/planning/runs":                                  {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/planning/runs/{id}":                             {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/planning/readiness":                             {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/planning/lines":                                 {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/unicommerce/credentials":                        {LevelAuthenticated, "oms.default"},
	"GET /api/v1/unicommerce/inventory-syncs":                    {LevelAuthenticated, "oms.default"},
	"GET /api/v1/unicommerce/orders":                             {LevelAuthenticated, "oms.default"},
	"GET /api/v1/version":                                        {LevelPublic, "version.default"},
	"GET /api/v1/branding":                                       {LevelPublic, "version.default"},
	"GET /api/v1/branding/logo":                                  {LevelPublic, "version.default"},
	"GET /api/v1/wms/batch/allocation-preview":                   {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/billing/charges":                            {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/billing/storage":                            {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/bin-replenishment/demand-driven":            {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/bin-replenishment/dynamic-pickface":         {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/bin-replenishment/suggestions":              {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/bin-replenishment/wave":                     {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/bin-contents":                               {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/cockpit":                                    {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/cycle-count/abc-plan":                       {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/cycle-count/plan":                           {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/cycle-count/session":                        {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/inbound-work":                               {LevelAuthenticated, "wms.default"}, // Stage 55.7
	"POST /api/v1/wms/yard/check-in":                             {LevelAuthenticated, "wms.default"}, // Stage 55.7
	"POST /api/v1/wms/yard/{id}/door":                            {LevelAuthenticated, "wms.default"}, // Stage 55.7
	"GET /api/v1/wms/outbound-work":                              {LevelAuthenticated, "wms.default"}, // Stage 55.8
	"POST /api/v1/wms/wave/from-selection":                       {LevelAuthenticated, "wms.default"}, // Stage 55.8
	"GET /api/v1/wms/labor/standard-preview":                     {LevelAuthenticated, "wms.default"}, // Stage 55.8
	"GET /api/v1/wms/billing/review":                             {LevelAuthenticated, "wms.default"}, // Stage 55.8
	"GET /api/v1/wms/facility/children":                          {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/facility/descendants":                       {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/labor/plan":                                 {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/loading/bol":                                {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/lpn/contents":                               {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/pack-template/resolve":                      {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/packing-validation":                         {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/pick-list":                                  {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/putaway/suggest-bin":                        {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/sortation/slots":                            {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/wave/monitor":                               {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/wave/pick-list":                             {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/wave/pick-confirm":                         {LevelAuthenticated, "wms.default"}, // Stage 130.13
	"POST /api/v1/wms/sortation/assign-wave":                     {LevelAuthenticated, "wms.default"}, // Stage 130.13
	"POST /api/v1/admin/api-credentials":                         {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/admin/api-credentials/{id}/rotate":             {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/admin/extension/hooks":                         {LevelAdmin, "admin.extension"},
	"POST /api/v1/admin/extension/token":                         {LevelAdmin, "admin.extension"},
	"POST /api/v1/admin/industry":                                {LevelAdmin, "admin.industry"},
	"GET /api/v1/admin/industry/lock":                            {LevelAdmin, "admin.industry"},
	"POST /api/v1/admin/patch/approve":                           {LevelAdmin, "admin.patch"},
	"POST /api/v1/admin/patch/reject":                            {LevelAdmin, "admin.patch"},
	"POST /api/v1/logs/system/resolve":                           {LevelAdmin, "admin.patch"}, // 206.3: the owner's fix list
	"POST /api/v1/admin/role-permissions":                        {LevelAdmin, "admin.role-permissions"},
	"POST /api/v1/admin/role-permissions/rollback":               {LevelAdmin, "admin.role-permissions"},
	"POST /api/v1/admin/roles":                                   {LevelAdmin, "admin.roles"},
	"POST /api/v1/admin/roles/stores":                            {LevelAdmin, "admin.roles"},
	"POST /api/v1/admin/roles/landing":                           {LevelAdmin, "admin.roles"},
	"POST /api/v1/admin/sandbox-tenants":                         {LevelAdmin, "admin.sandbox-tenants"},
	"POST /api/v1/admin/sandbox-tenants/{id}/reset":              {LevelAdmin, "admin.sandbox-tenants"},
	"POST /api/v1/admin/scale-test":                              {LevelAdmin, "admin.scale-test"},
	"POST /api/v1/admin/tenant/feature-flag":                     {LevelAdmin, "admin.tenant"},
	"POST /api/v1/admin/tenant/host-slug":                        {LevelAdmin, "admin.tenant"},
	"POST /api/v1/admin/tenant/module-entitlement":               {LevelAdmin, "admin.tenant"},
	"POST /api/v1/admin/tenant/package":                          {LevelAdmin, "admin.tenant"},
	"POST /api/v1/admin/tenant/provision":                        {LevelAdmin, "admin.tenant"},
	"POST /api/v1/admin/users":                                   {LevelAdmin, "admin.users"},
	"POST /api/v1/admin/users/location":                          {LevelAdmin, "admin.users"},
	"POST /api/v1/admin/users/reset-mfa":                         {LevelAdmin, "admin.users"},
	"POST /api/v1/admin/users/reset-password":                    {LevelAdmin, "admin.users"},
	"POST /api/v1/admin/users/status":                            {LevelAdmin, "admin.users"},
	"POST /api/v1/admin/users/supplier":                          {LevelAdmin, "admin.users"},
	"POST /api/v1/admin/users/stores":                            {LevelAdmin, "admin.users"},
	"POST /api/v1/approval/bulk-decide":                          {LevelAuthenticated, "approval.default"},
	"POST /api/v1/approval/decide-batch":                         {LevelAuthenticated, "approval.default"},
	"POST /api/v1/approval/decide":                               {LevelAuthenticated, "approval.default"},
	"POST /api/v1/approval/submit":                               {LevelAuthenticated, "approval.default"},
	"POST /api/v1/assets/capitalize":                             {LevelAuthenticated, "assets.manage"},
	"POST /api/v1/assets/adjust":                                 {LevelAuthenticated, "assets.manage"},
	"POST /api/v1/assets/cwip/capitalize":                        {LevelAuthenticated, "assets.manage"},
	"POST /api/v1/assets/cwip/start":                             {LevelAuthenticated, "assets.manage"},
	"POST /api/v1/assets/leases/{id}/activate":                   {LevelAuthenticated, "assets.manage"},
	"POST /api/v1/assets/leases/run":                             {LevelAuthenticated, "assets.manage"},
	"POST /api/v1/assets/depreciation/run":                       {LevelAuthenticated, "assets.manage"},
	"POST /api/v1/assets/dispose":                                {LevelAuthenticated, "assets.manage"},
	"POST /api/v1/assets/transfer":                               {LevelAuthenticated, "assets.manage"},
	"POST /api/v1/auth/forgot-password":                          {LevelPublic, "auth.default"},
	"POST /api/v1/auth/logout":                                   {LevelAuthenticated, "auth.default"},
	"POST /api/v1/auth/mfa/activate":                             {LevelAuthenticated, "auth.default"},
	"POST /api/v1/auth/mfa/enroll":                               {LevelAuthenticated, "auth.default"},
	"POST /api/v1/auth/mfa/verify":                               {LevelAuthenticated, "auth.default"},
	"POST /api/v1/auth/passkey/options":                          {LevelAuthenticated, "auth.default"},
	"POST /api/v1/auth/passkey/verify":                           {LevelAuthenticated, "auth.default"},
	"GET /api/v1/me/passkeys":                                    {LevelAuthenticated, "me.default"},
	"POST /api/v1/me/passkeys/options":                           {LevelAuthenticated, "me.default"},
	"POST /api/v1/me/passkeys":                                   {LevelAuthenticated, "me.default"},
	"DELETE /api/v1/me/passkeys/{id}":                            {LevelAuthenticated, "me.default"},
	"POST /api/v1/auth/reset-password":                           {LevelPublic, "auth.default"},
	"POST /api/v1/auth/operator-handoff":                         {LevelPublic, "auth.default"},
	"POST /api/v1/checkout":                                      {LevelAuthenticated, "checkout.default"},
	"POST /api/v1/clevertap/credentials":                         {LevelAuthenticated, "clevertap.default"},
	"POST /api/v1/crm/customer/merge":                            {LevelAuthenticated, "crm_loyalty.default"},
	// Stage 101: the CRM platform (handlers_crm_platform.go). The customer's
	// preference and feedback pages and provider callbacks are public, guarded
	// by their token, callback key or signature; senders hold credentials and
	// are administrator-only.
	"GET /api/v1/crm/meta":                         {LevelAuthenticated, "crm_loyalty.default"},
	"GET /api/v1/crm/dashboard":                    {LevelAuthenticated, "crm_loyalty.default"},
	"GET /api/v1/crm/customers":                    {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/customers/{id}":                   {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/customers/{id}/{part}":            {LevelAuthenticated, "crm_loyalty.default"},
	"GET /api/v1/crm/duplicates":                   {LevelAuthenticated, "crm_loyalty.default"},
	"POST /api/v1/crm/merges":                      {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/segments":                         {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/segments/{id}":                    {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/lists":                            {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/lifecycle":                        {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/templates":                        {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/templates/{id}":                   {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/templates/{id}/{part}":            {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/senders":                          {LevelAdmin, "crm_loyalty.default"},
	"/api/v1/crm/senders/{id}":                     {LevelAdmin, "crm_loyalty.default"},
	"/api/v1/crm/campaigns":                        {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/campaigns/{id}":                   {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/campaigns/{id}/{part}":            {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/campaign-runs/{id}/{action}":      {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/messages":                         {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/messages/{id}/{part}":             {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/journeys":                         {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/journeys/{id}":                    {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/journeys/{id}/{part}":             {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/surveys":                          {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/surveys/{id}":                     {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/surveys/{id}/{part}":              {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/tickets":                          {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/tickets/{id}":                     {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/tickets/{id}/{part}":              {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/conversations":                    {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/conversations/{id}":               {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/conversations/{id}/{part}":        {LevelAuthenticated, "crm_loyalty.default"},
	"POST /api/v1/crm/voucher-holds/{action}":      {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/referrals":                        {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/referrals/{id}/{part}":            {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/tasks":                            {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/tasks/{id}":                       {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/tasks/{id}/{action}":              {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/stores/{store}/slots":             {LevelAuthenticated, "crm_loyalty.default"},
	"GET /api/v1/crm/stores/{store}/slots/{day}":   {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/appointments":                     {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/appointments/{id}/{action}":       {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/holds":                            {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/holds/{id}/{action}":              {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/pipeline/{part}":                  {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/leads":                            {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/leads/{id}":                       {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/leads/{id}/{part}":                {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/opportunities":                    {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/opportunities/{id}":               {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/opportunities/{id}/{part}":        {LevelAuthenticated, "crm_loyalty.default"},
	"/api/v1/crm/public/preferences":               {LevelPublic, "crm_loyalty.default"},
	"POST /api/v1/crm/public/unsubscribe":          {LevelPublic, "crm_loyalty.default"},
	"/api/v1/crm/public/feedback":                  {LevelPublic, "crm_loyalty.default"},
	"/api/v1/crm/hooks/whatsapp":                   {LevelPublic, "crm_loyalty.default"},
	"/api/v1/crm/hooks/sms":                        {LevelPublic, "crm_loyalty.default"},
	"/api/v1/crm/hooks/email":                      {LevelPublic, "crm_loyalty.default"},
	"/api/v1/crm/hooks/webhook":                    {LevelPublic, "crm_loyalty.default"},
	"POST /api/v1/crm/loyalty-redemption/initiate": {LevelAuthenticated, "crm_loyalty.default"},
	"POST /api/v1/crm/loyalty-redemption/verify":   {LevelAuthenticated, "crm_loyalty.default"},
	"POST /api/v1/crm/voucher/redeem":              {LevelAuthenticated, "crm_loyalty.default"},
	"POST /api/v1/crm/voucher/validate":            {LevelAuthenticated, "crm_loyalty.default"},
	"POST /api/v1/dashboards/layouts":              {LevelAuthenticated, "reports.default"},
	"POST /api/v1/doc/{doctype}/{id}/reactivate":   {LevelAuthenticated, "doc.default"},
	"POST /api/v1/expenses/pay":                    {LevelAuthenticated, "expenses.manage"},
	"POST /api/v1/expenses/advance/pay":            {LevelAuthenticated, "expenses.manage"}, // 170.30
	"POST /api/v1/projects/milestone/complete":     {LevelAuthenticated, "finance.post"},    // 170.32
	"POST /api/v1/projects/revenue/run":            {LevelAuthenticated, "finance.post"},    // 170.33
	"POST /api/v1/expenses/verify":                 {LevelAuthenticated, "expenses.manage"},
	// Stage 55.15b: like /api/v1/doc, open to any signed-in role at the route;
	// each handler applies the parent document's own read/update rule.
	"POST /api/v1/attachments/{doctype}/{id}":                       {LevelAuthenticated, "attachments.default"},
	"GET /api/v1/attachments/{doctype}/{id}":                        {LevelAuthenticated, "attachments.default"},
	"GET /api/v1/attachments/{doctype}":                             {LevelAuthenticated, "attachments.default"},
	"GET /api/v1/attachments/file/{attachmentID}":                   {LevelAuthenticated, "attachments.default"},
	"DELETE /api/v1/attachments/file/{attachmentID}":                {LevelAuthenticated, "attachments.default"},
	"POST /api/v1/attachments/file/{attachmentID}/remove":           {LevelAuthenticated, "attachments.default"},
	"POST /api/v1/finance/bank-reconcile":                           {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/reconciliation/exceptions":                {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/periods/{id}/close-tasks/{task}/{action}": {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/periods/{id}/reopen-request":              {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/period-reopen/{request}/apply":            {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/periods/{id}/close-request":               {LevelAuthenticated, "finance.post"}, // 340.4
	"POST /api/v1/finance/period-close/{request}/apply":             {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/bank-reconciliation/lines/{id}/{action}":  {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/bank-reconciliation/rule-match":           {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/bank-statement/import":                    {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/credit-note/{id}/post":                    {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/debit-note/{id}/post":                     {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/fx-revaluation":                           {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/intercompany-transaction":                 {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/intercompany-transaction/{id}/retry-post": {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/journal-voucher":                          {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/journal-voucher/recurring":                {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/journal-voucher/{id}/retry-post":          {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/journal-voucher/{id}/reverse":             {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/landed-cost-voucher":                      {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/landed-cost-voucher/{id}/apply":           {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/charge-entries/bill":                      {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/payment-proposal":                         {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/payment-proposal/{id}/execute":            {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/payment-proposal/{id}/record-utr":         {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/payment-proposal/{id}/bank-response":      {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/tds/deposit":                              {LevelAuthenticated, "finance.post"}, // 340.8
	"POST /api/v1/finance/tds/deposit/{id}/challan":                 {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/tds/certificates":                         {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/tds/certificates/{id}/received":           {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/periods":                                  {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/periods/{id}/close":                       {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/periods/{id}/hold":                        {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/periods/{id}/release":                     {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/gstr1-filed/{month}":                      {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/gstr1-filed/{month}/unmark":               {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/set-off/{id}/reverse":                     {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/sales-invoice/{id}/post":                  {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/sales-invoice/{id}/settle":                {LevelAuthenticated, "finance.post"},
	"POST /api/v1/finance/sales-invoice/{id}/write-off":             {LevelAuthenticated, "finance.post"},        // 340.19
	"POST /api/v1/finance/tally-opening/preview":                    {LevelAuthenticated, "finance.post"},        // 340.10
	"POST /api/v1/finance/tally-opening/send":                       {LevelAuthenticated, "finance.post"},        // 340.10
	"GET /api/v1/finance/tally-opening":                             {LevelAuthenticated, "finance.default"},     // 340.10
	"POST /api/v1/finance/sales-invoice/{id}/payment-link":          {LevelAuthenticated, "finance.post"},        // 185.3
	"GET /api/v1/razorpay/credentials":                              {LevelAdmin, "admin.integrations"},          // 185.3
	"POST /api/v1/razorpay/credentials":                             {LevelAdmin, "admin.integrations"},          // 185.3
	"POST /api/v1/integration/razorpay/webhook":                     {LevelPublic, "finance.default"},            // 185.3 (public, HMAC)
	"POST /api/v1/integration/razorpay/subscription-webhook":        {LevelPublic, "finance.default"},            // 50.12 (public, HMAC)
	"POST /api/v1/admin/tenant/package/impact":                      {LevelAdmin, "admin.tenant"},                // 50.12
	"GET /api/v1/saas/subscription":                                 {LevelAdmin, "finance.default"},             // 50.12
	"GET /api/v1/admin/saas/plan":                                   {LevelAdmin, "admin.tenant"},                // 50.12
	"POST /api/v1/admin/saas/plan":                                  {LevelAdmin, "admin.tenant"},                // 50.12
	"POST /api/v1/admin/saas/subscribe":                             {LevelAdmin, "admin.tenant"},                // 50.12
	"POST /api/v1/admin/saas/reconcile":                             {LevelAdmin, "admin.tenant"},                // 50.12
	"GET /api/v1/admin/saas/costs":                                  {LevelAdmin, "admin.tenant"},                // 50.12
	"POST /api/v1/finance/receipts":                                 {LevelAuthenticated, "finance.post"},        // 140.12.5
	"GET /api/v1/finance/receipts":                                  {LevelAuthenticated, "finance.statements"},  // 140.12.5
	"GET /api/v1/finance/receipts/open-items":                       {LevelAuthenticated, "finance.statements"},  // 140.12.5
	"POST /api/v1/finance/sales-invoice/{id}/cancel":                {LevelAuthenticated, "finance.post"},        // 140.12.8
	"POST /api/v1/finance/acquirer-settlements/match":               {LevelAuthenticated, "finance.post"},        // 140.12.12
	"POST /api/v1/pim/channels/{code}/apply-pack":                   {LevelAuthenticated, "pim.default"},         // 140.12.22
	"GET /api/v1/crm/readiness":                                     {LevelAuthenticated, "crm_loyalty.default"}, // 140.12.26
	"POST /api/v1/crm/senders/{id}/test":                            {LevelAdmin, "crm_loyalty.default"},         // 140.12.26
	"GET /api/v1/crm/sender-presets":                                {LevelAdmin, "crm_loyalty.default"},         // 140.12.26
	"/api/v1/crm/meta-ads/accounts":                                 {LevelAdmin, "crm_loyalty.default"},         // 486.1: holds the client's Meta token
	"/api/v1/crm/meta-ads/accounts/{id}":                            {LevelAdmin, "crm_loyalty.default"},         // 486.1
	"POST /api/v1/crm/meta-ads/accounts/{id}/test":                  {LevelAdmin, "crm_loyalty.default"},         // 486.1
	"POST /api/v1/crm/meta-ads/accounts/{id}/pull":                  {LevelAdmin, "crm_loyalty.default"},         // 486.2
	"/api/v1/crm/hooks/meta-leads":                                  {LevelPublic, "crm_loyalty.default"},        // 486.4: Meta's signed lead webhook
	"POST /api/v1/fulfillment/return":                               {LevelAuthenticated, "wms.default"},
	"POST /api/v1/fulfillment/task/transition":                      {LevelAuthenticated, "wms.default"},
	"POST /api/v1/gst/calculate":                                    {LevelAuthenticated, "gst.default"},
	"POST /api/v1/hr/disburse-loan":                                 {LevelAuthenticated, "hr.payroll"},
	"POST /api/v1/hr/appraisals/{id}/calibrate":                     {LevelAuthenticated, "hr.default"},
	"POST /api/v1/hr/onboarding/{id}/steps":                         {LevelAuthenticated, "hr.default"},
	"POST /api/v1/hr/onboarding/{id}/create-login":                  {LevelAdmin, "hr.default"},         // 170.19
	"POST /api/v1/hr/job-offers/{id}/accept":                        {LevelAuthenticated, "hr.default"}, // 170.18
	"GET /api/v1/hr/certificates-expiring":                          {LevelAuthenticated, "hr.default"}, // 170.21
	"GET /api/v1/hr/people-analytics":                               {LevelAuthenticated, "hr.default"}, // 170.27
	"POST /api/v1/hr/post-payslip":                                  {LevelAuthenticated, "hr.payroll"},
	"POST /api/v1/hr/run-payroll":                                   {LevelAuthenticated, "hr.payroll"},
	"POST /api/v1/import/{doctype}":                                 {LevelAuthenticated, "import.default"},
	"POST /api/v1/import/{doctype}/detect-columns":                  {LevelAuthenticated, "import.default"}, // 419.2
	"GET /api/v1/import-jobs/{id}":                                  {LevelAuthenticated, "import.default"}, // Stage 55.11
	"GET /api/v1/import-jobs/{id}/failed-rows.csv":                  {LevelAuthenticated, "import.default"}, // Stage 55.11
	"POST /api/v1/import-jobs/{id}/resume":                          {LevelAuthenticated, "import.default"}, // Stage 55.11
	"POST /api/v1/import-batches":                                   {LevelAuthenticated, "import.default"},
	"GET /api/v1/import-batches":                                    {LevelAuthenticated, "import.default"},
	"GET /api/v1/import-batches/{id}":                               {LevelAuthenticated, "import.default"},
	"GET /api/v1/import-batches/{id}/rows":                          {LevelAuthenticated, "import.default"},
	"POST /api/v1/import-batches/{id}/validate":                     {LevelAuthenticated, "import.default"},
	"POST /api/v1/import-batches/{id}/preview":                      {LevelAuthenticated, "import.default"},
	"POST /api/v1/import-batches/{id}/approve":                      {LevelAuthenticated, "import.default"},
	"POST /api/v1/import-batches/{id}/commit":                       {LevelAuthenticated, "import.default"},
	"POST /api/v1/import-batches/{id}/reconcile":                    {LevelAuthenticated, "import.default"},
	"POST /api/v1/import-batches/{id}/discard":                      {LevelAuthenticated, "import.default"},
	"POST /api/v1/import-batches/{id}/resume":                       {LevelAuthenticated, "import.default"},
	"POST /api/v1/uploads":                                          {LevelAuthenticated, "import.default"},
	"GET /api/v1/uploads/{id}":                                      {LevelAuthenticated, "import.default"},
	"PUT /api/v1/uploads/{id}":                                      {LevelAuthenticated, "import.default"},
	"POST /api/v1/integration/bigcommerce/webhook/{channelCode}":    {LevelAuthenticated, "oms.default"},
	"POST /api/v1/integration/courier/{provider}/tracking":          {LevelAuthenticated, "oms.default"},
	"POST /api/v1/integration/retry":                                {LevelAuthenticated, "integration.default"},
	"POST /api/v1/integration/shopify/order":                        {LevelAuthenticated, "oms.default"},
	"POST /api/v1/integration/shopify/webhook":                      {LevelPublic, "oms.default"}, // Stage 99 (public, HMAC)
	"GET /api/v1/shopify/{channel}":                                 {LevelAuthenticated, "oms.default"},
	"GET /api/v1/shopify/{channel}/links":                           {LevelAuthenticated, "oms.default"},
	"GET /api/v1/shopify/{channel}/mismatch":                        {LevelAuthenticated, "oms.default"},
	"POST /api/v1/shopify/{channel}/credentials":                    {LevelAuthenticated, "oms.default"},
	"POST /api/v1/shopify/{channel}/settings":                       {LevelAuthenticated, "oms.default"},
	"POST /api/v1/shopify/{channel}/do/{action}":                    {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/orders/{id}/channel-change-done":              {LevelAuthenticated, "oms.default"},
	"POST /api/v1/integration/shopify/product/map":                  {LevelAuthenticated, "oms.default"},
	"POST /api/v1/integrations/clevertap/segment-sync":              {LevelAuthenticated, "crm_loyalty.default"},
	"POST /api/v1/jobs/{id}/cancel":                                 {LevelAuthenticated, "jobs.manage"}, // 49.3.1
	"POST /api/v1/jobs/{id}/retry":                                  {LevelAuthenticated, "jobs.manage"}, // 49.3.1
	"POST /api/v1/login":                                            {LevelPublic, "login.default"},
	"POST /api/v1/logs/browser-error":                               {LevelAuthenticated, "system.default"}, // 158.3: any signed-in browser reports its own errors
	"POST /api/v1/loyalty/redeem":                                   {LevelAuthenticated, "crm_loyalty.default"},
	"POST /api/v1/manufacturing/acknowledge-bom-variance":           {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/manufacturing/complete":                           {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/manufacturing/confirm-operation":                  {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/manufacturing/issue-material":                     {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/manufacturing/partial-complete":                   {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/manufacturing/record-actual-cost":                 {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/manufacturing/rework":                             {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/manufacturing/scrap":                              {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/manufacturing/subcontract-order/receive":          {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/manufacturing/subcontract-order/receive-lines":    {LevelAuthenticated, "manufacturing.default"}, // Stage 130.16
	"POST /api/v1/manufacturing/subcontract-order/charge":           {LevelAuthenticated, "manufacturing.default"}, // Stage 130.16
	"POST /api/v1/manufacturing/subcontract-order/send":             {LevelAuthenticated, "manufacturing.default"},
	"POST /api/v1/marketplace/channels/{channel}/credentials":       {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/channels/{channel}/pull-orders":       {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/channels/{channel}/push-status":       {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/channels/{channel}/sync-inventory":    {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/couriers/{provider}/awb":              {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/couriers/{provider}/cancel":           {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/couriers/{provider}/credentials":      {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/couriers/{provider}/pickup":           {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/couriers/{provider}/resolve":          {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/logistics/book":                       {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/logistics/manifest":                   {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/logistics/manifest/handover":          {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/logistics/rto":                        {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/logistics/tracking":                   {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/ndr/{id}/resolve":                     {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/settlement/reconcile":                 {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/sku-mappings":                         {LevelAuthenticated, "oms.default"},
	"POST /api/v1/me/change-password":                               {LevelAuthenticated, "me.default"},
	"POST /api/v1/me/mfa/recovery-codes/regenerate":                 {LevelAuthenticated, "me.default"},
	"POST /api/v1/me/mfa/reenroll":                                  {LevelAuthenticated, "me.default"},
	"POST /api/v1/me/mfa/reenroll/cancel":                           {LevelAuthenticated, "me.default"},
	"POST /api/v1/me/mfa/reenroll/confirm":                          {LevelAuthenticated, "me.default"},
	"POST /api/v1/me/mfa/devices/forget":                            {LevelAuthenticated, "me.default"},
	"POST /api/v1/me/working-store":                                 {LevelAuthenticated, "me.default"},
	"POST /api/v1/stock-locations":                                  {LevelAdmin, "admin.stock_locations"},
	"POST /api/v1/stock-locations/defaults":                         {LevelAdmin, "admin.stock_locations"},
	"POST /api/v1/stock-locations/move":                             {LevelAuthenticated, "inventory.default"},
	"GET /api/v1/inventory/dashboard":                               {LevelAuthenticated, "inventory.default"}, // Stage 88.5
	"GET /api/v1/inventory/stock":                                   {LevelAuthenticated, "inventory.default"}, // Stage 145
	"POST /api/v1/inventory/mrp-changes":                            {LevelAuthenticated, "inventory.default"}, // Stage 88.5
	"POST /api/v1/inventory/mrp-changes/{id}/cancel":                {LevelAuthenticated, "inventory.default"}, // Stage 88.5
	"POST /api/v1/inventory/adjustments":                            {LevelAuthenticated, "inventory.default"}, // Stage 88.5
	"POST /api/v1/inventory/adjustments/{id}/post":                  {LevelAuthenticated, "inventory.default"}, // Stage 88.5
	"POST /api/v1/inventory/adjustments/preview":                    {LevelAuthenticated, "inventory.default"}, // Stage 130.14
	"POST /api/v1/inventory/adjustments/{id}/reverse":               {LevelAuthenticated, "inventory.default"}, // Stage 130.14
	"GET /api/v1/inventory/pieces/{doctype}/{id}":                   {LevelAuthenticated, "inventory.default"}, // Stage 148.40
	"POST /api/v1/inventory/pieces/{doctype}/{id}/correct":          {LevelAuthenticated, "inventory.default"}, // Stage 148.40
	"GET /api/v1/inventory/piece-holds":                             {LevelAuthenticated, "inventory.default"}, // Stage 148.41
	"POST /api/v1/inventory/piece-holds":                            {LevelAuthenticated, "inventory.default"}, // Stage 148.41
	"POST /api/v1/inventory/piece-holds/release":                    {LevelAuthenticated, "inventory.default"}, // Stage 148.41
	"POST /api/v1/inventory/material-requests":                      {LevelAuthenticated, "inventory.default"}, // Stage 130.15
	"POST /api/v1/inventory/material-requests/{id}/issue":           {LevelAuthenticated, "inventory.default"}, // Stage 130.15
	"POST /api/v1/inventory/material-requests/{id}/return":          {LevelAuthenticated, "inventory.default"}, // Stage 130.15
	"POST /api/v1/inventory/challans":                               {LevelAuthenticated, "inventory.default"}, // Stage 130.16
	"POST /api/v1/inventory/challans/{id}/dispatch":                 {LevelAuthenticated, "inventory.default"}, // Stage 130.16
	"POST /api/v1/inventory/challans/{id}/return":                   {LevelAuthenticated, "inventory.default"}, // Stage 130.16
	"POST /api/v1/inventory/challans/{id}/cancel":                   {LevelAuthenticated, "inventory.default"}, // Stage 130.16
	"POST /api/v1/inventory/challans/{id}/write-off":                {LevelAuthenticated, "inventory.default"}, // Stage 130.16
	"POST /api/v1/lines/resolve":                                    {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/pos/walk-in-customer":                             {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/advances":                                     {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/advances/refund":                              {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/store-credit/otp/start":                       {LevelAuthenticated, "pos.default"}, // 403.11
	"POST /api/v1/pos/store-credit/otp/verify":                      {LevelAuthenticated, "pos.default"}, // 403.11
	"POST /api/v1/pos/lost-sales":                                   {LevelAuthenticated, "pos.default"}, // 323.17
	"POST /api/v1/stock-locations/stores":                           {LevelAdmin, "admin.stock_locations"},
	"POST /api/v1/meta/doctypes":                                    {LevelAuthenticated, "meta.default"},
	"POST /api/v1/meta/{doctype}/fields":                            {LevelAuthenticated, "meta.default"},
	"POST /api/v1/oms/gate-passes":                                  {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/gate-passes/{id}/complete":                    {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/gate-passes/{id}/discard":                     {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/gate-passes/{id}/issue":                       {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/gate-passes/{id}/update":                      {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/orders/bulk":                                  {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/settlements/reconcile":                        {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/settlements/{id}/dispute":                     {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/settlements/{id}/resolve":                     {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/settlements/{id}/write-off":                   {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/shipping-packages":                            {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/shipping-packages/{id}/cancel":                {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/shipping-packages/{id}/invoice":               {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/shipping-packages/{id}/split":                 {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/shipping-packages/{id}/update":                {LevelAuthenticated, "oms.default"},
	"POST /api/v1/oms/views":                                        {LevelAuthenticated, "oms.default"},
	"POST /api/v1/optimization/forecast":                            {LevelAuthenticated, "optimization.default"},
	"POST /api/v1/order-lines/{lineId}/hold":                        {LevelAuthenticated, "oms.default"},
	"POST /api/v1/order-lines/{lineId}/release-hold":                {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders":                                           {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/submit-assistant-draft":               {LevelAuthenticated, "ai_access.default"},
	"GET /api/v1/orders/assistant-drafts":                           {LevelAuthenticated, "ai_access.default"},
	"POST /api/v1/admin/ai-access/clients":                          {LevelAdmin, "admin.api-credentials"},
	"GET /api/v1/admin/ai-access/clients":                           {LevelAdmin, "admin.api-credentials"},
	"POST /api/v1/orders/{id}/cancel":                               {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/credit-notes":                         {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/edit":                                 {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/hold":                                 {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/lines":                                {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/lines/{lineId}/substitute":            {LevelAuthenticated, "oms.default"}, // 73.4.2.5
	"POST /api/v1/orders/{id}/payment":                              {LevelAuthenticated, "oms.default"}, // 73.4.2.3
	"POST /api/v1/oms/carrier-claims":                               {LevelAuthenticated, "oms.default"}, // 73.4.2.6
	"POST /api/v1/oms/carrier-claims/{id}/move":                     {LevelAuthenticated, "oms.default"}, // 73.4.2.6
	"POST /api/v1/oms/freight/reconcile":                            {LevelAuthenticated, "oms.default"}, // 73.4.2.7
	"POST /api/v1/orders/{id}/priority":                             {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/pickup":                               {LevelAuthenticated, "oms.default"}, // 332.16
	"POST /api/v1/orders/{id}/release-hold":                         {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/margin-release":                       {LevelAuthenticated, "oms.default"},
	"POST /api/v1/pricing/line":                                     {LevelAuthenticated, "pos.default"},
	"GET /api/v1/pricing/flags":                                     {LevelAuthenticated, "oms.default"},
	"POST /api/v1/pricing/endings/preview":                          {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pricing/endings/apply":                            {LevelAuthenticated, "pos.default"},
	"POST /api/v1/orders/{id}/release-to-fulfillment":               {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/convert-to-bill":                      {LevelAuthenticated, "oms.default"}, // 346.8
	"POST /api/v1/orders/{id}/replacement":                          {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/split":                                {LevelAuthenticated, "oms.default"},
	"POST /api/v1/orders/{id}/switch-facility":                      {LevelAuthenticated, "oms.default"},
	"POST /api/v1/pim/barcode/generate":                             {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/bulk-edit":                                    {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/catalogs/{id}/rotate-share-token":             {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/items/merge":                                  {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/channels/{code}/credentials":                  {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/channels/{code}/pull-state":                   {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/content/{id}/rollback":                        {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/export-templates/{id}/run":                    {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/channel-templates/load":                       {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/channel-templates/{id}/coverage":               {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/feeds/{id}/run":                               {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/design-values":                                 {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/design-values":                                {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/market-harvest":                                {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/market-harvest/runs":                          {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/market-harvest/reparse":                       {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/stewardship":                                   {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/stewardship/{attribute}":                       {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/category-rules":                                {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/media-order":                                   {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/media-order":                                  {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/design-tags":                                  {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/checklists":                                    {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/checklists":                                   {LevelAuthenticated, "pim.default"},
	"GET /api/v1/pim/checklists/{id}":                               {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/import-schedules/{id}/rotate-hook-token":      {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/import-templates/{id}/import":                 {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/import-templates/{id}/preview":                {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/import/hook":                                  {LevelPublic, "pim.default"},
	"POST /api/v1/pim/import/{doctype}/preview":                     {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/media/bulk-upload":                            {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/media/upload":                                 {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/media/{id}/deactivate":                        {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/media/{id}/metadata":                          {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/assortment/bulk":                              {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/publish":                                      {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/task-templates/{code}/instantiate":            {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/tasks":                                        {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/tasks/bulk":                                   {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/tasks/{id}/{action}":                          {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/translations/seed":                            {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/workflow-runs/bulk":                           {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/workflow-runs/{id}/action":                    {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/workflows/{code}/start":                       {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pinelabs/credentials":                             {LevelAuthenticated, "pinelabs.default"},
	"POST /api/v1/pinelabs/reconcile":                               {LevelAuthenticated, "pinelabs.default"},
	"POST /api/v1/pinelabs/transaction":                             {LevelAuthenticated, "pinelabs.default"},
	"POST /api/v1/pos/offers/item-lists":                            {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/offers/preview":                               {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/quote":                                        {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/payment/confirm":                              {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/payment/void":                                 {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/loyalty/redemption/start":                     {LevelAuthenticated, "pos.default"},       // Stage 73.1.4
	"POST /api/v1/pos/loyalty/redemption/verify":                    {LevelAuthenticated, "pos.default"},       // Stage 73.1.4
	"GET /api/v1/pos/loyalty/redemption/status":                     {LevelAuthenticated, "pos.default"},       // Stage 73.1.4
	"GET /api/v1/pos/customer-context":                              {LevelAuthenticated, "pos.default"},       // Stage 73.3.2
	"GET /api/v1/pos/bought-together":                               {LevelAuthenticated, "pos.default"},       // 496.10
	"POST /api/v1/pos/session/cash-movement":                        {LevelAuthenticated, "pos.default"},       // Stage 73.2.7
	"POST /api/v1/pos/session/takeover":                             {LevelAuthenticated, "pos.default"},       // Stage 73.2.7
	"GET /api/v1/pos/session/summary":                               {LevelAuthenticated, "pos.default"},       // Stage 73.2.7
	"POST /api/v1/pos/held-bills":                                   {LevelAuthenticated, "pos.default"},       // Stage 73.2.5
	"GET /api/v1/pos/held-bills":                                    {LevelAuthenticated, "pos.default"},       // Stage 73.2.5
	"POST /api/v1/pos/held-bills/{id}/{action}":                     {LevelAuthenticated, "pos.default"},       // Stage 73.2.5
	"POST /api/v1/pos/exchange/start":                               {LevelAuthenticated, "pos.default"},       // Stage 73.2.6
	"POST /api/v1/pos/bills/{id}/cancel":                            {LevelAuthenticated, "pos.default"},       // Stage 130.9 (role checked in the engine)
	"GET /api/v1/pos/bills/{id}/correction":                         {LevelAuthenticated, "pos.default"},       // ask 476.2
	"POST /api/v1/pos/bills/{id}/correct":                           {LevelAuthenticated, "pos.default"},       // ask 476.2 (role and till checked in the engine)
	"POST /api/v1/pos/gift-card/issue":                              {LevelAuthenticated, "pos.default"},       // Stage 72.8
	"POST /api/v1/pos/gift-card/balance":                            {LevelAuthenticated, "pos.default"},       // Stage 72.8
	"POST /api/v1/stored-value/cards":                               {LevelAuthenticated, "pos.default"},       // Stage 72.8, manager-only in handler
	"POST /api/v1/stored-value/cards/action":                        {LevelAuthenticated, "pos.default"},       // Stage 72.8, manager-only in handler
	"POST /api/v1/inventory/consumption":                            {LevelAuthenticated, "inventory.default"}, // Stage 72.6, manager-only in handler
	"GET /api/v1/inventory/consumption/book":                        {LevelAuthenticated, "inventory.default"}, // Stage 72.6
	"GET /api/v1/inventory/item-setup":                              {LevelAuthenticated, "doc.default"},       // Stage 89, Item read in handler
	"PUT /api/v1/inventory/item-setup/fields":                       {LevelAuthenticated, "doc.default"},       // Stage 89, admin-only in handler
	"POST /api/v1/inventory/item-setup/fields/list":                 {LevelAuthenticated, "doc.default"},       // Stage 89, admin-only in handler
	"GET /api/v1/inventory/item-attributes":                         {LevelAuthenticated, "doc.default"},       // Stage 89, Item read in handler
	"GET /api/v1/inventory/attribute-map/suggest":                   {LevelAuthenticated, "doc.default"},       // Stage 89
	"POST /api/v1/inventory/treatment-correction/preview":           {LevelAuthenticated, "doc.default"},       // Stage 89.8, admin-only in handler
	"POST /api/v1/inventory/treatment-correction/apply":             {LevelAuthenticated, "doc.default"},       // Stage 89.8, admin-only in handler
	"POST /api/v1/inventory/attribute-value":                        {LevelAuthenticated, "doc.default"},       // Stage 89, ItemAttribute update/create in handler
	"POST /api/v1/pos/price-override":                               {LevelAuthenticated, "pos.price_override"},
	"POST /api/v1/pos/offline-heartbeat":                            {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/till-series":                                  {LevelAuthenticated, "pos.default"}, // 76.10
	"GET /api/v1/pos/offline-sales":                                 {LevelAuthenticated, "pos.offline_validate"},
	"GET /api/v1/pos/offline-sales/{id}":                            {LevelAuthenticated, "pos.offline_validate"},
	"POST /api/v1/pos/offline-sales/{id}/validate":                  {LevelAuthenticated, "pos.offline_validate"},
	"POST /api/v1/pos/offline-sales/{id}/reject":                    {LevelAuthenticated, "pos.offline_validate"},
	"POST /api/v1/pos/session/close":                                {LevelAuthenticated, "pos.default"},
	"POST /api/v1/pos/session/open":                                 {LevelAuthenticated, "pos.default"},
	"POST /api/v1/print/qz/log":                                     {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/print/agent/log":                                  {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/print/qz/payload":                                 {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/print/agent/payload":                              {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/print/qz/assignments":                             {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/print/agent/assignments":                          {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/print/qz/sign":                                    {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/print/agent/sign":                                 {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/procurement/convert-requisition":                  {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/combine-requisitions":                 {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-jobs":                        {LevelAuthenticated, "procurement.default"}, // 474.8
	"POST /api/v1/procurement/purchase-jobs/{id}/transfer":          {LevelAuthenticated, "procurement.default"}, // 474.8
	"POST /api/v1/procurement/purchase-order/preview":               {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/purchase-returns/context":              {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-returns/{id}/post":           {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/send":             {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/short-close":      {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/cancel":           {LevelAuthenticated, "procurement.default"}, // 484.3
	"POST /api/v1/procurement/vendor-invoice/match":                 {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/contract/{id}/activate":               {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/contract/{id}/close":                  {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/contract/{id}/summary":                 {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/service-entry/{id}/accept":            {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/service-entry/po/{id}":                 {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/vendor-invoice/pay":                   {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/vendor-invoice/pay-with-tds":          {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/expense-bills":                        {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/expense-bills/{id}/link-po":           {LevelAuthenticated, "finance.post"},
	"GET /api/v1/procurement/expense-bills":                         {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/finance/summary-invoices/preview":                  {LevelAuthenticated, "finance.default"},
	"POST /api/v1/finance/summary-invoices":                         {LevelAuthenticated, "finance.post"},
	"GET /api/v1/procurement/dropship-lines":                        {LevelAuthenticated, "wholesale.default"},
	"POST /api/v1/procurement/dropship-confirm":                     {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/vendor-advances":                      {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/vendor-advances/{id}/apply":           {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/vendor-advances/{id}/refund":          {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/vendor-advances/{id}/cancel":          {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/vendor-rebates/calculate":             {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/vendor-rebates/{id}/submit":           {LevelAuthenticated, "finance.post"},
	"POST /api/v1/procurement/vendor-rebates/{id}/settle":           {LevelAuthenticated, "finance.post"},
	"POST /api/v1/quality/coa":                                      {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/coa/{id}/reject":                          {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/coa/{id}/release":                         {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/maintenance-order/{id}/cancel":            {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/maintenance-order/{id}/complete":          {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/maintenance-order/{id}/start":             {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/ncr":                                      {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/ncr/{id}/close":                           {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/ncr/{id}/investigate":                     {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/ncr/{id}/plan-corrective-action":          {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/scar":                                     {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/scar/{id}/step":                           {LevelAuthenticated, "quality.default"},
	"GET /api/v1/quality/aql-plan":                                  {LevelAuthenticated, "quality.default"},
	"POST /api/v1/quality/inspection":                               {LevelAuthenticated, "quality.default"}, // Stage 55.13
	"POST /api/v1/quality/inspection/{id}/dispose":                  {LevelAuthenticated, "quality.default"}, // Stage 55.13
	"POST /api/v1/quality/maintenance-order/{id}/schedule":          {LevelAuthenticated, "quality.default"}, // Stage 55.13
	"POST /api/v1/quality/maintenance-order":                        {LevelAuthenticated, "quality.default"}, // Stage 55.13
	"POST /api/v1/refunds/{id}/approve":                             {LevelAuthenticated, "oms.default"},
	"POST /api/v1/refunds/{id}/process":                             {LevelAuthenticated, "oms.default"},
	"POST /api/v1/refunds/{id}/reject":                              {LevelAuthenticated, "oms.default"},
	"POST /api/v1/reports/export":                                   {LevelAuthenticated, "reports.default"},
	"POST /api/v1/reports/export/{id}/cancel":                       {LevelAuthenticated, "reports.default"},
	"POST /api/v1/reports/schedules/{kind}/{id}/{action}":           {LevelAuthenticated, "reports.default"},
	"POST /api/v1/reserve":                                          {LevelAuthenticated, "reserve.default"},
	"GET /api/v1/returns/eligibility":                               {LevelAuthenticated, "oms.default"},
	"POST /api/v1/returns":                                          {LevelAuthenticated, "oms.default"},
	"POST /api/v1/returns/{id}/approve":                             {LevelAuthenticated, "oms.default"},
	"POST /api/v1/returns/{id}/qc":                                  {LevelAuthenticated, "oms.default"},
	"POST /api/v1/returns/{id}/receive":                             {LevelAuthenticated, "oms.default"},
	"POST /api/v1/returns/{id}/reject":                              {LevelAuthenticated, "oms.default"},
	"POST /api/v1/returns/{id}/reverse-pickup":                      {LevelAuthenticated, "oms.default"},
	"POST /api/v1/rfq/select-quote":                                 {LevelAuthenticated, "rfq.default"},
	"POST /api/v1/rfq/save":                                         {LevelAuthenticated, "rfq.default"},
	"POST /api/v1/rfq/{id}/invite":                                  {LevelAuthenticated, "rfq.default"},
	"POST /api/v1/rfq/{id}/decline":                                 {LevelAuthenticated, "rfq.default"},
	"POST /api/v1/rfq/{id}/quote":                                   {LevelAuthenticated, "rfq.default"},
	"POST /api/v1/rfq/{id}/award":                                   {LevelAuthenticated, "rfq.default"},
	// 47.8.2: a browser posts a CSP violation report with no Authorization
	// header (and, for a report-to endpoint, as an uncredentialed request), so
	// this cannot be LevelAuthenticated without discarding every report the
	// policy is being rolled out to collect. handleCSPReport reads a bounded
	// body, logs only a sanitized directive/blocked-class/line triple, and
	// returns 204 regardless - it stores nothing and reads no tenant data.
	"POST /api/v1/security/csp-report":                                 {LevelPublic, "security.default"},
	"POST /api/v1/service/ticket":                                      {LevelAuthenticated, "service.default"},
	"POST /api/v1/service/ticket/{id}/assign":                          {LevelAuthenticated, "service.default"},
	"POST /api/v1/service/ticket/{id}/cancel":                          {LevelAuthenticated, "service.default"},
	"POST /api/v1/service/ticket/{id}/close":                           {LevelAuthenticated, "service.default"},
	"POST /api/v1/service/ticket/{id}/resolve":                         {LevelAuthenticated, "service.default"},
	"POST /api/v1/service/ticket/{id}/start":                           {LevelAuthenticated, "service.default"},
	"POST /api/v1/stickers/print":                                      {LevelAuthenticated, "stickers.default"},
	"POST /api/v1/transfer/allocation":                                 {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/transfer/allocation/decide":                          {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/transfer/approve-direct":                             {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/transfer/cancel":                                     {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/transfer/cancel-lines":                               {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/stock-requests":                                      {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/stock-requests/sources":                              {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/stock-requests/accept":                               {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/stock-requests/reject":                               {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/stock-requests/auto-run":                             {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/procurement/purchase-order/{id}/line/{n}/control":    {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/line/{n}/stop":       {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/line/{n}/close-rest": {LevelAuthenticated, "procurement.default"},
	"/api/v1/procurement/vendor-link/public":                           {LevelPublic, "procurement.default"},
	"/api/v1/procurement/vendor-link/public/proposal":                  {LevelPublic, "procurement.default"},
	"/api/v1/procurement/vendor-link/public/invoice":                   {LevelPublic, "procurement.default"},
	"GET /api/v1/procurement/purchase-order/{id}/vendor-link":          {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/vendor-link":         {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/purchase-order/{id}/vendor-link/revoke":  {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/vendor-link/proposal/{id}/apply":         {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/vendor-link/proposal/{id}/reject":        {LevelAuthenticated, "procurement.default"},
	"GET /api/v1/procurement/vendor-link/file/{id}":                    {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/procurement/vendor-link/file/{id}/review":            {LevelAuthenticated, "procurement.default"},
	"POST /api/v1/transfer/dispatch":                                   {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/transfer/receive":                                    {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/transfer/return":                                     {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/transfer/submit":                                     {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/planning/proposals/generate":                         {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/planning/proposals/approve":                          {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/planning/proposals/reject":                           {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/planning/runs":                                       {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/planning/readiness/exclude":                          {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/planning/readiness/clear":                            {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/planning/daily-position/rebuild":                     {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/planning/lines/{id}/review":                          {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/planning/lines/approve":                              {LevelAuthenticated, "inventory.default"},
	"POST /api/v1/unicommerce/credentials":                             {LevelAuthenticated, "oms.default"},
	"POST /api/v1/unicommerce/order":                                   {LevelAuthenticated, "oms.default"},
	"POST /api/v1/wms/batch/consume":                                   {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/batch/expiry-sweep":                              {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/batch/putaway":                                   {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/batch/status":                                    {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/billing/charges":                                 {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/billing/invoices":                                {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/billing/storage/capture":                         {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/billing/storage/snapshot":                        {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/bin-replenishment/dynamic-pickface/apply":        {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/bin-replenishment/execute":                       {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/bin-move":                                        {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/bin-generator":                                   {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/bundles/{operation}":                             {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cartonization/suggest":                           {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cartonization/suggest-v2":                        {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/condition-transition":                            {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cross-dock/check":                                {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cross-dock/planned-putaway":                      {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cross-dock/putaway":                              {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cycle-count/post-adjustment":                     {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cycle-count/reconcile":                           {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cycle-count/recount/request":                     {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cycle-count/recount/submit":                      {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/cycle-count/variance-reason":                     {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/facility/copy":                                   {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/hold/place":                                      {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/loading/complete":                                {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/loading/create":                                  {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/loading/depart":                                  {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/loading/scan":                                    {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/lpn/assign":                                      {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/lpn/deconsolidate":                               {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/owner/assign-warehouse":                          {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/owner/mixed-locations":                            {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/owner-stock/assign":                              {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/owner-stock/consume":                             {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/owner-stock/correct":                             {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/order-owner":                                     {LevelAuthenticated, "wms.default"},
	"GET /api/v1/wms/owner-availability":                               {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/pack-complete":                                   {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/pack-scan":                                       {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/physical-inventory/cancel":                       {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/physical-inventory/close":                        {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/physical-inventory/reconcile":                    {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/physical-inventory/start":                        {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/physical-inventory/submit-count":                 {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/pick-scan":                                       {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/putaway":                                         {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/robotics/event":                                  {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/serial/putaway":                                  {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/serial/status":                                   {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/short-pick":                                      {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/sortation/assign":                                {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/sortation/clear":                                 {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/sortation/confirm":                               {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/sortation/provision-slots":                       {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/tasks/next":                                      {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/tasks/transition":                                {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/work-queue":                                      {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/piece-codes":                                     {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/transfer/pack":                                   {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/vas/complete":                                    {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/vas/create":                                      {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/wave/assign":                                     {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/wave/create":                                     {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/wave/template/run":                               {LevelAuthenticated, "wms.default"},
	"POST /api/v1/wms/wave/transition":                                 {LevelAuthenticated, "wms.default"},
	"PUT /api/v1/admin/api-credentials/{id}/limits":                    {LevelAdmin, "admin.api-credentials"},
	"PUT /api/v1/admin/settings":                                       {LevelAdmin, "admin.settings"},
	"POST /api/v1/admin/branding/logo":                                 {LevelAdmin, "admin.settings"},
	"DELETE /api/v1/admin/branding/logo":                               {LevelAdmin, "admin.settings"},
	"PUT /api/v1/me":                                                   {LevelAuthenticated, "me.default"},
	"PUT /api/v1/meta/{doctype}/fields/{id}":                           {LevelAuthenticated, "meta.default"},

	// Stage 60.6 platform data console: LevelAdmin here, narrowed to the
	// ERP_PLATFORM_OPERATORS allowlist inside each handler.
	"GET /api/v1/platform/me":                                        {LevelAdmin, "platform.console"},
	"GET /api/v1/platform/tenants":                                   {LevelAdmin, "platform.console"},
	"GET /api/v1/platform/control-panel":                             {LevelAdmin, "platform.console"},
	"POST /api/v1/platform/tenants/{tenant}/status":                  {LevelAdmin, "platform.console"},
	"POST /api/v1/platform/tenants/{tenant}/trial":                   {LevelAdmin, "platform.console"},
	"POST /api/v1/platform/tenants/{tenant}/open":                    {LevelAdmin, "platform.console"},
	"POST /api/v1/platform/query-baseline":                           {LevelAdmin, "platform.console"},
	"POST /api/v1/platform/tenants/{tenant}/query-plan":              {LevelAdmin, "platform.console"},
	"GET /api/v1/platform/tenants/{tenant}/query-schema":             {LevelAdmin, "platform.console"},
	"GET /api/v1/platform/tenants/{tenant}/attribute-library":        {LevelAdmin, "platform.console"},
	"POST /api/v1/platform/tenants/{tenant}/attribute-library":       {LevelAdmin, "platform.console"},
	"POST /api/v1/platform/tenants/{tenant}/attribute-library/rules": {LevelAdmin, "platform.console"},
	"GET /api/v1/platform/tenants/{tenant}/tables":                   {LevelAdmin, "platform.console"},
	"GET /api/v1/platform/tenants/{tenant}/tables/{table}":           {LevelAdmin, "platform.console"},
	"POST /api/v1/platform/tenants/{tenant}/tables/{table}/row":      {LevelAdmin, "platform.console"},
	"GET /api/v1/platform/tenants/{tenant}/records":                  {LevelAdmin, "platform.console"},
	"GET /api/v1/platform/tenants/{tenant}/records/{doctype}":        {LevelAdmin, "platform.console"},
	"POST /api/v1/platform/tenants/{tenant}/records/{doctype}/{id}":  {LevelAdmin, "platform.console"},

	"GET /api/v1/admin/setup-workbook/template":       {LevelAdmin, "admin.setup-workbook"},
	"GET /api/v1/admin/setup-workbook/export":         {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/setup-workbook/preview":       {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/setup-workbook/apply":         {LevelAdmin, "admin.setup-workbook"},
	"GET /api/v1/admin/setup-workbook/runs":           {LevelAdmin, "admin.setup-workbook"},
	"GET /api/v1/admin/setup-workbook/runs/{id}":      {LevelAdmin, "admin.setup-workbook"},
	"GET /api/v1/admin/setup-workbook/runs/{id}/file": {LevelAdmin, "admin.setup-workbook"},
	"GET /api/v1/admin/migration/runs":                {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/runs":               {LevelAdmin, "admin.setup-workbook"},
	"GET /api/v1/admin/migration/runs/{id}":           {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/runs/{id}/detect":   {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/runs/{id}/confirm":  {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/runs/{id}/continue": {LevelAdmin, "admin.setup-workbook"},
	// 419.8: history; posting, closing figures, stock values and finish also need finance.post (handler).
	"GET /api/v1/admin/migration/history":                    {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/history":                   {LevelAdmin, "admin.setup-workbook"},
	"GET /api/v1/admin/migration/history/{id}":               {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/history/{id}/check":        {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/history/{id}/discard":      {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/history/{id}/post":         {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/history/{id}/closing":      {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/history/{id}/stock-values": {LevelAdmin, "admin.setup-workbook"},
	"POST /api/v1/admin/migration/history/{id}/finish":       {LevelAdmin, "admin.setup-workbook"},
	"GET /api/v1/admin/migration/history/{id}/documents":     {LevelAdmin, "admin.setup-workbook"},

	"GET /api/v1/marketplace/channels/{channel}/listings":              {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/channels/{channel}/listings/pull":        {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/channels/{channel}/listings/link-preview": {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/channels/{channel}/listings/link":        {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/channels/{channel}/listings/stock-sync":  {LevelAuthenticated, "oms.default"},
	"GET /api/v1/oms/online-selling":                                   {LevelAuthenticated, "oms.default"}, // 405.4
	"POST /api/v1/oms/online-selling/stock-sync":                       {LevelAuthenticated, "oms.default"}, // 405.4, admin in the handler
	"POST /api/v1/oms/online-selling/csv":                              {LevelAuthenticated, "oms.default"}, // 405.4, admin in the handler
	"GET /api/v1/oms/channels-dashboard":                               {LevelAuthenticated, "oms.default"}, // 405.5
	"GET /api/v1/oms/channels-dashboard/{channel}/drift":               {LevelAuthenticated, "oms.default"}, // 405.5
	// 402.4: file channels; the layout change checks for an administrator in its handler.
	"GET /api/v1/marketplace/channels/{channel}/file-profile":         {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/channels/{channel}/file-profile":        {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/channels/{channel}/file-profile/sample": {LevelAuthenticated, "oms.default"},
	"POST /api/v1/marketplace/channels/{channel}/order-file":          {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/channels/{channel}/stock-sheet":          {LevelAuthenticated, "oms.default"},
	"GET /api/v1/marketplace/channels/{channel}/dispatch-sheet":       {LevelAuthenticated, "oms.default"},
	"POST /api/v1/pim/product-sheet/preview":                          {LevelAuthenticated, "pim.default"},
	"POST /api/v1/pim/product-sheet/import":                           {LevelAuthenticated, "pim.default"},
}

// capabilityLookupMux exists only to recover the registered pattern string
// for an in-flight request (Go 1.22's {param}/{param...} matching, the exact
// rules routes.go's real registrations already use). It is NOT
// http.DefaultServeMux: routes.go's Run() - the only code that actually
// registers onto DefaultServeMux - is the server's real entrypoint and is
// never invoked by a unit test (it blocks on ListenAndServe and starts every
// background worker), so DefaultServeMux is empty in every test binary and
// .Handler(r) would report no match for every request, denying everything.
// This mux is built once, lazily, straight from routeCapabilities' own keys
// - the same ~450 pattern strings routes.go registers - with a no-op
// handler, so it is populated identically whether this runs inside the real
// server or a handler test that calls apiMiddleware(handler) directly with
// no server ever started. TestEveryAPIMiddlewareRouteIsClassified/
// TestNoStaleRouteCapabilityEntries (route_capabilities_test.go) are what
// keep this set identical to routes.go's real registrations - this map does
// not re-derive that guarantee, it relies on it.
var (
	capabilityLookupMux     *http.ServeMux
	capabilityLookupMuxOnce sync.Once
)

func matchedRoutePattern(r *http.Request) string {
	capabilityLookupMuxOnce.Do(func() {
		capabilityLookupMux = http.NewServeMux()
		noop := func(http.ResponseWriter, *http.Request) {}
		for pattern := range routeCapabilities {
			capabilityLookupMux.HandleFunc(pattern, noop)
		}
	})
	_, pattern := capabilityLookupMux.Handler(r)
	return pattern
}

// capabilityRoleAllowlist restricts a Capability beyond plain "authenticated"
// - present only for the categories 47.1.2 names explicitly. Absence from
// this map means no restriction beyond the route's RouteAccessLevel (an
// Authenticated-level route stays reachable by any signed-in role, exactly
// today's behavior; an Admin-level route is Super-Admin-only regardless of
// this map, checked separately in checkRouteCapability).
//
// Role choices below (Super Admin, or Super Admin + Store Manager) are
// deliberately conservative given the ACTUAL role model today - only three
// built-in roles exist (engines/roles.go: Super Admin, Store Manager,
// Cashier) plus tenant-defined custom roles this code cannot reason about
// specifically. Store Manager is included only where the frontend already
// treats the capability as open to every role (public/app.js's
// 'menu-finance'/'menu-assets'/'menu-expenses' carry no adminOnly flag,
// unlike 'menu-audit-logs'/'menu-system-status' which already do) - so
// including Store Manager here changes nothing for that role while still
// closing the audit's specific Cashier finding; a custom/unrecognised role
// is denied by default, same fail-closed posture as Cashier. A real,
// task-derived role template set is 47.1.5's job, not guessed here.
// Stage 47.1.5 replaced the hand-written map that used to sit here with one
// derived from the role templates (engines/role_templates.go), so a template
// edit and a route check cannot disagree. restrictedCapabilities names WHICH
// capabilities are enforced beyond "authenticated" - deliberately still just
// the six 47.1.2 identified, because widening enforcement to every capability
// at once would change the behavior of ~450 routes in one step with no
// evidence that the templates' module grants are right for each. The
// templates now decide WHO holds each of the six; extending the list is a
// reviewed, per-capability step.
// Stage 47.2.3 adds pos.price_override as the seventh. It is a new capability
// on a new route, not a widening of an existing one, so it carries none of the
// "changes the behavior of ~450 routes in one step" risk the paragraph above
// is guarding against: before this stage there WAS no price-override command
// - a cashier simply typed a lower price - so every role's access to it is
// being decided for the first time here rather than reduced.
// devOnlyCapabilities are the LevelAdmin areas that stay Super Admin only
// (Stage 125.6): the platform's developer and cross-client tools. Every other
// LevelAdmin route is a client's own administration, which its Admin holds.
var devOnlyCapabilities = map[string]bool{
	"platform.console": true, "admin.tenant": true, "admin.tenants": true,
	"admin.tenant-usage": true, "admin.sandbox-tenants": true, "admin.modules": true,
	"admin.packages": true, "admin.extension": true, "admin.patch": true,
	"admin.scale-test": true,
}

var restrictedCapabilities = []string{
	"audit.logs", "system.logs", "finance.statements",
	"assets.manage", "hr.payroll", "expenses.manage",
	"pos.price_override",
	"pos.offline_validate", // Stage 49.5.6a: POS > Offline Sales, new routes
	// 140.12.9: posting and settling money documents - invoices, receipts,
	// notes, journals, bank reconciliation, period close, payments.
	"finance.post",
	// 49.3.1: the background-job list shows every job's last error, and retry /
	// cancel re-drive or stop deliveries, exports and postings. Both were open to
	// every signed-in role (the SoD catalog's connector-secret-and-event-replay
	// note). Only the Logs screen uses them.
	"jobs.view", "jobs.manage",
}

// supplierCapabilities is every capability a Supplier login may use (168.4).
var supplierCapabilities = map[string]bool{
	"supplier_portal.default": true, "me.default": true, "auth.default": true, "meta.default": true,
	"doc.default": true, "attachments.default": true, "images.default": true, "help.default": true,
	"localization.default": true, "labels.default": true,
}

// supplierRoutes are single routes a Supplier keeps although their capability
// is closed to it: Submit for approval on its own SupplierSubmission (26.4.10).
var supplierRoutes = map[string]bool{
	"POST /api/v1/approval/submit": true,
}

var capabilityRoleAllowlist = func() map[string][]string {
	out := make(map[string][]string, len(restrictedCapabilities))
	for _, capability := range restrictedCapabilities {
		// RolesWithCapability returns canonical template names AND their
		// legacy names, so a stored "Store Manager"/"HR/Admin" role still
		// resolves through the template that governs it.
		out[capability] = engines.RolesWithCapability(capability)
	}
	return out
}()

// checkRouteCapability is called from apiMiddleware once role is resolved.
// ok=false means the caller is not authorized; msg names why, for the
// GLOBAL-0011 "Permission denied" response's audit log line.
func checkRouteCapability(pattern string, role string) (ok bool, classification RouteClassification, found bool) {
	classification, found = routeCapabilities[pattern]
	if !found {
		// No registered classification for a route that reached this check
		// (i.e. it went through apiMiddleware and past the publicRoutes
		// gate) - fail closed rather than silently defaulting to open. The
		// completeness test (route_capabilities_test.go) is what should
		// catch this at build time; reaching it at request time means that
		// guard was bypassed or the two fell out of sync some other way.
		return false, classification, false
	}
	switch classification.Level {
	case LevelPublic:
		return true, classification, true
	case LevelAdmin:
		if devOnlyCapabilities[classification.Capability] {
			return engines.IsSuperAdmin(role), classification, true
		}
		// Stage 132.15: a role template may hold one admin capability by
		// name (Setup Operator: admin.setup-workbook, admin.settings) - that
		// capability's routes only, never the admin level as a whole.
		return engines.HasFullAccess(role) || engines.RoleHasCapability(role, classification.Capability), classification, true
	default: // LevelAuthenticated, LevelBackground
		// 168.4: an outside Supplier reaches only the shell calls and the portal.
		if engines.IsSupplierRole(role) && !supplierCapabilities[classification.Capability] && !supplierRoutes[pattern] {
			return false, classification, true
		}
		if allowed, restricted := capabilityRoleAllowlist[classification.Capability]; restricted {
			for _, want := range allowed {
				// engines.RoleSuperAdmin in an allowlist means "either
				// spelling" (IsSuperAdmin accepts the legacy "HR/Admin"
				// name too, see roles.go) - a plain string == would wrongly
				// deny a legacy-named Super Admin session.
				if want == engines.RoleSuperAdmin {
					if engines.IsSuperAdmin(role) {
						return true, classification, true
					}
					continue
				}
				if want == role {
					return true, classification, true
				}
			}
			return false, classification, true
		}
		return true, classification, true
	}
}
