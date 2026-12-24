-- +goose Up
-- Every statement is safe to run against a database the Python service created.

-- +goose StatementBegin
DO $$
BEGIN
    CREATE TYPE notificationchannel AS ENUM ('email', 'sms');
EXCEPTION
    WHEN duplicate_object THEN NULL;
END
$$;
-- +goose StatementEnd

CREATE TABLE IF NOT EXISTS users (
    id                   SERIAL PRIMARY KEY,
    username             VARCHAR NOT NULL UNIQUE,
    email                VARCHAR UNIQUE,
    phone_number         VARCHAR UNIQUE,
    password_hash        VARCHAR NOT NULL,
    notification_channel notificationchannel,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS products (
    id          SERIAL PRIMARY KEY,
    title       VARCHAR NOT NULL,
    url         VARCHAR NOT NULL,
    image_url   VARCHAR,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    next_scrape TIMESTAMPTZ NOT NULL DEFAULT now(),
    source      VARCHAR NOT NULL
);

CREATE TABLE IF NOT EXISTS price_history (
    id          SERIAL PRIMARY KEY,
    price       INTEGER NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    product_id  INTEGER NOT NULL REFERENCES products (id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS user_products (
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    product_id INTEGER NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    added_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, product_id)
);
