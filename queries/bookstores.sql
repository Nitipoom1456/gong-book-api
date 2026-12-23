-- name: ListBookstores :many
SELECT id, name, region, text_url, isbn_url, affiliate_url FROM bookstores WHERE enabled ORDER BY sort_order, id;
