# ProductTracker

A backend system for tracking product prices across multiple e-commerce websites. Users submit a product URL, the system scrapes and stores the data, and background workers refresh prices every two hours without blocking API requests.

ProductTracker began as a small tool to help me monitor the prices of PC components while planning my own desktop build. As I continued developing it, I treated it as an opportunity to explore scalable backend architecture, eventually adding distributed task processing, Redis caching, scheduled workers, and support for multiple e-commerce websites.

It was first written in Python with FastAPI (see the `main` branch) and then rewritten in Go.

## Stack

- **Go** with **chi** and **Huma** (REST API and OpenAPI docs)
- **PostgreSQL** with **pgx**, **sqlc** (typed queries) and **goose** (migrations)
- **asynq** (task queue and scheduler on Redis)
- **Redis** (broker and response cache)
- **goquery** (scraping)
- **Docker Compose**

## Layout

```
cmd/api, cmd/worker, cmd/scheduler   the three programs
internal/httpapi                     routes, validation, authentication
internal/tasks                       background jobs
internal/scraper                     store selectors and price parsing
internal/store                       data access (sqlc code in store/sqlc)
internal/auth, cache, config, app
db/migrations, db/queries            SQL
```

## Endpoints

| Method | Path | Description | Auth |
|--------|------|-------------|------|
| POST | `/users` | Create an account | No |
| POST | `/auth/login` | Get a token (form-encoded) | No |
| GET, PUT, DELETE | `/users/me` | Read, update or delete your account | Yes |
| POST | `/products` | Track a product URL | Yes |
| GET | `/products` | All products, most watched first | No |
| GET | `/products/me` | Products you track | Yes |
| GET | `/products/by-url?url=` | Find a product by URL | No |
| GET | `/products/{id}` | One product | No |
| DELETE | `/products/me/{id}` | Stop tracking | Yes |

Interactive docs are at `/docs`, the OpenAPI document at `/openapi.json`. Prices are integer cents.

## Run

```bash
cp .example.env .env      # then set SECRET_KEY
docker compose up --build
```

The API listens on `http://localhost:8000`.

Without Docker you need Go 1.26.10+, PostgreSQL and Redis. Point the URLs in `.env` at `localhost`, then:

```bash
set -a; source .env; set +a
go run github.com/pressly/goose/v3/cmd/goose@v3.30.2 -dir db/migrations postgres "$DATABASE_URL" up

go run ./cmd/api          # one terminal each
go run ./cmd/worker
go run ./cmd/scheduler    # run exactly one
```

## Test

```bash
go test ./...
```

Tests that need a server are skipped unless you provide one. Use a throwaway database: they create and drop schemas named `test_*`.

```bash
TEST_DATABASE_URL='postgres://postgres:password@localhost:5432/scratch?sslmode=disable' \
TEST_REDIS_URL='redis://localhost:6379/15' \
go test ./...
```

After changing a query or migration, regenerate the data layer with [sqlc](https://sqlc.dev) 1.32: `sqlc generate`.

## Upgrading from the Python version

1. Back up the database: `docker compose exec postgres pg_dump -U postgres producttracker > backup.sql`
2. In `.env`, delete `ASYNC_DATABASE_URL` and change `DATABASE_URL` to the `postgres://` form shown in `.example.env`. Keep your database name, password and `SECRET_KEY`.
3. `docker compose up --build --remove-orphans`

The migrations keep existing tables. They merge products that share a URL and make the URL unique. Existing passwords and unexpired tokens keep working.

Prices stored by the Python version may be wrong (see below). They are not rewritten.

## Behaviour changes

Security:

- Users can read and change only their own account (`/users/me`). The public user list is gone.
- `DELETE /products/{id}` is gone, because any user could remove anyone's product.
- Only the listed stores are fetched, including across redirects.
- Tokens are no longer logged.

Fixes:

- `3,699.00` was read as 3.69, and `19.99` became 1998 cents.
- hardwaremarket.net products could only be read while on sale.
- Amazon prices lost their fraction.
- One failed database write could abort a whole refresh batch.
- Refreshed prices now clear the cache.

API differences:

- Sign-up takes `password` (was `password_hash`), with at least 8 characters.
- Validation errors are `422` in Huma's `application/problem+json` format, and unknown JSON fields are rejected.
- `POST /products` rejects unsupported stores immediately instead of failing later in the worker.
- Failed scrapes of new products are retried up to 3 times when the error looks temporary.
- `/products/me` and `/products/{id}` no longer write to the cache.
- Timestamps may be formatted slightly differently (RFC 3339, `Z` for UTC).

Not ported: changing a password (the Python route never accepted it).

## Supported stores

Amazon (`.eg`, `.com`, `.co.uk`, `.de`, `.fr`, `.it`, `.es`, `.ae`, `.sa`, `.ca`), sigma-computer.com and hardwaremarket.net.

To add one, edit `internal/scraper/stores.go`: give it a title selector, a price function and an image function, add its host to `stores`, and add an HTML fixture to the tests.

## Known gaps

- There is no way to ask whether a submitted URL succeeded. Check the worker logs.
- Products with no watchers are still refreshed.
- `GET /products` is not paginated.
- There is no rate limiting.
