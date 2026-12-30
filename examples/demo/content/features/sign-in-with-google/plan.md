# Sign in with Google

## Traps

- Dropping `NOT NULL` cannot be undone without data loss once Google-only users exist: the down migration refuses to run if any `password_hash` is null. Stop for review before running the migration.
- Serve the OAuth callback from the apex domain, never `www`: the `state` cookie is not sent there and the failure reads as an attack.

## Order

The migration ships before the handlers: linking writes to `identities`.
