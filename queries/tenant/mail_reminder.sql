-- Promemoria delle prenotazioni (kind "reminder"): reminderScheduler della
-- 1.x carica l'utente intero, quindi anche matricola e notifyOnReminder.

-- name: MailReminderUser :one
SELECT matricola, "notifyOnReminder"
FROM users
WHERE id = @id AND "deletedAt" IS NULL;
