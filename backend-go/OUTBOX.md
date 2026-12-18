# Domain event outbox delivery

The outbox worker provides at least once delivery. Handlers should therefore be
idempotent: a worker can finish the side effect and exit before it records the
event as done, in which case that event may be delivered again.

Workers claim due `PENDING` events in a transaction with `FOR UPDATE SKIP LOCKED`,
set them to `PROCESSING`, and commit a one minute lease before running
the handler. Competing workers cannot claim the same unexpired event. If a
worker stops before acknowledging its claim, the event becomes eligible again
after the lease expires. A stale worker cannot acknowledge a lease that another
worker has reclaimed.

Handler failures increment `attempts` and return the event to `PENDING` with
exponential delays of 1, 2, 4, 8 seconds, and so on, capped at 15 minutes. The
tenth failed attempt moves the event to terminal `FAILED`. Completed and failed
events are excluded from future claims. Delivery failures are logged; database
errors while recording outcomes are returned to the worker loop.
Unknown event types fail explicitly and follow the same retry policy instead of
being marked complete without a handler.

Supported `post.liked`, `post.commented`, `user.followed`, and `event.cancelled`
events resolve recipients and honor their notification preferences. In the same
transaction that creates a deduplicated notification, the service enqueues
separate realtime and push delivery events. A source event replay therefore
cannot create duplicate notifications or lose delivery intent. Socket.IO is a
live hint and cannot confirm that an offline browser received a packet; the
frontend refreshes its durable notification and message queries on reconnect.
Transient transport panics and push provider errors re-arm their delivery event.
Push delivery is at least once, so a provider success followed by a worker crash
can result in a duplicate push attempt.

Outbox integration tests create and remove a uniquely named schema. They only
run when `OUTBOX_TEST_DATABASE_URL` points to a dedicated disposable PostgreSQL
database. They deliberately do not use the shared `TEST_DATABASE_URL`.
