---
name: Delivery recovery semantics
description: Why reconnect recovery uses database replacement snapshots rather than notification replay.
---

Recover active work from a full authorized active-delivery snapshot, not from
locally cached events or notification replay. Keep that snapshot complete and
unpaginated so replacing the client's active set reliably removes assignments
that became terminal while offline. Serve older deliveries through a separate
bounded, keyset-paginated history API. Arrival steps matter even when the
delivery status itself does not change.

**Why:** Notifications are not a durable, ordered per-user event log. A client may
miss assignment or completion entirely, and arrival events leave the main status
unchanged. Paginating active work can leave an assignment undiscovered; including
all history in each recovery makes reconnects grow with account age.

**How to apply:** Treat notifications as refresh triggers, replace local active
work from the complete non-terminal snapshot, and keep history pagination
independent. Read milestone audit state with delivery status. If introducing
incremental cursors for active work later, first establish a durable ordered log
with ownership-aware replay semantics.
