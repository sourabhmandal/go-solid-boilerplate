-- name: ListActiveRealmOrigins :many
SELECT
    ro.origin,
    ro.realm
FROM realm_origins AS ro
WHERE ro.is_active = TRUE
ORDER BY ro.origin ASC;
