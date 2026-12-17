# Domain event outbox delivery

The outbox worker provides at least once delivery. Handlers should therefore be
idempotent: a worker can finish the side effect and exit before it records the
event as done, in which case that event may be delivered again.

Workers claim due `PENDING` events in a transaction with `FOR UPDATE SKIP
LOCKED`, set them to `PROCESSING`, and commit a one minute lease before running
the handler. Competing workers cannot claim the same unexpired event. If a
worker stops before acknowledging its claim, the event becomes eligible again
after the lease expires.

Handler failures increment `attempts` and return the event to `PENDING` with
exponential delays of 1, 2, 4, 8 seconds, and so on, capped at 15 minutes. The
tenth failed attempt moves the event to terminal `FAILED`. Completed and failed
events are excluded from future claims. Delivery failures are logged; database
errors while recording outcomes are returned to the worker loop.

Outbox integration tests create and remove a uniquely named schema. They only
run when `OUTBOX_TEST_DATABASE_URL` points to a dedicated disposable PostgreSQL
database. They deliberately do not use the shared `TEST_DATABASE_URL`.
