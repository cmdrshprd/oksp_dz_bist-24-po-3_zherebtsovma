CREATE SCHEMA IF NOT EXISTS matvey_zherebtsov;

CREATE TABLE IF NOT EXISTS matvey_zherebtsov.users (
    id            BIGSERIAL PRIMARY KEY,
    email         TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    full_name     TEXT NOT NULL,
    role          TEXT NOT NULL CHECK (role IN ('client', 'agent')),
    created_at    TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS matvey_zherebtsov.categories (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    sla_minutes INT NOT NULL CHECK (sla_minutes > 0)
);

CREATE TABLE IF NOT EXISTS matvey_zherebtsov.tickets (
    id          BIGSERIAL PRIMARY KEY,
    title       TEXT NOT NULL,
    description TEXT NOT NULL,
    status      TEXT NOT NULL CHECK (status IN ('new', 'in_progress', 'closed')),
    category_id BIGINT NOT NULL REFERENCES matvey_zherebtsov.categories(id),
    author_id   BIGINT NOT NULL REFERENCES matvey_zherebtsov.users(id),
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL,
    closed_at   TIMESTAMPTZ NULL
);

CREATE TABLE IF NOT EXISTS matvey_zherebtsov.comments (
    id         BIGSERIAL PRIMARY KEY,
    ticket_id  BIGINT NOT NULL REFERENCES matvey_zherebtsov.tickets(id),
    author_id  BIGINT NOT NULL REFERENCES matvey_zherebtsov.users(id),
    body       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);
