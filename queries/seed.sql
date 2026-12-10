-- Queries used by `jobradar sources import`.

-- Serializes concurrent imports so two runs can't both create the same company.
-- The lock is released automatically at the end of the transaction.
-- name: LockSeedImport :exec
SELECT pg_advisory_xact_lock(hashtext('jobradar.seed_import'));

-- name: CompanyIDByAlias :one
SELECT company_id FROM company_aliases
WHERE kind = @kind AND value = @value;

-- name: CreateCompany :one
INSERT INTO companies (name) VALUES (@name)
RETURNING id;

-- name: CreateCompanyAlias :exec
INSERT INTO company_aliases (company_id, kind, value)
VALUES (@company_id, @kind, @value);

-- Returns no row (pgx.ErrNoRows) when the source already exists.
-- Note: sqlc 1.31 mis-parses "@name::type"; use sqlc.arg(name)::type for casts.
-- name: CreateImportedSource :one
INSERT INTO sources (company_id, provider, kind, mode, locator, locator_key, origin, fetch_interval)
VALUES (
  @company_id, @provider, @kind, @mode, @locator, @locator_key, 'import',
  sqlc.arg(fetch_interval_seconds)::bigint * interval '1 second'
)
ON CONFLICT (provider, locator_key) DO NOTHING
RETURNING id;
