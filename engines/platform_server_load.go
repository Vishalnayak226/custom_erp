package engines

import (
	"fmt"
	"log"
	"time"
	"wholeops_erp/db"
)

// 370.14: the server's load, metered by kind - statement planning, statement
// execution, lock waits, the connection pool and the background-job backlog -
// and what the server costs per working client and per 1,000 completed
// transactions. Every figure is read from a counter that already exists
// (pg_stat_statements, pg_stat_activity, pg_stat_database, the pool's own
// stats, async_jobs and command_idempotency); nothing here changes anything.

// ServerLoad is the Server load page.
type ServerLoad struct {
	// Statements, from pg_stat_statements since it was last reset. Source is
	// "off" when the extension is not installed; planning is counted only
	// while pg_stat_statements.track_planning is on.
	StatementSource string  `json:"statement_source"`
	PlanningTracked bool    `json:"planning_tracked"`
	Calls           int64   `json:"calls"`
	PlanMS          float64 `json:"plan_ms"`
	ExecMS          float64 `json:"exec_ms"`
	// Locks: statements waiting on a lock now, how long the oldest of them
	// has run, and deadlocks since the database's counters were reset.
	LockWaiting     int        `json:"lock_waiting"`
	LockLongestSecs float64    `json:"lock_longest_secs"`
	Deadlocks       int64      `json:"deadlocks"`
	CountersSince   *time.Time `json:"counters_since,omitempty"`
	// Pool: this server's database connections.
	PoolInUse  int     `json:"pool_in_use"`
	PoolIdle   int     `json:"pool_idle"`
	PoolMax    int     `json:"pool_max"`
	PoolWaits  int64   `json:"pool_waits"`
	PoolWaitMS float64 `json:"pool_wait_ms"`
	// Jobs: background jobs due and not yet started, the oldest of them, and
	// jobs running, across working clients.
	JobsDue       int     `json:"jobs_due"`
	JobsRunning   int     `json:"jobs_running"`
	OldestDueMins float64 `json:"oldest_due_mins"`
	// Cost. Completed transactions are the till, stock and money commands
	// that finished (command_idempotency keeps them 7 days); a client with at
	// least one is active. Both costs are 0 while the month's cost is unset.
	MonthlyCost    int64        `json:"monthly_cost"`
	ActiveClients  int          `json:"active_clients"`
	Transactions7d int64        `json:"transactions_7d"`
	CostPerClient  float64      `json:"cost_per_client"`
	CostPer1000    float64      `json:"cost_per_1000"`
	Clients        []ClientLoad `json:"clients"`
}

// ClientLoad is one working client's share of the load.
type ClientLoad struct {
	Client         string  `json:"client"`
	Transactions7d int64   `json:"transactions_7d"`
	JobsDue        int     `json:"jobs_due"`
	JobsRunning    int     `json:"jobs_running"`
	OldestDueMins  float64 `json:"oldest_due_mins"`
}

// ServerLoadNow reads every meter once.
func ServerLoadNow() ServerLoad {
	out := ServerLoad{StatementSource: "off", Clients: []ClientLoad{}}
	if db.DB == nil {
		return out
	}
	st := db.DB.Stats()
	out.PoolInUse, out.PoolIdle, out.PoolMax = st.InUse, st.Idle, st.MaxOpenConnections
	out.PoolWaits, out.PoolWaitMS = st.WaitCount, float64(st.WaitDuration.Microseconds())/1000

	var installed bool
	if db.DB.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_stat_statements')`).Scan(&installed) == nil && installed {
		if db.DB.QueryRow(`SELECT COALESCE(SUM(calls), 0), COALESCE(SUM(total_plan_time), 0), COALESCE(SUM(total_exec_time), 0)
			FROM pg_stat_statements WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())`).
			Scan(&out.Calls, &out.PlanMS, &out.ExecMS) == nil {
			out.StatementSource = "pg_stat_statements"
			var tp string
			_ = db.DB.QueryRow(`SELECT COALESCE(current_setting('pg_stat_statements.track_planning', true), '')`).Scan(&tp)
			out.PlanningTracked = tp == "on"
		}
	}
	_ = db.DB.QueryRow(`SELECT COUNT(*), COALESCE(EXTRACT(EPOCH FROM MAX(clock_timestamp() - query_start)), 0)
		FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&out.LockWaiting, &out.LockLongestSecs)
	var since *time.Time
	if db.DB.QueryRow(`SELECT COALESCE(deadlocks, 0), stats_reset FROM pg_stat_database WHERE datname = current_database()`).Scan(&out.Deadlocks, &since) == nil {
		out.CountersSince = since
	}

	out.Clients = clientLoads()
	for _, c := range out.Clients {
		out.JobsDue += c.JobsDue
		out.JobsRunning += c.JobsRunning
		out.Transactions7d += c.Transactions7d
		if c.OldestDueMins > out.OldestDueMins {
			out.OldestDueMins = c.OldestDueMins
		}
		if c.Transactions7d > 0 {
			out.ActiveClients++
		}
	}
	out.MonthlyCost = int64(GetSettingInt("default", "platform.monthly_server_cost"))
	out.CostPerClient, out.CostPer1000 = serverCostShares(out.MonthlyCost, out.ActiveClients, out.Transactions7d)
	return out
}

// serverCostShares splits a month's cost over the active clients and over
// the month's completed transactions, the month's count taken from the last
// seven days. A share with nothing to divide by is 0, shown as a dash.
func serverCostShares(monthly int64, activeClients int, transactions7d int64) (perClient, per1000 float64) {
	if monthly <= 0 {
		return 0, 0
	}
	if activeClients > 0 {
		perClient = float64(monthly) / float64(activeClients)
	}
	if transactions7d > 0 {
		perMonth := float64(transactions7d) * 30 / 7
		per1000 = float64(monthly) / perMonth * 1000
	}
	return perClient, per1000
}

// clientLoads reads each working client's due and running jobs and its
// completed transactions in the last seven days.
func clientLoads() []ClientLoad {
	out := []ClientLoad{}
	schemas, err := listTenantSchemas()
	if err != nil {
		return out
	}
	names := map[string]string{}
	if rows, err := db.DB.Query(`SELECT schema_name, MIN(COALESCE(NULLIF(name, ''), tenant_id)) FROM public.tenants GROUP BY schema_name`); err == nil {
		for rows.Next() {
			var s, n string
			if rows.Scan(&s, &n) == nil {
				names[s] = n
			}
		}
		if err := rows.Err(); err != nil {
			log.Printf("clientLoads: rows: %v", err)
		}
		rows.Close()
	}
	for _, schema := range schemas {
		if !validSQLIdentifier(schema) {
			continue
		}
		c := ClientLoad{Client: names[schema]}
		if c.Client == "" {
			c.Client = schema
		}
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT
				COUNT(*) FILTER (WHERE %[2]s),
				COUNT(*) FILTER (WHERE status = 'Leased' AND leased_until >= CURRENT_TIMESTAMP),
				COALESCE(EXTRACT(EPOCH FROM CURRENT_TIMESTAMP - MIN(next_attempt_at) FILTER (WHERE %[2]s)) / 60, 0)
			FROM %[1]s.async_jobs WHERE status IN ('Pending', 'Leased')`, schema, jobDueWhere)).Scan(&c.JobsDue, &c.JobsRunning, &c.OldestDueMins)
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.command_idempotency
			WHERE status = 'Completed' AND completed_at >= CURRENT_TIMESTAMP - interval '7 days'`, schema)).Scan(&c.Transactions7d)
		out = append(out, c)
	}
	return out
}
