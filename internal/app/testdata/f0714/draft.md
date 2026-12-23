# Weekly shelf report

## Problem

The stock report repeats every shelf, so nobody reads it to the end.

## Goals and acceptance criteria

1. WHEN the report is built, THE SYSTEM SHALL list each shelf once.
2. WHEN a shelf is below its minimum, THE SYSTEM SHALL open the report with it.
3. WHEN no shelf is below its minimum, THE SYSTEM SHALL say so in one line, with the date.

## Out of scope

- Sending the report by mail.

## Verification

- A report of three shelves lists three lines (criterion 1).
- A shelf below its minimum comes first (criterion 2).

Barra: not applicable (tests suffice) — alternative standard: the report tests.
