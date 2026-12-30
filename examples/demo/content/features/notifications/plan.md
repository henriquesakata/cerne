# Notifications

## Rules that apply here

- Write the event in the same transaction as the change it reports, never after the commit.

## Traps

- A stuck outbox reader delays every channel: expose its lag as a metric and alert above five minutes.

## Order

The outbox ships with the email digest, its first channel; Slack comes after, on the same event model.
