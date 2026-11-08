---
name: Driver availability semantics
description: Availability is separate from account activation and ongoing delivery obligations.
---

Driver availability controls new offers only; going unavailable must not cancel
already received offers or interrupt active deliveries. Account activation
remains a dispatch responsibility.

**Why:** Drivers need to stop new work without losing their ability to finish
existing work. Self-service availability must not become self-service approval.

**How to apply:** Keep availability separate from account status, location
sharing, and connection status. Preserve delivery progress notifications when
filtering offers. Treat unavailable Redis state as unavailable, never as an
implicit opt-in.

Offer notification filtering must acknowledge and discard offers when availability
cannot be confirmed, rather than returning a retryable error.

**Why:** The notification consumer retries records serially; a retryable offer
failure can block subsequent delivery-progress notifications.

**How to apply:** Fail closed for offers without stalling the notification stream,
and retain operational logging for discarded offers.
