# Notification delivery outcomes

Realtime and Web Push notifications use separate `DomainEvent` rows. Each lane
is processed and retried independently; a failure in one does not block the
other.

Delivery is at least once. The notification ID is the stable identity used by
realtime clients for duplicate suppression and as the Web Push tag so a retried
push replaces the same browser notification.

Before sending Web Push, the worker locks the recipient's `User` row and checks
`isActive`. The checked realtime emitter applies the same rule while holding a
share lock through the Socket.IO emit. A confirmed missing or inactive
recipient is permanently undeliverable: its intent is marked `FAILED`, with
`lastError` set to `notification recipient is inactive`, and no retry attempt
is consumed. The notification remains in durable storage when the account is
suspended.

Database, context, provider, missing-emitter, and realtime transport failures
are temporary. They use the normal exponential retry policy and become
`FAILED` only after exhausting the configured attempts. A new retry checks the
recipient's active status again before dispatch.
