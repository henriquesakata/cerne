# Weekly email digest

## Traps

- A retried hourly job can send duplicates: key each send by (user, ISO week) with a unique index.
- A user whose time zone changes during the week can cross Monday 08:00 twice; the same key covers it.
