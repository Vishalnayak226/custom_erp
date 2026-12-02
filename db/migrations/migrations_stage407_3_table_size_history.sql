-- Item 407.3 (ask 407, approved in ask 412): the Storage page's growth figures.
-- One row a day for each table of 1 MB or more (a client table summed over
-- every client, a shared one as "public.<name>") and one for the whole
-- database ("(database)"). The hourly sweep overwrites the day's row and
-- removes rows older than 400 days (engines/platform_storage.go); the page
-- reads the newest day, so opening it never measures the files. New table
-- only: nothing existing changes.
CREATE TABLE IF NOT EXISTS public.table_size_history (
    day         date   NOT NULL,
    table_name  text   NOT NULL,
    total_bytes bigint NOT NULL,
    live_rows   bigint NOT NULL DEFAULT 0,
    dead_rows   bigint NOT NULL DEFAULT 0,
    read_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (day, table_name)
);
