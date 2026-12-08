package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// 370.16: -sandbox is the one command a new developer runs. It makes (or
// reuses) a scratch database on DATABASE_URL's server, applies every
// migration, and builds a fresh small synthetic client in it: retail bills
// and returns, warehouse bins, owners and received purchase orders, online
// orders, a production order and month-end finance. Nothing is read from a
// real client; the generator invents every record.

// sandboxTenant is the client -sandbox builds; a rerun replaces it.
const sandboxTenant = "sandbox-dev"

var sandboxDBName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// sandboxURL is DATABASE_URL with its database swapped for name. The name
// must read as a scratch database (it carries "synth"), so the synthetic
// guard accepts it and nobody mistakes it for a client's.
func sandboxURL(raw, name string) (string, error) {
	if !sandboxDBName.MatchString(name) || !strings.Contains(name, "synth") {
		return "", fmt.Errorf("sandbox database %q: use lower-case letters, digits and _ with synth in the name", name)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
		return "", fmt.Errorf("-sandbox needs DATABASE_URL as postgres://user@host:port/database")
	}
	u.Path = "/" + name
	return u.String(), nil
}

// ensureSandboxDatabase creates the database when the server lacks it.
func ensureSandboxDatabase(raw, name string) (created bool, err error) {
	conn, err := sql.Open("postgres", raw)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	var exists bool
	if err := conn.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	// name passed sandboxDBName, so it is a plain identifier.
	if _, err := conn.Exec(`CREATE DATABASE ` + name + ` TEMPLATE template0 ENCODING 'UTF8'`); err != nil {
		return false, err
	}
	return true, nil
}

func runSandbox(raw, name string, seed uint64) error {
	target, err := sandboxURL(raw, name)
	if err != nil {
		return err
	}
	created, err := ensureSandboxDatabase(raw, name)
	if err != nil {
		return fmt.Errorf("sandbox database %s: %w", name, err)
	}
	db.InitDB(target)
	if err := engines.CheckSyntheticTarget(); err != nil {
		return err
	}
	results, err := db.ApplyPendingMigrations()
	applied := 0
	for _, r := range results {
		if r.Err != nil {
			return fmt.Errorf("migration %s: %w", r.File, r.Err)
		}
		if r.Applied {
			applied++
		}
	}
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	var exists bool
	if err := db.DB.QueryRow(`SELECT EXISTS (SELECT 1 FROM public.tenants WHERE tenant_id = $1)`, sandboxTenant).Scan(&exists); err != nil {
		return err
	}
	if exists {
		if err := engines.DeleteSyntheticTenant(sandboxTenant); err != nil {
			return fmt.Errorf("replacing %s: %w", sandboxTenant, err)
		}
	}
	res, err := engines.GenerateSyntheticTenant(engines.SynthOptions{Shape: "small", Seed: seed, TenantID: sandboxTenant, Log: os.Stderr})
	if err != nil {
		return err
	}
	shown := target
	if u, err := url.Parse(target); err == nil {
		shown = u.Redacted()
	}
	state := "reused"
	if created {
		state = "created"
	}
	fmt.Printf("sandbox ready: database %s (%s, %d migration(s) applied), client %s (schema %s), seed %d, checksum %s\n",
		name, state, applied, res.TenantID, res.Schema, res.Seed, res.Checksum)
	for _, k := range []string{"items", "bills", "returns", "bins", "purchase_orders", "grns", "sales_orders", "production_orders", "gl_postings"} {
		fmt.Printf("  %-18s %d\n", k, res.Counts[k])
	}
	fmt.Printf("\ntests:  TEST_DATABASE_URL=%s go test -p 1 -run <Test> ./engines/\nserver: DATABASE_URL=%s go run ./cmd/server\n", shown, shown)
	return nil
}
