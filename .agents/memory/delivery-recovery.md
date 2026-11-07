---
name: Delivery recovery semantics
description: Why reconnect recovery uses database replacement snapshots rather than notification replay.
---

Recover delivery state from a full authorized database snapshot, not from locally
cached events or notification replay. Arrival steps matter even when the delivery
status itself does not change.

**Why:** Notifications are not a durable, ordered per-user event log. A client may
miss assignment or completion entirely, and arrival events leave the main status
unchanged. Replaying only remembered delivery IDs cannot restore a new device.

**How to apply:** Treat notifications as refresh triggers, retain terminal records
in the server snapshot for reconciliation, and read milestone audit state with
delivery status. If introducing incremental cursors later, first establish a
durable ordered log with ownership-aware replay semantics.
