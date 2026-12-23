# Weekly shelf report

## Problem

The stock report repeats every shelf and buries the empty ones, so nobody reads it to the end.

## Goals and acceptance criteria

1. WHEN the report is built, THE SYSTEM SHALL list each shelf once.
2. WHEN a shelf is below its minimum, THE SYSTEM SHALL open the report with it. The opening block is not counted as a shelf line.
3. WHEN no shelf is below its minimum, THE SYSTEM SHALL say so in one line.

## Out of scope

- Sending the report by mail.
- Sorting by supplier.

## Verification

- A report of three shelves lists three lines (criterion 1).
- A shelf below its minimum comes first (criterion 2).
- The opening block adds no shelf line to the count (criterion 2).

Barra: not applicable (tests suffice) — alternative standard: the report tests.
