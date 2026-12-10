-- Reverse of 000001_init.up.sql, children before parents.
DROP TABLE IF EXISTS dead_letters;
DROP TABLE IF EXISTS processed_messages;
DROP TABLE IF EXISTS outbox;
DROP TABLE IF EXISTS source_postings;
DROP TABLE IF EXISTS fetch_runs;
DROP TABLE IF EXISTS sources;
DROP TABLE IF EXISTS company_aliases;
DROP TABLE IF EXISTS companies;
