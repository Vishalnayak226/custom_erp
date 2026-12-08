package db

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"

	_ "github.com/lib/pq"
)

var DB *sql.DB

// Connection pool bounds (24.13) - db.DB ran on Go's unbounded defaults
// before this, same as the http.Server it serves (see routes.go's Run()).
// Sized for this app's current single-process/single-Postgres-instance scale
// (ai_handover.md §1), not a distributed deployment - revisit if that changes.
const (
	dbMaxOpenConns = 50
	// 248.4: idle connections are kept for the next burst instead of closed
	// and opened again (BLD-029 measured all 50 in use). 329.6: all of them, not
	// 25 - a new connection's first plan against the documents table and its
	// 89 indexes cost about 50 ms on the many-client bench, against 1 ms once
	// warm, so every connection a burst closed was paid for again by the next
	// one. dbConnMaxIdleTime still closes them after a quiet spell.
	dbMaxIdleConns    = dbMaxOpenConns
	dbConnMaxLifetime = 30 * time.Minute
	dbConnMaxIdleTime = 5 * time.Minute
)

// ConnStringFromEnv resolves the Postgres connection string the same way for
// every entrypoint that needs one - the server itself (internal/server's Run)
// and the migration runner (`erp-server -migrate`). The fallback is the
// documented dev instance: the portable Postgres on port 5435 that
// environments.json and manage.ps1 both assume.
func ConnStringFromEnv() string {
	if connStr := os.Getenv("DATABASE_URL"); connStr != "" {
		return connStr
	}
	return "postgres://postgres@localhost:5435/wholeops_erp?sslmode=disable"
}

// InitDB initializes the global connection pool. Production calls this
// exactly once at startup, but the test suite calls it at the top of nearly
// every DB-touching test function in a package (testdb_test.go's own
// documented convention) - without closing whatever pool DB already points
// at, each call leaks its predecessor's idle connections (up to
// dbMaxIdleConns) for the rest of the test binary's life, since nothing
// else ever holds a reference to close it. Enough test files now do this
// that the leak alone was enough to exhaust Postgres's connection limit
// partway through `go test ./engines/...` (found while adding Stage 36.3's
// tests, not caused by any one of them - just the one that tipped it over).
func InitDB(connStr string) {
	if DB != nil {
		_ = DB.Close()
	}
	// 283.3: the same lib/pq connections sql.Open("postgres", connStr) makes,
	// wrapped so a context bound with BindContext reaches them.
	DB = sql.OpenDB(cancelConnector{dsn: connStr})
	// A new pool may point at another database, so its clients are looked up afresh.
	tenantSchemaMu.Lock()
	tenantSchemaCache = map[string]tenantSchemaEntry{}
	tenantSchemaMu.Unlock()
	DB.SetMaxOpenConns(dbMaxOpenConns)
	DB.SetMaxIdleConns(dbMaxIdleConns)
	DB.SetConnMaxLifetime(dbConnMaxLifetime)
	DB.SetConnMaxIdleTime(dbConnMaxIdleTime)

	if err := DB.Ping(); err != nil {
		log.Fatalf("Error connecting to database: %v", err)
	}

	log.Println("Database connection established successfully")
}

// EnforceUTF8Encoding (20.6) checks the connected Postgres server's own
// encoding - found for real via messy-data stress testing, 2026-07-25, not
// a theoretical concern: this Windows dev instance's whole cluster
// (including template0/template1, so every future CREATE DATABASE inherits
// it too) was provisioned as WIN1252, not UTF8. Any Chinese/Japanese/
// Korean/Arabic/Cyrillic-beyond-Latin1/emoji character in any text field -
// a customer name, a vendor name, a product description - hard-fails the
// INSERT with a raw Postgres encoding error the moment someone types one
// in, anywhere in this application. The application's own databases were
// converted (wholeops_erp and wholeops_erp_test are UTF8 + ICU en-US as of
// 2026-08-13), but the remedy is worth stating precisely, because the
// earlier version of this comment overstated it as "recreate every
// database", which is not what it takes:
//
//   - A database that already holds data must be dumped, recreated with an
//     explicit ENCODING/LOCALE clause, and reloaded. That part is genuinely
//     destructive and is why this check warns rather than acts.
//   - template1 is not that case. It is what a bare CREATE DATABASE copies,
//     so a WIN1252 template1 is the thing that keeps minting broken
//     databases - and it is normally pristine, so the documented fix is to
//     drop and recreate it from template0. That does not touch user data,
//     and it was done on this dev box on 2026-08-13: a bare CREATE DATABASE
//     here now produces UTF8 + ICU en-US. Prove any such fix by creating a
//     database with no encoding clause at all and checking what comes out.
//   - template0 cannot be re-encoded without initdb, and does not need to
//     be: it is precisely the template a *differing* encoding may legally
//     be copied from, which is what makes every explicit
//     "TEMPLATE template0 ENCODING 'UTF8'" clause in this repo work no
//     matter what the cluster default is.
//
// So this only surfaces the problem loudly instead of fixing it silently
// wrong, same posture as EnforceNoDefaultAdminCredentialInProduction. In
// production this should never trigger at all: essentially every managed
// Postgres provider (RDS, Cloud SQL, etc.) defaults new databases to UTF8,
// so this is a hard-stop precisely because a production instance failing
// this check means something unusual happened during provisioning.
func EnforceUTF8Encoding() error {
	var encoding string
	if err := DB.QueryRow(`SHOW server_encoding`).Scan(&encoding); err != nil {
		// Can't determine encoding - don't block startup over a query that
		// itself failed; a real connectivity problem surfaces elsewhere.
		return nil
	}
	if encoding == "UTF8" {
		return nil
	}
	if os.Getenv("ENV") == "production" {
		return fmt.Errorf("database server_encoding is %q, not UTF8 - non-Latin1 text (CJK, Arabic, emoji, ...) in any field will hard-fail on save; recreate the database with ENCODING 'UTF8' TEMPLATE template0 before running with ENV=production", encoding)
	}
	log.Printf("[WARN] database server_encoding is %q, not UTF8 - non-Latin1 text (CJK, Arabic, emoji, ...) in any field will hard-fail on save with a raw Postgres error. Fine to keep developing, but this must be fixed (recreate the database with ENCODING 'UTF8' TEMPLATE template0) before any real deployment - ENV=production refuses to start with this condition.", encoding)
	return nil
}

// validSchemaNameRe (24.17) allowlists what a schema name is allowed to look
// like before it's spliced into a fmt.Sprintf'd SQL string anywhere in this
// codebase's ~100+ call sites - checked once here, at the single place every
// one of those call sites ultimately gets its schema name from, rather than
// needing to touch each one individually. Exploitability today is low (the
// public.tenants table isn't reachable through any tenant-facing write
// path), but this is cheap, stdlib-only defense-in-depth.
var validSchemaNameRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// ErrUnknownTenant is GetTenantSchema's answer for a client id that is not
// registered in public.tenants.
var ErrUnknownTenant = errors.New("no client is registered with this id")

// GetTenantSchema resolves the tenant schema name based on tenant_id. "" and
// "default" are the default client's own id. Any other id must be registered:
// 49.3.2a (user, 2026-10-28: "Fix it") - an unregistered one used to fall back
// to tenant_default, so a mistyped client code at sign-in, a stale client id
// in a browser or a purged client's id quietly acted on the default client.
func GetTenantSchema(tenantID string) (string, error) {
	if tenantID == "" || tenantID == "default" {
		return "tenant_default", nil
	}
	ttl := tenantSchemaCacheTTL()
	if ttl > 0 {
		tenantSchemaMu.RLock()
		e, ok := tenantSchemaCache[tenantID]
		tenantSchemaMu.RUnlock()
		if ok && time.Since(e.fetchedAt) < ttl {
			return e.schema, nil
		}
	}
	var schemaName string
	err := DB.QueryRow("SELECT schema_name FROM public.tenants WHERE tenant_id = $1", tenantID).Scan(&schemaName)
	if err == sql.ErrNoRows {
		return "", ErrUnknownTenant
	} else if err != nil {
		return "", err
	}
	if !validSchemaNameRe.MatchString(schemaName) {
		return "", fmt.Errorf("resolved schema name %q is not a valid identifier", schemaName)
	}
	if ttl > 0 {
		tenantSchemaMu.Lock()
		if len(tenantSchemaCache) >= tenantSchemaCacheMaxEntries {
			tenantSchemaCache = map[string]tenantSchemaEntry{}
		}
		tenantSchemaCache[tenantID] = tenantSchemaEntry{schema: schemaName, fetchedAt: time.Now()}
		tenantSchemaMu.Unlock()
	}
	return schemaName, nil
}

// 248.1: GetTenantSchema runs on nearly every request, often several times
// (the middleware's settings, the module checks, each GetSetting), and each
// call used to be a query on public.tenants. A client's schema name is set when
// it is provisioned and does not change while its row exists, so a cached name
// goes stale only when the client is removed. Every removal path forgets it
// through ForgetTenantSchema (engines.InvalidateTenantLifecycleCache calls it).
// An entry also expires after AUTH_STATE_CACHE_SECONDS (default 30; 0 turns
// the cache off), the window the sign-in live-state cache already uses. An
// unknown id or a failed lookup is never cached, so a new client resolves at once.
type tenantSchemaEntry struct {
	schema    string
	fetchedAt time.Time
}

var (
	tenantSchemaMu    sync.RWMutex
	tenantSchemaCache = map[string]tenantSchemaEntry{}
)

// tenantSchemaCacheMaxEntries bounds the map; on overflow it is dropped whole,
// as the live-state caches do.
const tenantSchemaCacheMaxEntries = 10000

func tenantSchemaCacheTTL() time.Duration {
	if v := os.Getenv("AUTH_STATE_CACHE_SECONDS"); v != "" {
		if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return 30 * time.Second
}

// ForgetTenantSchema drops a client's cached schema name, so a purge, delete
// or re-provision is seen on the very next call.
func ForgetTenantSchema(tenantID string) {
	tenantSchemaMu.Lock()
	delete(tenantSchemaCache, tenantID)
	tenantSchemaMu.Unlock()
}

// TenantSchemaCached reports whether this process still holds a schema name
// for a client. Used by the post-purge residue proof.
func TenantSchemaCached(tenantID string) bool {
	tenantSchemaMu.RLock()
	_, ok := tenantSchemaCache[tenantID]
	tenantSchemaMu.RUnlock()
	return ok
}

// SetSearchPath scopes database queries to the tenant's schema within a transaction
func SetSearchPath(tx *sql.Tx, schemaName string) error {
	_, err := tx.Exec(fmt.Sprintf("SET LOCAL search_path TO %s, public", schemaName) + statementTimeoutSQL(schemaName))
	return err
}
