-- name: ListProducts :many
SELECT sqlc.embed(p),
       (SELECT count(*) FROM user_products up WHERE up.product_id = p.id) AS user_count
FROM products p
ORDER BY user_count DESC, p.id;

-- name: ListUserProducts :many
SELECT sqlc.embed(p),
       (SELECT count(*) FROM user_products up WHERE up.product_id = p.id) AS user_count
FROM products p
JOIN user_products mine ON mine.product_id = p.id
WHERE mine.user_id = $1
ORDER BY mine.added_at, p.id;

-- name: GetProduct :one
SELECT sqlc.embed(p),
       (SELECT count(*) FROM user_products up WHERE up.product_id = p.id) AS user_count
FROM products p
WHERE p.id = $1;

-- name: GetProductByURL :one
SELECT sqlc.embed(p),
       (SELECT count(*) FROM user_products up WHERE up.product_id = p.id) AS user_count
FROM products p
WHERE p.url = $1;

-- name: ListPrices :many
SELECT product_id, price, recorded_at
FROM price_history
WHERE product_id = ANY(sqlc.arg(product_ids)::integer[])
ORDER BY product_id, recorded_at, id;

-- name: InsertProduct :one
INSERT INTO products (title, url, image_url, source, next_scrape)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (url) DO NOTHING
RETURNING id;

-- name: GetProductIDByURL :one
SELECT id FROM products WHERE url = $1;

-- name: TrackProduct :exec
INSERT INTO user_products (user_id, product_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: UntrackProduct :one
DELETE FROM user_products
WHERE user_products.user_id = $1 AND user_products.product_id = $2
RETURNING (SELECT products.url FROM products WHERE products.id = user_products.product_id)::text AS url;

-- name: ListTrackedURLs :many
SELECT p.url
FROM products p
JOIN user_products up ON up.product_id = p.id
WHERE up.user_id = $1;

-- name: InsertPrice :exec
INSERT INTO price_history (product_id, price) VALUES ($1, $2);

-- name: ListDueProducts :many
SELECT id, source FROM products WHERE next_scrape <= now() ORDER BY next_scrape;

-- name: UpdateScrapedProduct :one
UPDATE products
SET title       = sqlc.arg(title),
    image_url   = COALESCE(NULLIF(sqlc.arg(image_url)::text, ''), image_url),
    next_scrape = sqlc.arg(next_scrape)
WHERE id = sqlc.arg(id)
RETURNING url;

-- name: PostponeProduct :exec
UPDATE products SET next_scrape = $2 WHERE id = $1;
