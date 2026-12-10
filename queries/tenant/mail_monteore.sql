-- Mail del Monte Ore (internal/mail, monteore.go): righe di mail_outbox
-- scritte nella transazione del dominio, come renderAndQueue con
-- transaction (decisioni sulle variazioni) e MailOutbox.create
-- (aggiornamento del calendario) della 1.x.

-- name: MailMoEnqueue :exec
-- MailOutbox.create nella transazione del chiamante: nessun filtro bounce o
-- throttle e nessun ON CONFLICT, come la 1.x (una chiave di idempotenza già
-- presente fa fallire l'operazione).
INSERT INTO mail_outbox (
  id, kind, "to", subject, "bodyHtml", "replyTo", priority, "idempotencyKey",
  status, attempts, "maxAttempts", "nextAttemptAt", "createdAt", "updatedAt"
) VALUES (
  gen_random_uuid(), @kind, @recipient, @subject, @body_html, @reply_to, @priority,
  @idempotency_key, 'pending', 0, 5, @now, @now, @now
);
