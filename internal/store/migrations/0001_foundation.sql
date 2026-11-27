-- 0001 foundation: the raw-file registry, the dated security master, and rules snapshots.
--
-- Conventions used by every later migration:
--   * instants (available_at, fetched_at, ...) are INTEGER Unix seconds, UTC
--   * calendar days (period, valid_from, ...) are TEXT 'YYYY-MM-DD', checked with date()
--   * tables are STRICT, so a wrong type is an error, not a silent conversion

-- Every file ever downloaded. A file is identified by (source, logical_key, version);
-- e.g. ('nse_bhavcopy', '2026-11-27', 1). If the exchange publishes a corrected file
-- for the same key, it becomes version 2. Rows are never updated or deleted, so any
-- backtest can say exactly which bytes it used.
CREATE TABLE raw_files (
    id          INTEGER PRIMARY KEY,
    source      TEXT    NOT NULL CHECK (source GLOB '[a-z]*' AND source NOT GLOB '*[^a-z0-9_]*'),
    logical_key TEXT    NOT NULL CHECK (length(logical_key) > 0),
    version     INTEGER NOT NULL CHECK (version >= 1),
    url         TEXT,
    rel_path    TEXT    NOT NULL UNIQUE,
    sha256      TEXT    NOT NULL CHECK (length(sha256) = 64),
    size_bytes  INTEGER NOT NULL CHECK (size_bytes >= 0),
    fetched_at  INTEGER NOT NULL CHECK (fetched_at > 0),
    UNIQUE (source, logical_key, version),
    UNIQUE (source, logical_key, sha256)
) STRICT;

CREATE TRIGGER raw_files_no_update BEFORE UPDATE ON raw_files
BEGIN SELECT RAISE(ABORT, 'raw_files rows are immutable'); END;

CREATE TRIGGER raw_files_no_delete BEFORE DELETE ON raw_files
BEGIN SELECT RAISE(ABORT, 'raw_files rows are immutable'); END;

-- A security is an internal id. Everything people use to name it (NSE symbol, ISIN,
-- BSE code, company name) is a dated attribute in security_identifiers.
CREATE TABLE securities (
    security_id INTEGER PRIMARY KEY,
    created_at  INTEGER NOT NULL CHECK (created_at > 0),
    note        TEXT
) STRICT;

-- valid_from is inclusive, valid_to is exclusive; NULL valid_to means "still valid".
CREATE TABLE security_identifiers (
    id             INTEGER PRIMARY KEY,
    security_id    INTEGER NOT NULL REFERENCES securities(security_id) ON DELETE RESTRICT,
    kind           TEXT    NOT NULL CHECK (kind IN ('nse_symbol', 'isin', 'bse_code', 'name')),
    value          TEXT    NOT NULL CHECK (length(value) > 0),
    valid_from     TEXT    NOT NULL CHECK (date(valid_from) IS valid_from),
    valid_to       TEXT             CHECK (valid_to IS NULL OR (date(valid_to) IS valid_to AND valid_to > valid_from)),
    source_file_id INTEGER REFERENCES raw_files(id),
    created_at     INTEGER NOT NULL CHECK (created_at > 0)
) STRICT;

CREATE INDEX security_identifiers_lookup ON security_identifiers (kind, value, valid_from);
CREATE INDEX security_identifiers_by_security ON security_identifiers (security_id, kind);

-- Two overlap rules, enforced by the database so no code path can skip them:
--   1. one label points to one security at a time (a reused ticker is fine only after
--      the old one's valid_to);
--   2. one security has one label of each kind at a time (one symbol, one ISIN, ...).
CREATE TRIGGER security_identifiers_no_overlap_insert BEFORE INSERT ON security_identifiers
WHEN EXISTS (
    SELECT 1 FROM security_identifiers s
    WHERE s.kind = NEW.kind
      AND (s.value = NEW.value OR s.security_id = NEW.security_id)
      AND s.valid_from < COALESCE(NEW.valid_to, '9999-12-31')
      AND NEW.valid_from < COALESCE(s.valid_to, '9999-12-31')
)
BEGIN SELECT RAISE(ABORT, 'identifier_overlap'); END;

-- The only allowed change is closing an open interval (setting valid_to), e.g. when a
-- symbol is renamed. Everything else about an identifier is history and stays fixed.
CREATE TRIGGER security_identifiers_only_close BEFORE UPDATE ON security_identifiers
WHEN NEW.security_id IS NOT OLD.security_id
  OR NEW.kind IS NOT OLD.kind
  OR NEW.value IS NOT OLD.value
  OR NEW.valid_from IS NOT OLD.valid_from
  OR NEW.source_file_id IS NOT OLD.source_file_id
  OR OLD.valid_to IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'identifier_immutable'); END;

CREATE TRIGGER security_identifiers_no_delete BEFORE DELETE ON security_identifiers
BEGIN SELECT RAISE(ABORT, 'identifier_immutable'); END;

-- Every rules hash ever used, with the exact canonical text it was computed from, so a
-- decision logged with a hash can always be traced back to its rules.
CREATE TABLE rules_snapshots (
    hash          TEXT    PRIMARY KEY CHECK (length(hash) = 64),
    canonical     TEXT    NOT NULL,
    first_seen_at INTEGER NOT NULL CHECK (first_seen_at > 0)
) STRICT;
