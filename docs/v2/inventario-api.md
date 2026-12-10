# Inventario API 1.x

File generato da `node scripts/v2/inventory-api.cjs`: non modificarlo a mano. Viene dall'app Express caricata davvero, quindi conta le rotte registrate (anche quelle composte da più file), non le righe `router.<verbo>` nel sorgente.

Serve alla fase 0 del [piano 2.0](PIANO_V2.md): ogni riga è un contratto che il backend Go deve rispettare o dismettere esplicitamente. La versione per macchina è [`inventario-api.json`](inventario-api.json).

## Riepilogo

- Endpoint sotto `/api`: **323**
- Per metodo: DELETE 33, GET 129, PATCH 6, POST 124, PUT 31
- Per accesso: admin 201, autenticato 72, pubblico 32, docente,admin 18
- File di route: 70

La colonna _Accesso_ vale `pubblico` quando la rotta non ha `authenticate`: può comunque verificare token o firme dentro l'handler (webhook, kiosk, iCal). I middleware globali su `/api` (rate limit, origin guard, contesto richiesta, audit) non sono ripetuti.

## Endpoint per area

### `/api/admin/_sentry` (1)

| Metodo | Percorso                  | Accesso | Middleware | Sorgente     |
| ------ | ------------------------- | ------- | ---------- | ------------ |
| POST   | `/api/admin/_sentry/test` | admin   |            | `app.js:471` |

### `/api/admin/analytics` (3)

| Metodo | Percorso                          | Accesso | Middleware | Sorgente                  |
| ------ | --------------------------------- | ------- | ---------- | ------------------------- |
| GET    | `/api/admin/analytics`            | admin   |            | `routes/analytics.js:63`  |
| GET    | `/api/admin/analytics/export.csv` | admin   |            | `routes/analytics.js:79`  |
| GET    | `/api/admin/analytics/export.pdf` | admin   |            | `routes/analytics.js:163` |

### `/api/admin/announcements` (5)

| Metodo | Percorso                              | Accesso | Middleware  | Sorgente                           |
| ------ | ------------------------------------- | ------- | ----------- | ---------------------------------- |
| GET    | `/api/admin/announcements`            | admin   |             | `routes/announcementsAdmin.js:25`  |
| POST   | `/api/admin/announcements`            | admin   | validator×2 | `routes/announcementsAdmin.js:88`  |
| DELETE | `/api/admin/announcements/:id`        | admin   |             | `routes/announcementsAdmin.js:170` |
| PUT    | `/api/admin/announcements/:id`        | admin   |             | `routes/announcementsAdmin.js:134` |
| POST   | `/api/admin/announcements/:id/resend` | admin   |             | `routes/announcementsAdmin.js:185` |

### `/api/admin/audit-log` (3)

| Metodo | Percorso                                | Accesso | Middleware | Sorgente                 |
| ------ | --------------------------------------- | ------- | ---------- | ------------------------ |
| GET    | `/api/admin/audit-log`                  | admin   |            | `routes/auditLog.js:26`  |
| GET    | `/api/admin/audit-log/target-types`     | admin   |            | `routes/auditLog.js:118` |
| GET    | `/api/admin/audit-log/verify-integrity` | admin   |            | `routes/auditLog.js:103` |

### `/api/admin/backups` (9)

| Metodo | Percorso                                | Accesso | Middleware       | Sorgente                |
| ------ | --------------------------------------- | ------- | ---------------- | ----------------------- |
| GET    | `/api/admin/backups`                    | admin   |                  | `routes/backups.js:43`  |
| DELETE | `/api/admin/backups/:filename`          | admin   |                  | `routes/backups.js:212` |
| GET    | `/api/admin/backups/:filename/download` | admin   |                  | `routes/backups.js:198` |
| POST   | `/api/admin/backups/:filename/restore`  | admin   |                  | `routes/backups.js:225` |
| POST   | `/api/admin/backups/now`                | admin   |                  | `routes/backups.js:118` |
| POST   | `/api/admin/backups/restart`            | admin   |                  | `routes/backups.js:260` |
| GET    | `/api/admin/backups/scheduler-status`   | admin   |                  | `routes/backups.js:52`  |
| PUT    | `/api/admin/backups/settings`           | admin   |                  | `routes/backups.js:73`  |
| POST   | `/api/admin/backups/upload`             | admin   | multerMiddleware | `routes/backups.js:132` |

### `/api/admin/booking-types` (2)

| Metodo | Percorso                         | Accesso | Middleware | Sorgente                    |
| ------ | -------------------------------- | ------- | ---------- | --------------------------- |
| GET    | `/api/admin/booking-types`       | admin   |            | `routes/bookingTypes.js:71` |
| PUT    | `/api/admin/booking-types/:code` | admin   |            | `routes/bookingTypes.js:90` |

### `/api/admin/excel-export` (3)

| Metodo | Percorso                             | Accesso | Middleware | Sorgente                   |
| ------ | ------------------------------------ | ------- | ---------- | -------------------------- |
| GET    | `/api/admin/excel-export/download`   | admin   |            | `routes/excelExport.js:34` |
| POST   | `/api/admin/excel-export/export-now` | admin   |            | `routes/excelExport.js:22` |
| GET    | `/api/admin/excel-export/status`     | admin   |            | `routes/excelExport.js:15` |

### `/api/admin/group-role-map` (2)

| Metodo | Percorso                    | Accesso | Middleware | Sorgente                    |
| ------ | --------------------------- | ------- | ---------- | --------------------------- |
| GET    | `/api/admin/group-role-map` | admin   |            | `routes/groupRoleMap.js:27` |
| PUT    | `/api/admin/group-role-map` | admin   |            | `routes/groupRoleMap.js:52` |

### `/api/admin/instrument-loan-quotas` (4)

| Metodo | Percorso                                | Accesso                        | Middleware                                         | Sorgente                   |
| ------ | --------------------------------------- | ------------------------------ | -------------------------------------------------- | -------------------------- |
| GET    | `/api/admin/instrument-loan-quotas`     | admin · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)              | `routes/loanQuotas.js:37`  |
| POST   | `/api/admin/instrument-loan-quotas`     | admin · modulo instrumentLoans | requireModuleEnabled(instrumentLoans), validator×4 | `routes/loanQuotas.js:111` |
| DELETE | `/api/admin/instrument-loan-quotas/:id` | admin · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)              | `routes/loanQuotas.js:182` |
| PUT    | `/api/admin/instrument-loan-quotas/:id` | admin · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)              | `routes/loanQuotas.js:153` |

### `/api/admin/instrument-loan-rules` (3)

| Metodo | Percorso                                   | Accesso                        | Middleware                                         | Sorgente                           |
| ------ | ------------------------------------------ | ------------------------------ | -------------------------------------------------- | ---------------------------------- |
| GET    | `/api/admin/instrument-loan-rules`         | admin · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)              | `routes/instrumentLoanRules.js:31` |
| DELETE | `/api/admin/instrument-loan-rules/:family` | admin · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)              | `routes/instrumentLoanRules.js:96` |
| PUT    | `/api/admin/instrument-loan-rules/:family` | admin · modulo instrumentLoans | requireModuleEnabled(instrumentLoans), validator×2 | `routes/instrumentLoanRules.js:52` |

### `/api/admin/integrations` (6)

| Metodo | Percorso                                            | Accesso | Middleware       | Sorgente                     |
| ------ | --------------------------------------------------- | ------- | ---------------- | ---------------------------- |
| POST   | `/api/admin/integrations/esse3-csv/apply`           | admin   |                  | `routes/integrations.js:86`  |
| POST   | `/api/admin/integrations/esse3-csv/preview`         | admin   | multerMiddleware | `routes/integrations.js:79`  |
| POST   | `/api/admin/integrations/isidata-csv/apply`         | admin   |                  | `routes/integrations.js:78`  |
| POST   | `/api/admin/integrations/isidata-csv/preview`       | admin   | multerMiddleware | `routes/integrations.js:71`  |
| GET    | `/api/admin/integrations/runs`                      | admin   |                  | `routes/integrations.js:91`  |
| GET    | `/api/admin/integrations/runs/:id/compare-previous` | admin   |                  | `routes/integrations.js:165` |

### `/api/admin/mail-outbox` (5)

| Metodo | Percorso                           | Accesso | Middleware  | Sorgente                   |
| ------ | ---------------------------------- | ------- | ----------- | -------------------------- |
| GET    | `/api/admin/mail-outbox`           | admin   | validator×6 | `routes/mailOutbox.js:52`  |
| DELETE | `/api/admin/mail-outbox/:id`       | admin   | validator   | `routes/mailOutbox.js:171` |
| POST   | `/api/admin/mail-outbox/:id/retry` | admin   | validator   | `routes/mailOutbox.js:145` |
| GET    | `/api/admin/mail-outbox/counts`    | admin   |             | `routes/mailOutbox.js:106` |
| GET    | `/api/admin/mail-outbox/health`    | admin   |             | `routes/mailOutbox.js:117` |

### `/api/admin/mail-settings` (3)

| Metodo | Percorso                        | Accesso | Middleware   | Sorgente                     |
| ------ | ------------------------------- | ------- | ------------ | ---------------------------- |
| GET    | `/api/admin/mail-settings`      | admin   |              | `routes/mailSettings.js:47`  |
| PUT    | `/api/admin/mail-settings`      | admin   | validator×10 | `routes/mailSettings.js:58`  |
| POST   | `/api/admin/mail-settings/test` | admin   | validator    | `routes/mailSettings.js:122` |

### `/api/admin/mail-templates` (6)

| Metodo | Percorso                                    | Accesso | Middleware  | Sorgente                      |
| ------ | ------------------------------------------- | ------- | ----------- | ----------------------------- |
| GET    | `/api/admin/mail-templates`                 | admin   |             | `routes/mailTemplates.js:93`  |
| GET    | `/api/admin/mail-templates/:kind`           | admin   |             | `routes/mailTemplates.js:112` |
| PUT    | `/api/admin/mail-templates/:kind`           | admin   | validator×3 | `routes/mailTemplates.js:130` |
| POST   | `/api/admin/mail-templates/:kind/preview`   | admin   |             | `routes/mailTemplates.js:169` |
| POST   | `/api/admin/mail-templates/:kind/reset`     | admin   |             | `routes/mailTemplates.js:156` |
| POST   | `/api/admin/mail-templates/:kind/send-test` | admin   | validator   | `routes/mailTemplates.js:188` |

### `/api/admin/messaging-settings` (5)

| Metodo | Percorso                                                | Accesso | Middleware | Sorgente                          |
| ------ | ------------------------------------------------------- | ------- | ---------- | --------------------------------- |
| GET    | `/api/admin/messaging-settings`                         | admin   |            | `routes/messagingSettings.js:38`  |
| PUT    | `/api/admin/messaging-settings/:channel`                | admin   |            | `routes/messagingSettings.js:61`  |
| POST   | `/api/admin/messaging-settings/:channel/auto-configure` | admin   |            | `routes/messagingSettings.js:195` |
| POST   | `/api/admin/messaging-settings/:channel/test`           | admin   |            | `routes/messagingSettings.js:113` |
| GET    | `/api/admin/messaging-settings/:channel/webhook-info`   | admin   |            | `routes/messagingSettings.js:139` |

### `/api/admin/monte-ore` (35)

| Metodo | Percorso                                                                  | Accesso                 | Middleware                                         | Sorgente                                    |
| ------ | ------------------------------------------------------------------------- | ----------------------- | -------------------------------------------------- | ------------------------------------------- |
| GET    | `/api/admin/monte-ore`                                                    | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/adminProposals.js:73`      |
| GET    | `/api/admin/monte-ore/:id`                                                | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/adminProposals.js:127`     |
| GET    | `/api/admin/monte-ore/:id/amendments`                                     | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/amendmentDecisions.js:13`  |
| POST   | `/api/admin/monte-ore/:id/amendments/:aid/approve`                        | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/amendmentDecisions.js:48`  |
| POST   | `/api/admin/monte-ore/:id/amendments/:aid/reject`                         | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/amendmentDecisions.js:83`  |
| POST   | `/api/admin/monte-ore/:id/approve`                                        | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/adminProposals.js:242`     |
| POST   | `/api/admin/monte-ore/:id/generate`                                       | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/adminProposals.js:280`     |
| GET    | `/api/admin/monte-ore/:id/preview`                                        | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/adminProposals.js:220`     |
| POST   | `/api/admin/monte-ore/:id/preview`                                        | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/adminProposals.js:228`     |
| POST   | `/api/admin/monte-ore/:id/reject`                                         | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/adminProposals.js:261`     |
| POST   | `/api/admin/monte-ore/:id/revalidate`                                     | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/amendmentDecisions.js:29`  |
| POST   | `/api/admin/monte-ore/:id/revert-to-draft`                                | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/adminProposals.js:339`     |
| POST   | `/api/admin/monte-ore/:id/schedules`                                      | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/adminProposals.js:190`     |
| DELETE | `/api/admin/monte-ore/:id/schedules/:sid`                                 | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/adminProposals.js:205`     |
| PATCH  | `/api/admin/monte-ore/:id/schedules/:sid`                                 | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/adminProposals.js:175`     |
| POST   | `/api/admin/monte-ore/:id/unlock`                                         | admin · modulo monteOre | requireModuleEnabled(monteOre), rejectArchivedYear | `routes/monteOre/adminProposals.js:313`     |
| POST   | `/api/admin/monte-ore/academic-years`                                     | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/adminAcademicYears.js:68`  |
| POST   | `/api/admin/monte-ore/academic-years/:academicYear/activate-for-teachers` | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/adminAcademicYears.js:149` |
| POST   | `/api/admin/monte-ore/academic-years/:academicYear/status`                | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/adminAcademicYears.js:93`  |
| POST   | `/api/admin/monte-ore/academic-years/preview`                             | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/adminAcademicYears.js:55`  |
| GET    | `/api/admin/monte-ore/amendments`                                         | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/amendmentInbox.js:9`       |
| GET    | `/api/admin/monte-ore/amendments/pending/count`                           | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/amendmentInbox.js:35`      |
| GET    | `/api/admin/monte-ore/exam-sessions`                                      | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/examSessions.js:16`        |
| POST   | `/api/admin/monte-ore/exam-sessions`                                      | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/examSessions.js:32`        |
| DELETE | `/api/admin/monte-ore/exam-sessions/:id`                                  | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/examSessions.js:116`       |
| PATCH  | `/api/admin/monte-ore/exam-sessions/:id`                                  | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/examSessions.js:87`        |
| POST   | `/api/admin/monte-ore/import`                                             | admin · modulo monteOre | requireModuleEnabled(monteOre), λ                  | `routes/monteOre/imports.js:72`             |
| GET    | `/api/admin/monte-ore/import-template.xlsx`                               | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/imports.js:48`             |
| GET    | `/api/admin/monte-ore/settings`                                           | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/settings.js:60`            |
| PUT    | `/api/admin/monte-ore/settings`                                           | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/settings.js:75`            |
| GET    | `/api/admin/monte-ore/settings/list`                                      | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/settings.js:49`            |
| GET    | `/api/admin/monte-ore/suspensions`                                        | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/suspensions.js:16`         |
| POST   | `/api/admin/monte-ore/suspensions`                                        | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/suspensions.js:29`         |
| DELETE | `/api/admin/monte-ore/suspensions/:id`                                    | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/suspensions.js:127`        |
| PATCH  | `/api/admin/monte-ore/suspensions/:id`                                    | admin · modulo monteOre | requireModuleEnabled(monteOre)                     | `routes/monteOre/suspensions.js:94`         |

### `/api/admin/oauth-settings` (2)

| Metodo | Percorso                    | Accesso | Middleware | Sorgente                     |
| ------ | --------------------------- | ------- | ---------- | ---------------------------- |
| GET    | `/api/admin/oauth-settings` | admin   |            | `routes/oauthSettings.js:53` |
| PUT    | `/api/admin/oauth-settings` | admin   |            | `routes/oauthSettings.js:81` |

### `/api/admin/ops` (3)

| Metodo | Percorso                                | Accesso | Middleware | Sorgente           |
| ------ | --------------------------------------- | ------- | ---------- | ------------------ |
| GET    | `/api/admin/ops/slow-queries`           | admin   |            | `routes/ops.js:42` |
| GET    | `/api/admin/ops/slow-queries/aggregate` | admin   |            | `routes/ops.js:50` |
| GET    | `/api/admin/ops/snapshot`               | admin   |            | `routes/ops.js:25` |

### `/api/admin/quotas` (4)

| Metodo | Percorso                | Accesso | Middleware  | Sorgente               |
| ------ | ----------------------- | ------- | ----------- | ---------------------- |
| GET    | `/api/admin/quotas`     | admin   |             | `routes/quotas.js:20`  |
| POST   | `/api/admin/quotas`     | admin   | validator×4 | `routes/quotas.js:128` |
| DELETE | `/api/admin/quotas/:id` | admin   |             | `routes/quotas.js:198` |
| PUT    | `/api/admin/quotas/:id` | admin   |             | `routes/quotas.js:163` |

### `/api/admin/rules` (1)

| Metodo | Percorso                   | Accesso | Middleware | Sorgente                    |
| ------ | -------------------------- | ------- | ---------- | --------------------------- |
| POST   | `/api/admin/rules/preview` | admin   |            | `routes/rulesPreview.js:33` |

### `/api/admin/users-overview` (2)

| Metodo | Percorso                            | Accesso | Middleware | Sorgente                     |
| ------ | ----------------------------------- | ------- | ---------- | ---------------------------- |
| GET    | `/api/admin/users-overview`         | admin   |            | `routes/usersOverview.js:15` |
| POST   | `/api/admin/users-overview/realign` | admin   |            | `routes/usersOverview.js:66` |

### `/api/announcements` (1)

| Metodo | Percorso             | Accesso     | Middleware      | Sorgente                     |
| ------ | -------------------- | ----------- | --------------- | ---------------------------- |
| GET    | `/api/announcements` | autenticato | requireApproved | `routes/announcements.js:26` |

### `/api/app-icons` (1)

| Metodo | Percorso         | Accesso  | Middleware | Sorgente                |
| ------ | ---------------- | -------- | ---------- | ----------------------- |
| GET    | `/api/app-icons` | pubblico |            | `routes/appIcons.js:70` |

### `/api/auth` (23)

| Metodo | Percorso                                   | Accesso     | Middleware                               | Sorgente             |
| ------ | ------------------------------------------ | ----------- | ---------------------------------------- | -------------------- |
| POST   | `/api/auth/2fa/disable`                    | autenticato | tfaVerifyLimiter                         | `routes/auth.js:585` |
| POST   | `/api/auth/2fa/recovery`                   | autenticato | tfaVerifyLimiter                         | `routes/auth.js:585` |
| POST   | `/api/auth/2fa/resend`                     | pubblico    | tfaResendLimiter                         | `routes/auth.js:529` |
| POST   | `/api/auth/2fa/setup`                      | autenticato | tfaResendLimiter                         | `routes/auth.js:511` |
| GET    | `/api/auth/2fa/status`                     | autenticato |                                          | `routes/auth.js:596` |
| POST   | `/api/auth/2fa/verify`                     | pubblico    | tfaVerifyLimiter                         | `routes/auth.js:564` |
| POST   | `/api/auth/change-password`                | autenticato | validator×2                              | `routes/auth.js:411` |
| POST   | `/api/auth/forgot-password`                | pubblico    | passwordResetRequestLimiter, validator   | `routes/auth.js:699` |
| GET    | `/api/auth/google`                         | pubblico    |                                          | `routes/auth.js:617` |
| GET    | `/api/auth/google/callback`                | pubblico    | λ                                        | `routes/auth.js:649` |
| GET    | `/api/auth/ical-token`                     | autenticato |                                          | `routes/auth.js:396` |
| POST   | `/api/auth/ical-token`                     | autenticato |                                          | `routes/auth.js:401` |
| POST   | `/api/auth/login`                          | pubblico    | loginLimiter                             | `routes/auth.js:192` |
| POST   | `/api/auth/logout`                         | autenticato |                                          | `routes/auth.js:465` |
| GET    | `/api/auth/me`                             | autenticato |                                          | `routes/auth.js:250` |
| PATCH  | `/api/auth/me`                             | autenticato | validator×8                              | `routes/auth.js:261` |
| DELETE | `/api/auth/me/photo`                       | autenticato |                                          | `routes/auth.js:366` |
| POST   | `/api/auth/me/photo`                       | autenticato | multerMiddleware                         | `routes/auth.js:354` |
| GET    | `/api/auth/microsoft`                      | pubblico    |                                          | `routes/auth.js:661` |
| GET    | `/api/auth/microsoft/callback`             | pubblico    | λ                                        | `routes/auth.js:668` |
| POST   | `/api/auth/register`                       | pubblico    | registerLimiter, validator×7             | `routes/auth.js:88`  |
| POST   | `/api/auth/reset-password`                 | pubblico    | passwordResetConfirmLimiter, validator×2 | `routes/auth.js:801` |
| GET    | `/api/auth/reset-password/:token/validate` | pubblico    | passwordResetConfirmLimiter              | `routes/auth.js:778` |

### `/api/booking-types` (1)

| Metodo | Percorso             | Accesso     | Middleware | Sorgente                    |
| ------ | -------------------- | ----------- | ---------- | --------------------------- |
| GET    | `/api/booking-types` | autenticato |            | `routes/bookingTypes.js:44` |

### `/api/bookings` (34)

| Metodo | Percorso                                 | Accesso     | Middleware                                                                        | Sorgente                                |
| ------ | ---------------------------------------- | ----------- | --------------------------------------------------------------------------------- | --------------------------------------- |
| GET    | `/api/bookings`                          | autenticato |                                                                                   | `routes/bookings/read.js:100`           |
| POST   | `/api/bookings`                          | autenticato | requireApproved, requireCompleteProfile, validator×6                              | `routes/bookings/create.js:72`          |
| DELETE | `/api/bookings/:id`                      | autenticato |                                                                                   | `routes/bookings/updateAndCancel.js:41` |
| GET    | `/api/bookings/:id`                      | autenticato |                                                                                   | `routes/bookings/read.js:234`           |
| PUT    | `/api/bookings/:id`                      | autenticato | requireApproved, requireCompleteProfile                                           | `routes/bookings/updateAndCancel.js:10` |
| POST   | `/api/bookings/:id/approve`              | admin       |                                                                                   | `routes/bookings/approvals.js:37`       |
| POST   | `/api/bookings/:id/checkin`              | autenticato |                                                                                   | `routes/bookings/checkIn.js:21`         |
| DELETE | `/api/bookings/:id/concert`              | autenticato |                                                                                   | `routes/bookings/concerts.js:131`       |
| GET    | `/api/bookings/:id/concert`              | autenticato |                                                                                   | `routes/bookings/concerts.js:57`        |
| PUT    | `/api/bookings/:id/concert`              | autenticato |                                                                                   | `routes/bookings/concerts.js:71`        |
| DELETE | `/api/bookings/:id/concert/poster`       | autenticato |                                                                                   | `routes/bookings/concerts.js:180`       |
| POST   | `/api/bookings/:id/concert/poster`       | autenticato | multerMiddleware                                                                  | `routes/bookings/concerts.js:144`       |
| POST   | `/api/bookings/:id/reject`               | admin       |                                                                                   | `routes/bookings/approvals.js:49`       |
| GET    | `/api/bookings/availability/:roomId`     | autenticato |                                                                                   | `routes/bookings/availability.js:216`   |
| POST   | `/api/bookings/bulk-cancel`              | admin       |                                                                                   | `routes/bookings/adminActions.js:15`    |
| GET    | `/api/bookings/checkin-candidates`       | autenticato |                                                                                   | `routes/bookings/read.js:169`           |
| GET    | `/api/bookings/ical`                     | pubblico    | icalLimiter                                                                       | `routes/bookings/read.js:33`            |
| GET    | `/api/bookings/mine/pending`             | autenticato |                                                                                   | `routes/bookings/approvals.js:25`       |
| GET    | `/api/bookings/pending`                  | admin       |                                                                                   | `routes/bookings/read.js:215`           |
| GET    | `/api/bookings/pending/count`            | admin       |                                                                                   | `routes/bookings/approvals.js:19`       |
| DELETE | `/api/bookings/recurrences/:id`          | autenticato |                                                                                   | `routes/bookings/recurring.js:224`      |
| GET    | `/api/bookings/recurrences/:id`          | autenticato |                                                                                   | `routes/bookings/recurring.js:268`      |
| POST   | `/api/bookings/recurring`                | autenticato | requireApproved, requireCompleteProfile, recurringBookingLimiter, λ, validator×12 | `routes/bookings/recurring.js:55`       |
| POST   | `/api/bookings/swap`                     | admin       |                                                                                   | `routes/bookings/adminActions.js:57`    |
| GET    | `/api/bookings/templates`                | autenticato |                                                                                   | `routes/bookingTemplates.js:92`         |
| POST   | `/api/bookings/templates`                | autenticato | requireApproved, requireCompleteProfile, validator×8                              | `routes/bookingTemplates.js:111`        |
| DELETE | `/api/bookings/templates/:id`            | autenticato |                                                                                   | `routes/bookingTemplates.js:237`        |
| PUT    | `/api/bookings/templates/:id`            | autenticato | requireApproved, requireCompleteProfile, validator×9                              | `routes/bookingTemplates.js:174`        |
| POST   | `/api/bookings/templates/:id/quick-book` | autenticato | requireApproved, requireCompleteProfile                                           | `routes/bookingTemplates.js:254`        |
| GET    | `/api/bookings/usage/me`                 | autenticato |                                                                                   | `routes/bookings/availability.js:25`    |
| POST   | `/api/bookings/waitlist`                 | autenticato | requireApproved, requireCompleteProfile                                           | `routes/waitlist.js:46`                 |
| DELETE | `/api/bookings/waitlist/:id`             | autenticato |                                                                                   | `routes/waitlist.js:235`                |
| POST   | `/api/bookings/waitlist/:id/claim`       | autenticato | requireApproved, requireCompleteProfile                                           | `routes/waitlist.js:146`                |
| GET    | `/api/bookings/waitlist/me`              | autenticato |                                                                                   | `routes/waitlist.js:17`                 |

### `/api/contract-types` (5)

| Metodo | Percorso                         | Accesso     | Middleware | Sorgente                      |
| ------ | -------------------------------- | ----------- | ---------- | ----------------------------- |
| GET    | `/api/contract-types`            | autenticato |            | `routes/contractTypes.js:79`  |
| POST   | `/api/contract-types`            | admin       |            | `routes/contractTypes.js:163` |
| DELETE | `/api/contract-types/:id`        | admin       |            | `routes/contractTypes.js:288` |
| PUT    | `/api/contract-types/:id`        | admin       |            | `routes/contractTypes.js:223` |
| GET    | `/api/contract-types/:id/impact` | admin       |            | `routes/contractTypes.js:103` |

### `/api/course-levels` (5)

| Metodo | Percorso                         | Accesso  | Middleware  | Sorgente                    |
| ------ | -------------------------------- | -------- | ----------- | --------------------------- |
| GET    | `/api/course-levels`             | pubblico |             | `routes/courseLevels.js:13` |
| POST   | `/api/course-levels`             | admin    | validator×2 | `routes/courseLevels.js:38` |
| DELETE | `/api/course-levels/:id`         | admin    |             | `routes/courseLevels.js:73` |
| PUT    | `/api/course-levels/:id`         | admin    |             | `routes/courseLevels.js:62` |
| POST   | `/api/course-levels/bulk-delete` | admin    |             | `routes/courseLevels.js:24` |

### `/api/courses` (8)

| Metodo | Percorso                   | Accesso  | Middleware  | Sorgente                |
| ------ | -------------------------- | -------- | ----------- | ----------------------- |
| GET    | `/api/courses`             | pubblico |             | `routes/courses.js:57`  |
| POST   | `/api/courses`             | admin    | validator×3 | `routes/courses.js:217` |
| DELETE | `/api/courses/:id`         | admin    |             | `routes/courses.js:250` |
| GET    | `/api/courses/:id`         | pubblico |             | `routes/courses.js:204` |
| PUT    | `/api/courses/:id`         | admin    |             | `routes/courses.js:242` |
| POST   | `/api/courses/bulk-delete` | admin    |             | `routes/courses.js:179` |
| GET    | `/api/courses/export.csv`  | admin    |             | `routes/courses.js:69`  |
| POST   | `/api/courses/import`      | admin    |             | `routes/courses.js:94`  |

### `/api/csp-report` (1)

| Metodo | Percorso          | Accesso  | Middleware    | Sorgente                 |
| ------ | ----------------- | -------- | ------------- | ------------------------ |
| POST   | `/api/csp-report` | pubblico | λ, jsonParser | `routes/cspReport.js:42` |

### `/api/docs` (4)

| Metodo | Percorso                            | Accesso     | Middleware | Sorgente             |
| ------ | ----------------------------------- | ----------- | ---------- | -------------------- |
| GET    | `/api/docs`                         | autenticato |            | `routes/docs.js:134` |
| GET    | `/api/docs/:slug`                   | autenticato |            | `routes/docs.js:69`  |
| GET    | `/api/docs/:slug/screenshots/:file` | pubblico    |            | `routes/docs.js:128` |
| GET    | `/api/docs/screenshots/:file`       | pubblico    |            | `routes/docs.js:127` |

### `/api/health` (1)

| Metodo | Percorso      | Accesso  | Middleware | Sorgente     |
| ------ | ------------- | -------- | ---------- | ------------ |
| GET    | `/api/health` | pubblico |            | `app.js:346` |

### `/api/instruments` (11)

| Metodo | Percorso                                | Accesso                              | Middleware                                              | Sorgente                    |
| ------ | --------------------------------------- | ------------------------------------ | ------------------------------------------------------- | --------------------------- |
| GET    | `/api/instruments`                      | autenticato · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)                   | `routes/instruments.js:47`  |
| POST   | `/api/instruments`                      | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans), validator×4      | `routes/instruments.js:221` |
| DELETE | `/api/instruments/:id`                  | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                   | `routes/instruments.js:310` |
| GET    | `/api/instruments/:id`                  | autenticato · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)                   | `routes/instruments.js:201` |
| PUT    | `/api/instruments/:id`                  | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                   | `routes/instruments.js:272` |
| DELETE | `/api/instruments/:id/photo`            | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                   | `routes/instruments.js:362` |
| POST   | `/api/instruments/:id/photo`            | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans), multerMiddleware | `routes/instruments.js:329` |
| POST   | `/api/instruments/bulk-delete`          | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                   | `routes/instruments.js:153` |
| POST   | `/api/instruments/bulk-toggle-loanable` | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                   | `routes/instruments.js:183` |
| GET    | `/api/instruments/export`               | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                   | `routes/instruments.js:116` |
| POST   | `/api/instruments/import`               | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                   | `routes/instruments.js:131` |

### `/api/loans` (10)

| Metodo | Percorso                 | Accesso                              | Middleware                                                          | Sorgente                        |
| ------ | ------------------------ | ------------------------------------ | ------------------------------------------------------------------- | ------------------------------- |
| GET    | `/api/loans`             | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                               | `routes/instrumentLoans.js:38`  |
| POST   | `/api/loans`             | autenticato · modulo instrumentLoans | requireModuleEnabled(instrumentLoans), requireApproved, validator×4 | `routes/instrumentLoans.js:98`  |
| DELETE | `/api/loans/:id`         | autenticato · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)                               | `routes/instrumentLoans.js:157` |
| POST   | `/api/loans/:id/approve` | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                               | `routes/instrumentLoans.js:132` |
| GET    | `/api/loans/:id/pdf`     | autenticato · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)                               | `routes/instrumentLoans.js:169` |
| POST   | `/api/loans/:id/reject`  | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                               | `routes/instrumentLoans.js:137` |
| POST   | `/api/loans/:id/return`  | autenticato · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)                               | `routes/instrumentLoans.js:146` |
| GET    | `/api/loans/expiring`    | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                               | `routes/instrumentLoans.js:78`  |
| GET    | `/api/loans/mine`        | autenticato · modulo instrumentLoans | requireModuleEnabled(instrumentLoans)                               | `routes/instrumentLoans.js:23`  |
| GET    | `/api/loans/overdue`     | admin · modulo instrumentLoans       | requireModuleEnabled(instrumentLoans)                               | `routes/instrumentLoans.js:65`  |

### `/api/messaging` (4)

| Metodo | Percorso                                | Accesso  | Middleware | Sorgente                        |
| ------ | --------------------------------------- | -------- | ---------- | ------------------------------- |
| POST   | `/api/messaging/signal_cli/webhook`     | pubblico |            | `routes/messagingWebhook.js:39` |
| POST   | `/api/messaging/telegram/webhook`       | pubblico |            | `routes/messagingWebhook.js:39` |
| GET    | `/api/messaging/whatsapp_cloud/webhook` | pubblico |            | `routes/messagingWebhook.js:24` |
| POST   | `/api/messaging/whatsapp_cloud/webhook` | pubblico |            | `routes/messagingWebhook.js:39` |

### `/api/monte-ore` (19)

| Metodo | Percorso                                   | Accesso                         | Middleware                                      | Sorgente                                   |
| ------ | ------------------------------------------ | ------------------------------- | ----------------------------------------------- | ------------------------------------------ |
| GET    | `/api/monte-ore/academic-years`            | autenticato · modulo monteOre   | requireModuleEnabled(monteOre)                  | `routes/monteOre/academicYears.js:28`      |
| GET    | `/api/monte-ore/me`                        | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherProposals.js:70`   |
| PUT    | `/api/monte-ore/me`                        | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherProposals.js:137`  |
| GET    | `/api/monte-ore/me/amendments`             | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherAmendments.js:344` |
| POST   | `/api/monte-ore/me/amendments`             | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherAmendments.js:284` |
| POST   | `/api/monte-ore/me/amendments/add-new-day` | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherAmendments.js:81`  |
| GET    | `/api/monte-ore/me/calendar`               | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherCalendar.js:28`    |
| POST   | `/api/monte-ore/me/regenerate-slots`       | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherCalendar.js:62`    |
| POST   | `/api/monte-ore/me/schedules`              | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherProposals.js:163`  |
| DELETE | `/api/monte-ore/me/schedules/:id`          | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherProposals.js:222`  |
| PATCH  | `/api/monte-ore/me/schedules/:id`          | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherProposals.js:194`  |
| GET    | `/api/monte-ore/me/slots`                  | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherCalendar.js:90`    |
| POST   | `/api/monte-ore/me/slots/:id/change-room`  | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherAmendments.js:192` |
| POST   | `/api/monte-ore/me/slots/:id/change-time`  | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherAmendments.js:150` |
| POST   | `/api/monte-ore/me/slots/:id/move-to`      | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherAmendments.js:232` |
| POST   | `/api/monte-ore/me/slots/:id/toggle`       | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherCalendar.js:115`   |
| POST   | `/api/monte-ore/me/slots/select`           | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherAmendments.js:306` |
| POST   | `/api/monte-ore/me/submit`                 | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherProposals.js:259`  |
| GET    | `/api/monte-ore/me/threshold`              | docente,admin · modulo monteOre | requireModuleEnabled(monteOre), requireApproved | `routes/monteOre/teacherProposals.js:39`   |

### `/api/public` (6)

| Metodo | Percorso                     | Accesso  | Middleware | Sorgente               |
| ------ | ---------------------------- | -------- | ---------- | ---------------------- |
| GET    | `/api/public/agenda`         | pubblico |            | `routes/public.js:169` |
| GET    | `/api/public/announcements`  | pubblico |            | `routes/public.js:357` |
| GET    | `/api/public/concerts`       | pubblico |            | `routes/public.js:105` |
| GET    | `/api/public/display-config` | pubblico |            | `routes/public.js:58`  |
| GET    | `/api/public/institute`      | pubblico |            | `routes/public.js:43`  |
| GET    | `/api/public/stats`          | pubblico |            | `routes/public.js:283` |

### `/api/ready` (1)

| Metodo | Percorso     | Accesso  | Middleware | Sorgente     |
| ------ | ------------ | -------- | ---------- | ------------ |
| GET    | `/api/ready` | pubblico |            | `app.js:370` |

### `/api/rules` (9)

| Metodo | Percorso                                       | Accesso     | Middleware   | Sorgente              |
| ------ | ---------------------------------------------- | ----------- | ------------ | --------------------- |
| GET    | `/api/rules`                                   | autenticato |              | `routes/rules.js:22`  |
| GET    | `/api/rules/:role`                             | autenticato |              | `routes/rules.js:275` |
| PUT    | `/api/rules/:role`                             | admin       | validator×13 | `routes/rules.js:290` |
| GET    | `/api/rules/exceptions`                        | autenticato |              | `routes/rules.js:36`  |
| POST   | `/api/rules/exceptions`                        | admin       |              | `routes/rules.js:142` |
| DELETE | `/api/rules/exceptions/:id`                    | admin       |              | `routes/rules.js:267` |
| PUT    | `/api/rules/exceptions/:id`                    | admin       |              | `routes/rules.js:247` |
| POST   | `/api/rules/exceptions/:id/cancel-overlapping` | admin       |              | `routes/rules.js:225` |
| POST   | `/api/rules/exceptions/preview-overlaps`       | admin       |              | `routes/rules.js:163` |

### `/api/structure` (48)

| Metodo | Percorso                                         | Accesso     | Middleware                | Sorgente                                     |
| ------ | ------------------------------------------------ | ----------- | ------------------------- | -------------------------------------------- |
| GET    | `/api/structure/buildings`                       | autenticato |                           | `routes/structure/buildings.js:45`           |
| POST   | `/api/structure/buildings`                       | admin       | validator×3               | `routes/structure/buildings.js:156`          |
| DELETE | `/api/structure/buildings/:id`                   | admin       |                           | `routes/structure/buildings.js:190`          |
| GET    | `/api/structure/buildings/:id`                   | autenticato |                           | `routes/structure/buildings.js:145`          |
| PUT    | `/api/structure/buildings/:id`                   | admin       |                           | `routes/structure/buildings.js:183`          |
| PATCH  | `/api/structure/buildings/:id/checkin-default`   | admin       |                           | `routes/structure/buildings.js:109`          |
| POST   | `/api/structure/buildings/bulk-delete`           | admin       |                           | `routes/structure/buildings.js:174`          |
| GET    | `/api/structure/buildings/checkin-defaults`      | admin       |                           | `routes/structure/buildings.js:67`           |
| GET    | `/api/structure/checkin-settings`                | admin       |                           | `routes/structure/checkInSettings.js:18`     |
| PUT    | `/api/structure/checkin-settings`                | admin       |                           | `routes/structure/checkInSettings.js:36`     |
| GET    | `/api/structure/equipment`                       | autenticato |                           | `routes/structure/equipment.js:31`           |
| POST   | `/api/structure/equipment`                       | admin       | validator×2               | `routes/structure/equipment.js:42`           |
| GET    | `/api/structure/equipment-templates`             | autenticato |                           | `routes/structure/equipmentTemplates.js:24`  |
| POST   | `/api/structure/equipment-templates`             | admin       | validator                 | `routes/structure/equipmentTemplates.js:137` |
| DELETE | `/api/structure/equipment-templates/:id`         | admin       |                           | `routes/structure/equipmentTemplates.js:172` |
| PUT    | `/api/structure/equipment-templates/:id`         | admin       |                           | `routes/structure/equipmentTemplates.js:161` |
| POST   | `/api/structure/equipment-templates/bulk-delete` | admin       |                           | `routes/structure/equipmentTemplates.js:30`  |
| GET    | `/api/structure/equipment-templates/export.csv`  | admin       |                           | `routes/structure/equipmentTemplates.js:50`  |
| POST   | `/api/structure/equipment-templates/import`      | admin       |                           | `routes/structure/equipmentTemplates.js:72`  |
| DELETE | `/api/structure/equipment/:id`                   | admin       |                           | `routes/structure/equipment.js:62`           |
| PUT    | `/api/structure/equipment/:id`                   | admin       |                           | `routes/structure/equipment.js:55`           |
| GET    | `/api/structure/export.csv`                      | admin       |                           | `routes/structure/importExport.js:27`        |
| POST   | `/api/structure/import`                          | admin       |                           | `routes/structure/importExport.js:141`       |
| GET    | `/api/structure/institutes`                      | autenticato |                           | `routes/structure/institutes.js:72`          |
| POST   | `/api/structure/institutes`                      | admin       | validator                 | `routes/structure/institutes.js:113`         |
| DELETE | `/api/structure/institutes/:id`                  | admin       |                           | `routes/structure/instituteAdmin.js:37`      |
| GET    | `/api/structure/institutes/:id`                  | autenticato |                           | `routes/structure/institutes.js:93`          |
| PUT    | `/api/structure/institutes/:id`                  | admin       |                           | `routes/structure/institutes.js:126`         |
| DELETE | `/api/structure/institutes/:id/logo`             | admin       |                           | `routes/structure/instituteAdmin.js:92`      |
| POST   | `/api/structure/institutes/:id/logo`             | admin       | loadInstitute, uploadLogo | `routes/structure/instituteAdmin.js:74`      |
| GET    | `/api/structure/institutes/public`               | pubblico    |                           | `routes/structure/institutes.js:23`          |
| GET    | `/api/structure/module-settings`                 | admin       |                           | `routes/structure/moduleSettings.js:28`      |
| PUT    | `/api/structure/module-settings`                 | admin       |                           | `routes/structure/moduleSettings.js:42`      |
| GET    | `/api/structure/module-settings/registry`        | admin       |                           | `routes/structure/moduleSettings.js:24`      |
| GET    | `/api/structure/rooms`                           | autenticato |                           | `routes/structure/rooms.js:55`               |
| POST   | `/api/structure/rooms`                           | admin       | validator×3               | `routes/structure/rooms.js:244`              |
| DELETE | `/api/structure/rooms/:id`                       | admin       |                           | `routes/structure/roomsAdmin.js:92`          |
| GET    | `/api/structure/rooms/:id`                       | autenticato |                           | `routes/structure/rooms.js:233`              |
| PUT    | `/api/structure/rooms/:id`                       | admin       |                           | `routes/structure/rooms.js:257`              |
| DELETE | `/api/structure/rooms/:id/photo`                 | admin       |                           | `routes/structure/roomsAdmin.js:84`          |
| POST   | `/api/structure/rooms/:id/photo`                 | admin       | multerMiddleware          | `routes/structure/roomsAdmin.js:47`          |
| GET    | `/api/structure/rooms/:id/qr`                    | admin       |                           | `routes/structure/roomQr.js:49`              |
| POST   | `/api/structure/rooms/:id/qr/regenerate`         | admin       |                           | `routes/structure/roomQr.js:138`             |
| POST   | `/api/structure/rooms/bulk-delete`               | admin       |                           | `routes/structure/rooms.js:48`               |
| GET    | `/api/structure/rooms/qr-overview`               | admin       |                           | `routes/structure/rooms.js:200`              |
| POST   | `/api/structure/rooms/qr/bulk-regenerate`        | admin       |                           | `routes/structure/roomQr.js:161`             |
| GET    | `/api/structure/rooms/qr/download-all`           | admin       |                           | `routes/structure/roomQr.js:84`              |
| GET    | `/api/structure/rooms/search`                    | autenticato |                           | `routes/structure/rooms.js:99`               |

### `/api/users` (24)

| Metodo | Percorso                             | Accesso     | Middleware                   | Sorgente                   |
| ------ | ------------------------------------ | ----------- | ---------------------------- | -------------------------- |
| GET    | `/api/users`                         | admin       |                              | `routes/users.js:200`      |
| POST   | `/api/users`                         | admin       |                              | `routes/users.js:147`      |
| DELETE | `/api/users/:id`                     | admin       |                              | `routes/users.js:491`      |
| GET    | `/api/users/:id`                     | admin       |                              | `routes/users.js:257`      |
| PUT    | `/api/users/:id`                     | admin       |                              | `routes/users.js:418`      |
| POST   | `/api/users/:id/approve`             | admin       |                              | `routes/users.js:228`      |
| PUT    | `/api/users/:id/monte-ore-override`  | admin       |                              | `routes/users.js:278`      |
| POST   | `/api/users/:id/reject`              | admin       |                              | `routes/users.js:237`      |
| POST   | `/api/users/:id/reset-bounce`        | admin       |                              | `routes/users.js:247`      |
| POST   | `/api/users/:id/send-setup-link`     | admin       |                              | `routes/users.js:592`      |
| POST   | `/api/users/bulk-approve`            | admin       |                              | `routes/users.js:519`      |
| POST   | `/api/users/bulk-delete`             | admin       |                              | `routes/users.js:539`      |
| GET    | `/api/users/export.csv`              | admin       |                              | `routes/users.js:49`       |
| POST   | `/api/users/import`                  | admin       | multerMiddleware             | `routes/users.js:117`      |
| GET    | `/api/users/me/bot-bindings`         | autenticato |                              | `routes/botBindings.js:28` |
| DELETE | `/api/users/me/bot-bindings/:id`     | autenticato |                              | `routes/botBindings.js:76` |
| POST   | `/api/users/me/bot-bindings/confirm` | autenticato |                              | `routes/botBindings.js:68` |
| POST   | `/api/users/me/bot-bindings/init`    | autenticato |                              | `routes/botBindings.js:50` |
| GET    | `/api/users/me/gdpr/consent`         | autenticato |                              | `routes/gdpr.js:259`       |
| POST   | `/api/users/me/gdpr/consent`         | autenticato |                              | `routes/gdpr.js:290`       |
| POST   | `/api/users/me/gdpr/delete-request`  | autenticato | gdprLimiter                  | `routes/gdpr.js:188`       |
| GET    | `/api/users/me/gdpr/export`          | autenticato | requireApproved, gdprLimiter | `routes/gdpr.js:75`        |
| GET    | `/api/users/pending/count`           | admin       |                              | `routes/users.js:222`      |
| POST   | `/api/users/send-setup-links-bulk`   | admin       |                              | `routes/users.js:631`      |

## Dipendenze per file di route

| File                                     | Servizi                                                                                                                    | Modelli                                                                                  | Lib                                                         |
| ---------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| `app.js`                                 | emailService, storage                                                                                                      |                                                                                          | dbErrors, domainError, logger, sentry                       |
| `routes/analytics.js`                    | analyticsMetrics, analyticsPdf                                                                                             | Booking, Building, Room, User                                                            | domainError, institutionTime                                |
| `routes/announcements.js`                | audienceMatcher                                                                                                            | Announcement                                                                             | pagination                                                  |
| `routes/announcementsAdmin.js`           | announcementEmail, audienceMatcher                                                                                         | Announcement, Building, Course, User                                                     | domainError                                                 |
| `routes/appIcons.js`                     |                                                                                                                            |                                                                                          |                                                             |
| `routes/auditLog.js`                     | auditIntegrity                                                                                                             | AuditLog, User                                                                           | pagination                                                  |
| `routes/auth.js`                         | auth/sendPasswordReset, authSecurity, authSession, storage, twoFa, twoFaFlow                                               | Course, PasswordResetToken, User                                                         | access, domainError, logger                                 |
| `routes/backups.js`                      | backupScheduler                                                                                                            | BackupSettings                                                                           | config, domainError, logger                                 |
| `routes/bookingTemplates.js`             | bookingLifecycle                                                                                                           | BookingTemplate, Building, Room                                                          | institutionTime                                             |
| `routes/bookingTypes.js`                 |                                                                                                                            | BookingTypeCatalog                                                                       | domainError, sanitize                                       |
| `routes/bookings/adminActions.js`        | bookingLifecycle                                                                                                           | Booking                                                                                  |                                                             |
| `routes/bookings/approvals.js`           | bookingLifecycle                                                                                                           | Booking, Building, Room                                                                  |                                                             |
| `routes/bookings/availability.js`        | bookingValidator                                                                                                           | Booking, BookingQuota, BookingRule, Equipment, Room, User                                | access, institutionTime                                     |
| `routes/bookings/checkIn.js`             |                                                                                                                            | Booking, Building, Institute, Room                                                       | checkInPolicy, network                                      |
| `routes/bookings/concerts.js`            | storage                                                                                                                    | Booking, ConcertInfo                                                                     | access                                                      |
| `routes/bookings/create.js`              | bookingLifecycle, bookingSuggestions                                                                                       | Booking, User                                                                            | access                                                      |
| `routes/bookings/read.js`                | icalService                                                                                                                | Booking, Building, ConcertInfo, Equipment, Institute, Room, User                         | access, checkInPolicy, institutionTime, pagination, secrets |
| `routes/bookings/recurring.js`           | bookingLifecycle, recurrenceExpander                                                                                       | Booking, BookingRecurrence, BookingRule, Building, Room                                  | access                                                      |
| `routes/bookings/updateAndCancel.js`     | bookingLifecycle                                                                                                           |                                                                                          |                                                             |
| `routes/botBindings.js`                  | messaging/rateLimit                                                                                                        | BotBinding, ChatSession                                                                  | domainError                                                 |
| `routes/contractTypes.js`                |                                                                                                                            | ContractType, Institute, MonteOreProposal, User                                          | access, domainError, logger                                 |
| `routes/courseLevels.js`                 |                                                                                                                            | CourseLevel                                                                              | domainError                                                 |
| `routes/courses.js`                      |                                                                                                                            | Course, User                                                                             | domainError                                                 |
| `routes/cspReport.js`                    |                                                                                                                            |                                                                                          | logger, sentry                                              |
| `routes/docs.js`                         |                                                                                                                            |                                                                                          | domainError                                                 |
| `routes/excelExport.js`                  | excelExporter                                                                                                              |                                                                                          | domainError                                                 |
| `routes/gdpr.js`                         | removal                                                                                                                    | AuditLog, Booking, Building, Instrument, InstrumentLoan, Room, User, UserConsent         | access, domainError, logger                                 |
| `routes/groupRoleMap.js`                 |                                                                                                                            | GroupRoleMap, OAuthSettings                                                              | crypto, domainError, group-role-map, ms-graph               |
| `routes/instrumentLoanRules.js`          |                                                                                                                            | Course, InstrumentLoanRule                                                               | access, domainError                                         |
| `routes/instrumentLoans.js`              | instrumentLoanPdf, loanLifecycle                                                                                           | Institute, Instrument, InstrumentLoan                                                    | access, domainError, institutionTime, pagination            |
| `routes/instruments.js`                  | instrumentImporter, loanLifecycle, storage                                                                                 | Instrument, InstrumentLoan, User                                                         | access, domainError                                         |
| `routes/integrations.js`                 | integrations/importWorkflow, integrations/isidata/csvImporter                                                              | IntegrationSyncRun, User                                                                 | domainError, pagination                                     |
| `routes/loanQuotas.js`                   |                                                                                                                            | Instrument, InstrumentLoanQuota                                                          | domainError                                                 |
| `routes/mailOutbox.js`                   | emailService                                                                                                               | MailOutbox                                                                               | domainError                                                 |
| `routes/mailSettings.js`                 | emailService                                                                                                               | MailSettings                                                                             | crypto, domainError                                         |
| `routes/mailTemplates.js`                | emailService, mailTemplateDefaults, templateRenderer                                                                       | MailTemplate                                                                             | domainError                                                 |
| `routes/messagingSettings.js`            | messaging, messaging/telegramSetup                                                                                         | MessagingSettings                                                                        | crypto, domainError                                         |
| `routes/messagingWebhook.js`             | messaging, messaging/adapters/whatsapp_cloud                                                                               |                                                                                          |                                                             |
| `routes/monteOre/academicYears.js`       | academicYearContext, monteOreCalendarService                                                                               | MonteOreSettings                                                                         | access                                                      |
| `routes/monteOre/adminAcademicYears.js`  | academicYearBootstrap, academicYearConfig, monteOreCalendarService, monteOreCalendarUpdateService, monteOreWorkflowService | Institute, MonteOreSettings                                                              |                                                             |
| `routes/monteOre/adminProposals.js`      | monteOreBookingGenerator, monteOreSlotService, monteOreWorkflowService                                                     | Building, MonteOreProposal, MonteOreSchedule, MonteOreSettings, MonteOreSlot, Room, User | pagination                                                  |
| `routes/monteOre/amendmentDecisions.js`  | monteOreWorkflowService                                                                                                    | MonteOreAmendment, MonteOreSlot, User                                                    |                                                             |
| `routes/monteOre/amendmentInbox.js`      |                                                                                                                            | MonteOreAmendment, MonteOreProposal, MonteOreSlot, User                                  |                                                             |
| `routes/monteOre/examSessions.js`        | academicYearContext, monteOreCalendarUpdateService                                                                         | MonteOreSettings, MonteOreSuspension                                                     |                                                             |
| `routes/monteOre/imports.js`             | academicYearContext, monteOreImportService, monteOreTemplateService, monteOreWorkflowService                               | MonteOreSettings, MonteOreSuspension, User                                               |                                                             |
| `routes/monteOre/settings.js`            | academicYearBootstrap, academicYearConfig, academicYearContext, monteOreCalendarUpdateService, monteOreWorkflowService     | MonteOreSettings                                                                         |                                                             |
| `routes/monteOre/suspensions.js`         | academicYearContext, monteOreCalendarUpdateService                                                                         | BookingRuleException, MonteOreSettings, MonteOreSuspension                               |                                                             |
| `routes/monteOre/teacherAmendments.js`   | academicYearContext, monteOrePlanRules, monteOreSlotService, monteOreWorkflowService                                       | MonteOreAmendment, MonteOreProposal, MonteOreSettings, MonteOreSlot, Room                |                                                             |
| `routes/monteOre/teacherCalendar.js`     | academicYearContext, monteOreCalendarService, monteOrePlanRules, monteOreSlotService, monteOreWorkflowService              | MonteOreProposal, MonteOreSettings, MonteOreSlot, MonteOreSuspension                     |                                                             |
| `routes/monteOre/teacherProposals.js`    | academicYearContext, monteOreSlotService, monteOreThresholdService, monteOreWorkflowService                                | Building, MonteOreProposal, MonteOreSchedule, MonteOreSettings, MonteOreSlot, Room       |                                                             |
| `routes/oauthSettings.js`                |                                                                                                                            | OAuthSettings                                                                            | crypto, emailDomainPolicy                                   |
| `routes/ops.js`                          | opsSnapshot                                                                                                                |                                                                                          | logger, pagination, slowQueryRecorder                       |
| `routes/public.js`                       | audienceMatcher, kioskStats                                                                                                | Announcement, Booking, Building, ConcertInfo, Institute, Room, User                      | domainError, institutionTime                                |
| `routes/quotas.js`                       |                                                                                                                            | BookingQuota                                                                             | domainError                                                 |
| `routes/rules.js`                        | exceptionOverlapService                                                                                                    | BookingRule, BookingRuleException, Room                                                  | access, domainError                                         |
| `routes/rulesPreview.js`                 | bookingValidator                                                                                                           |                                                                                          | domainError                                                 |
| `routes/structure/buildings.js`          | removal                                                                                                                    | Building, Equipment, Institute, Room                                                     | domainError, sanitize                                       |
| `routes/structure/checkInSettings.js`    |                                                                                                                            | Institute                                                                                | domainError, network                                        |
| `routes/structure/equipment.js`          |                                                                                                                            | Equipment, Room                                                                          | domainError, sanitize                                       |
| `routes/structure/equipmentTemplates.js` |                                                                                                                            | EquipmentTemplate                                                                        | domainError, sanitize                                       |
| `routes/structure/importExport.js`       | structureImporter                                                                                                          | Building, Institute                                                                      | domainError                                                 |
| `routes/structure/instituteAdmin.js`     | removal, storage                                                                                                           | Institute                                                                                | domainError                                                 |
| `routes/structure/institutes.js`         |                                                                                                                            | Building, Equipment, Institute, Room                                                     | domainError, institutionTimeBoot, logger                    |
| `routes/structure/moduleSettings.js`     | moduleFlags                                                                                                                | Institute                                                                                | domainError                                                 |
| `routes/structure/roomQr.js`             | roomQrCard, zipStore                                                                                                       | Building, Institute, Room                                                                | domainError                                                 |
| `routes/structure/rooms.js`              | removal                                                                                                                    | Booking, Building, Equipment, Institute, Room                                            | checkInPolicy, domainError, sanitize                        |
| `routes/structure/roomsAdmin.js`         | removal, storage                                                                                                           | Room                                                                                     | domainError                                                 |
| `routes/users.js`                        | adminLockout, auth/sendSetupLink, integrations/isidata/csvImporter, removal, teacherContractService, users/csvImport       | ContractType, Course, User                                                               | domainError, logger, pagination, sanitize                   |
| `routes/usersOverview.js`                | adminLockout                                                                                                               | OAuthSettings, User                                                                      | domainError, group-role-map                                 |
| `routes/waitlist.js`                     | bookingLifecycle, bookingValidator, waitlistService                                                                        | BookingWaitlist, Building, Room                                                          | access                                                      |
