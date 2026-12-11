// Elenco estratto dal backend 1.x (vedi catalog.go). Nuovi codici: in ordine alfabetico sia qui sia in allCodes (TestCatalogoBenFormato lo verifica).

package apierror

// Codici d'errore stabili, gli stessi della 1.x. Il frontend li traduce con la
// chiave errors.code.<CODE>: un codice, una volta pubblicato, non cambia più.
const (
	CodeAcademicYearArchived          Code = "ACADEMIC_YEAR_ARCHIVED"
	CodeAcademicYearNotEnded          Code = "ACADEMIC_YEAR_NOT_ENDED"
	CodeAcademicYearNotPublished      Code = "ACADEMIC_YEAR_NOT_PUBLISHED"
	CodeAccountLocked                 Code = "ACCOUNT_LOCKED"
	CodeAccountPending                Code = "ACCOUNT_PENDING"
	CodeAccountRejected               Code = "ACCOUNT_REJECTED"
	CodeActiveSchedule                Code = "ACTIVE_SCHEDULE"
	CodeAdminSelfDeleteForbidden      Code = "ADMIN_SELF_DELETE_FORBIDDEN"
	CodeAlreadyCheckedIn              Code = "ALREADY_CHECKED_IN"
	CodeAlreadyExists                 Code = "ALREADY_EXISTS"
	CodeAmendmentLimitReached         Code = "AMENDMENT_LIMIT_REACHED"
	CodeAmendmentPending              Code = "AMENDMENT_PENDING"
	CodeAutoConfigureFailed           Code = "AUTO_CONFIGURE_FAILED"
	CodeAutoConfigureUnsupported      Code = "AUTO_CONFIGURE_UNSUPPORTED"
	CodeAutoRestartDisabled           Code = "AUTO_RESTART_DISABLED"
	CodeBackupBadManifest             Code = "BACKUP_BAD_MANIFEST"
	CodeBackupInvalidArchive          Code = "BACKUP_INVALID_ARCHIVE"
	CodeBackupInProgress              Code = "BACKUP_IN_PROGRESS"
	CodeBackupUnsafeHardlink          Code = "BACKUP_UNSAFE_HARDLINK"
	CodeBackupUnsafePath              Code = "BACKUP_UNSAFE_PATH"
	CodeBackupUnsafeSQL               Code = "BACKUP_UNSAFE_SQL"
	CodeBackupUnsafeSymlink           Code = "BACKUP_UNSAFE_SYMLINK"
	CodeBookingConflict               Code = "BOOKING_CONFLICT"
	CodeBookingInvalid                Code = "BOOKING_INVALID"
	CodeBookingInvalidState           Code = "BOOKING_INVALID_STATE"
	CodeBookingOverlap                Code = "BOOKING_OVERLAP"
	CodeBotTokenMissing               Code = "BOT_TOKEN_MISSING"
	CodeBreakRequired                 Code = "BREAK_REQUIRED"
	CodeCalendarImpactConfirmation    Code = "CALENDAR_IMPACT_CONFIRMATION"
	CodeCannotDeleteSelf              Code = "CANNOT_DELETE_SELF"
	CodeCannotSelfDeactivate          Code = "CANNOT_SELF_DEACTIVATE"
	CodeCannotSelfReject              Code = "CANNOT_SELF_REJECT"
	CodeCannotSelfRoleChange          Code = "CANNOT_SELF_ROLE_CHANGE"
	CodeChannelDisabled               Code = "CHANNEL_DISABLED"
	CodeChannelInvalid                Code = "CHANNEL_INVALID"
	CodeCheckedIn                     Code = "CHECKED_IN"
	CodeCheckinInvalidQRToken         Code = "CHECKIN_INVALID_QR_TOKEN"
	CodeCheckinInvalidStatus          Code = "CHECKIN_INVALID_STATUS"
	CodeCheckinNetworkRestricted      Code = "CHECKIN_NETWORK_RESTRICTED"
	CodeCheckinNotRequired            Code = "CHECKIN_NOT_REQUIRED"
	CodeCheckinQRRequired             Code = "CHECKIN_QR_REQUIRED"
	CodeCheckinTooEarly               Code = "CHECKIN_TOO_EARLY"
	CodeCheckinTooLate                Code = "CHECKIN_TOO_LATE"
	CodeCheckViolation                Code = "CHECK_VIOLATION"
	CodeCodeDuplicate                 Code = "CODE_DUPLICATE"
	CodeCodeInvalid                   Code = "CODE_INVALID"
	CodeConcertInvalidLang            Code = "CONCERT_INVALID_LANG"
	CodeConcertInvalidType            Code = "CONCERT_INVALID_TYPE"
	CodeConcertNotFound               Code = "CONCERT_NOT_FOUND"
	CodeConcertTitleRequired          Code = "CONCERT_TITLE_REQUIRED"
	CodeConfirmationRequired          Code = "CONFIRMATION_REQUIRED"
	CodeContractHoursRequired         Code = "CONTRACT_HOURS_REQUIRED"
	CodeCourseInvalid                 Code = "COURSE_INVALID"
	CodeCourseRequired                Code = "COURSE_REQUIRED"
	CodeCredentialsMissing            Code = "CREDENTIALS_MISSING"
	CodeCriticalWarningsPresent       Code = "CRITICAL_WARNINGS_PRESENT"
	CodeDailyHoursExceeded            Code = "DAILY_HOURS_EXCEEDED"
	CodeDateOutsideCalendar           Code = "DATE_OUTSIDE_CALENDAR"
	CodeDateOutsidePlan               Code = "DATE_OUTSIDE_PLAN"
	CodeDestructiveSyncBlocked        Code = "DESTRUCTIVE_SYNC_BLOCKED"
	CodeDuplicate                     Code = "DUPLICATE"
	CodeEmailAlreadyRegistered        Code = "EMAIL_ALREADY_REGISTERED"
	CodeEmptyFile                     Code = "EMPTY_FILE"
	CodeEmptyList                     Code = "EMPTY_LIST"
	CodeEmptyPattern                  Code = "EMPTY_PATTERN"
	CodeEmptyPlan                     Code = "EMPTY_PLAN"
	CodeExclusionViolation            Code = "EXCLUSION_VIOLATION"
	CodeFavoriteLimitReached          Code = "FAVORITE_LIMIT_REACHED"
	CodeFileExists                    Code = "FILE_EXISTS"
	CodeFileFormatUnsupported         Code = "FILE_FORMAT_UNSUPPORTED"
	CodeFileRequired                  Code = "FILE_REQUIRED"
	CodeFileTooLarge                  Code = "FILE_TOO_LARGE"
	CodeFKConstraint                  Code = "FK_CONSTRAINT"
	CodeFKViolation                   Code = "FK_VIOLATION"
	CodeForbidden                     Code = "FORBIDDEN"
	CodeHashMismatch                  Code = "HASH_MISMATCH"
	CodeHoursAboveLimit               Code = "HOURS_ABOVE_LIMIT"
	CodeHoursBelowThreshold           Code = "HOURS_BELOW_THRESHOLD"
	CodeHoursNotMatchingContract      Code = "HOURS_NOT_MATCHING_CONTRACT"
	CodeImpactConfirmRequired         Code = "IMPACT_CONFIRM_REQUIRED"
	CodeImportAdminSkipped            Code = "IMPORT_ADMIN_SKIPPED"
	CodeImportPlanGenerated           Code = "IMPORT_PLAN_GENERATED"
	CodeImportUserNotTeacher          Code = "IMPORT_USER_NOT_TEACHER"
	CodeIncompleteProfile             Code = "INCOMPLETE_PROFILE"
	CodeInstrumentCodeDuplicate       Code = "INSTRUMENT_CODE_DUPLICATE"
	CodeInstrumentNotAllowedForCourse Code = "INSTRUMENT_NOT_ALLOWED_FOR_COURSE"
	CodeInstrumentNotFound            Code = "INSTRUMENT_NOT_FOUND"
	CodeInstrumentNotLoanable         Code = "INSTRUMENT_NOT_LOANABLE"
	CodeInternal                      Code = "INTERNAL"
	CodeInvalidAudienceTarget         Code = "INVALID_AUDIENCE_TARGET"
	CodeInvalidCIDR                   Code = "INVALID_CIDR"
	CodeInvalidCode                   Code = "INVALID_CODE"
	CodeInvalidConsentType            Code = "INVALID_CONSENT_TYPE"
	CodeInvalidContractType           Code = "INVALID_CONTRACT_TYPE"
	CodeInvalidCredentials            Code = "INVALID_CREDENTIALS"
	CodeInvalidDate                   Code = "INVALID_DATE"
	CodeInvalidEmail                  Code = "INVALID_EMAIL"
	CodeInvalidEnum                   Code = "INVALID_ENUM"
	CodeInvalidField                  Code = "INVALID_FIELD"
	CodeInvalidFilename               Code = "INVALID_FILENAME"
	CodeInvalidGranted                Code = "INVALID_GRANTED"
	CodeInvalidHours                  Code = "INVALID_HOURS"
	CodeInvalidID                     Code = "INVALID_ID"
	CodeInvalidList                   Code = "INVALID_LIST"
	CodeInvalidPolicyVersion          Code = "INVALID_POLICY_VERSION"
	CodeInvalidSettings               Code = "INVALID_SETTINGS"
	CodeInvalidState                  Code = "INVALID_STATE"
	CodeInvalidStateForOverwrite      Code = "INVALID_STATE_FOR_OVERWRITE"
	CodeInvalidToken                  Code = "INVALID_TOKEN"
	CodeInvalidTTL                    Code = "INVALID_TTL"
	CodeInvalidType                   Code = "INVALID_TYPE"
	CodeInvalidYear                   Code = "INVALID_YEAR"
	CodeInUse                         Code = "IN_USE"
	CodeIsSystem                      Code = "IS_SYSTEM"
	CodeLabelRequired                 Code = "LABEL_REQUIRED"
	CodeLabelTooLong                  Code = "LABEL_TOO_LONG"
	CodeLastActiveType                Code = "LAST_ACTIVE_TYPE"
	CodeLastAdminLockout              Code = "LAST_ADMIN_LOCKOUT"
	CodeLoanAlreadyReturned           Code = "LOAN_ALREADY_RETURNED"
	CodeLoanConflict                  Code = "LOAN_CONFLICT"
	CodeLoanInvalidDate               Code = "LOAN_INVALID_DATE"
	CodeLoanInvalidState              Code = "LOAN_INVALID_STATE"
	CodeLoanQuotaExceededFamily       Code = "LOAN_QUOTA_EXCEEDED_FAMILY"
	CodeLoanQuotaExceededGlobal       Code = "LOAN_QUOTA_EXCEEDED_GLOBAL"
	CodeLoanQuotaExceededInstrument   Code = "LOAN_QUOTA_EXCEEDED_INSTRUMENT"
	CodeMassCreation                  Code = "MASS_CREATION"
	CodeMassDeactivation              Code = "MASS_DEACTIVATION"
	CodeMatricolaAlreadyUsed          Code = "MATRICOLA_ALREADY_USED"
	CodeMatricolaRequired             Code = "MATRICOLA_REQUIRED"
	CodeMethodNotAllowed              Code = "METHOD_NOT_ALLOWED"
	CodeMinIntervalViolated           Code = "MIN_INTERVAL_VIOLATED"
	CodeModuleDisabled                Code = "MODULE_DISABLED"
	CodeModuleNotEntitled             Code = "MODULE_NOT_ENTITLED"
	CodeMonteOreMissingRoom           Code = "MONTE_ORE_MISSING_ROOM"
	CodeMonteOreNotApproved           Code = "MONTE_ORE_NOT_APPROVED"
	CodeNotBlockKind                  Code = "NOT_BLOCK_KIND"
	CodeNotFound                      Code = "NOT_FOUND"
	CodeNotImplemented                Code = "NOT_IMPLEMENTED"
	CodeNoFile                        Code = "NO_FILE"
	CodeNoInstitute                   Code = "NO_INSTITUTE"
	CodeNoUpdates                     Code = "NO_UPDATES"
	CodeOAuthDomainNotAllowed         Code = "OAUTH_DOMAIN_NOT_ALLOWED"
	CodeOAuthEmailUntrusted           Code = "OAUTH_EMAIL_UNTRUSTED"
	CodeOAuthOnly                     Code = "OAUTH_ONLY"
	CodeOriginForbidden               Code = "ORIGIN_FORBIDDEN"
	CodeOutsideSubmissionWindow       Code = "OUTSIDE_SUBMISSION_WINDOW"
	CodeOutOfRange                    Code = "OUT_OF_RANGE"
	CodeOverrideOutOfRange            Code = "OVERRIDE_OUT_OF_RANGE"
	CodeOverrideReasonRequired        Code = "OVERRIDE_REASON_REQUIRED"
	CodeParseFailed                   Code = "PARSE_FAILED"
	CodePasswordNotSet                Code = "PASSWORD_NOT_SET"
	CodePasswordPolicy                Code = "PASSWORD_POLICY"
	CodePastBooking                   Code = "PAST_BOOKING"
	CodePastSlot                      Code = "PAST_SLOT"
	CodePurposeInvalid                Code = "PURPOSE_INVALID"
	CodeQuotaExceededBuilding         Code = "QUOTA_EXCEEDED_BUILDING"
	CodeQuotaExceededEquipmentType    Code = "QUOTA_EXCEEDED_EQUIPMENT_TYPE"
	CodeQuotaExceededGlobal           Code = "QUOTA_EXCEEDED_GLOBAL"
	CodeQuotaExceededRoom             Code = "QUOTA_EXCEEDED_ROOM"
	CodeQuotaExceededRoomType         Code = "QUOTA_EXCEEDED_ROOM_TYPE"
	CodeRateLimited                   Code = "RATE_LIMITED"
	CodeRecurrenceAllConflict         Code = "RECURRENCE_ALL_CONFLICT"
	CodeRecurrenceConflicts           Code = "RECURRENCE_CONFLICTS"
	CodeRecurrenceDateInvalid         Code = "RECURRENCE_DATE_INVALID"
	CodeRecurrenceDateRangeInvalid    Code = "RECURRENCE_DATE_RANGE_INVALID"
	CodeRecurrenceDateRangeTooLong    Code = "RECURRENCE_DATE_RANGE_TOO_LONG"
	CodeRecurrenceEmpty               Code = "RECURRENCE_EMPTY"
	CodeRecurrenceExcludeInvalid      Code = "RECURRENCE_EXCLUDE_INVALID"
	CodeRecurrenceFrequencyInvalid    Code = "RECURRENCE_FREQUENCY_INVALID"
	CodeRecurrenceIntervalInvalid     Code = "RECURRENCE_INTERVAL_INVALID"
	CodeRecurrenceTemplateTimeInvalid Code = "RECURRENCE_TEMPLATE_TIME_INVALID"
	CodeRecurrenceWeekdayInvalid      Code = "RECURRENCE_WEEKDAY_INVALID"
	CodeRecurringNotAllowed           Code = "RECURRING_NOT_ALLOWED"
	CodeRequestKeyReused              Code = "REQUEST_KEY_REUSED"
	CodeResetTokenInvalid             Code = "RESET_TOKEN_INVALID"
	CodeRestoreInProgress             Code = "RESTORE_IN_PROGRESS"
	CodeRestoreOfflineRequired        Code = "RESTORE_OFFLINE_REQUIRED"
	CodeRevalidationRequired          Code = "REVALIDATION_REQUIRED"
	CodeRoomNotFound                  Code = "ROOM_NOT_FOUND"
	CodeSendFailed                    Code = "SEND_FAILED"
	CodeSentrySmokeTest               Code = "SENTRY_SMOKE_TEST"
	CodeSettingsIncomplete            Code = "SETTINGS_INCOMPLETE"
	CodeSettingsNotFound              Code = "SETTINGS_NOT_FOUND"
	CodeSlotLocked                    Code = "SLOT_LOCKED"
	CodeSourceNotActive               Code = "SOURCE_NOT_ACTIVE"
	CodeStaleAmendment                Code = "STALE_AMENDMENT"
	CodeStaleGrid                     Code = "STALE_GRID"
	CodeTargetAlreadyActive           Code = "TARGET_ALREADY_ACTIVE"
	CodeTargetLocked                  Code = "TARGET_LOCKED"
	CodeTargetNotFound                Code = "TARGET_NOT_FOUND"
	CodeTeacherNotFound               Code = "TEACHER_NOT_FOUND"
	CodeTelegramTokenInvalid          Code = "TELEGRAM_TOKEN_INVALID"
	CodeTemplateMissing               Code = "TEMPLATE_MISSING"
	CodeTemplateNameDuplicate         Code = "TEMPLATE_NAME_DUPLICATE"
	CodeTokenExpired                  Code = "TOKEN_EXPIRED"
	CodeTokenForeign                  Code = "TOKEN_FOREIGN"
	CodeTokenInvalid                  Code = "TOKEN_INVALID"
	CodeTokenRevoked                  Code = "TOKEN_REVOKED"
	CodeTooMany                       Code = "TOO_MANY"
	CodeTooMuchContention             Code = "TOO_MUCH_CONTENTION"
	CodeTwoFABadTempToken             Code = "TWO_FA_BAD_TEMP_TOKEN"
	CodeTwoFAExpired                  Code = "TWO_FA_EXPIRED"
	CodeTwoFAInvalidCode              Code = "TWO_FA_INVALID_CODE"
	CodeTwoFAInvalidState             Code = "TWO_FA_INVALID_STATE"
	CodeTwoFANotEnabled               Code = "TWO_FA_NOT_ENABLED"
	CodeTwoFANotSetup                 Code = "TWO_FA_NOT_SETUP"
	CodeTwoFARequiredForAdmin         Code = "TWO_FA_REQUIRED_FOR_ADMIN"
	CodeTwoFASendFailed               Code = "TWO_FA_SEND_FAILED"
	CodeTwoFATooManyAttempts          Code = "TWO_FA_TOO_MANY_ATTEMPTS"
	CodeTypeNotFound                  Code = "TYPE_NOT_FOUND"
	CodeUniqueConstraint              Code = "UNIQUE_CONSTRAINT"
	CodeUniqueViolation               Code = "UNIQUE_VIOLATION"
	CodeUnknownCourseCode             Code = "UNKNOWN_COURSE_CODE"
	CodeUploadFailed                  Code = "UPLOAD_FAILED"
	CodeUserHasPassword               Code = "USER_HAS_PASSWORD"
	CodeUserInvalid                   Code = "USER_INVALID"
	CodeUserLogicalConflict           Code = "USER_LOGICAL_CONFLICT"
	CodeUserNotAvailable              Code = "USER_NOT_AVAILABLE"
	CodeUserNotFound                  Code = "USER_NOT_FOUND"
	CodeValidation                    Code = "VALIDATION"
	CodeValidationFailed              Code = "VALIDATION_FAILED"
	CodeWaitlistAlreadyClaimed        Code = "WAITLIST_ALREADY_CLAIMED"
	CodeWaitlistCancelled             Code = "WAITLIST_CANCELLED"
	CodeWaitlistExpired               Code = "WAITLIST_EXPIRED"
	CodeWaitlistInvalidState          Code = "WAITLIST_INVALID_STATE"
	CodeWaitlistNotNeeded             Code = "WAITLIST_NOT_NEEDED"
	CodeWaitlistNotYourTurn           Code = "WAITLIST_NOT_YOUR_TURN"
	CodeWaitlistPast                  Code = "WAITLIST_PAST"
	CodeWebhookInfoUnsupported        Code = "WEBHOOK_INFO_UNSUPPORTED"
	CodeWorkingDaysOutOfRange         Code = "WORKING_DAYS_OUT_OF_RANGE"
	CodeWrongPassword                 Code = "WRONG_PASSWORD"
	CodeWrongRole                     Code = "WRONG_ROLE"
	CodeYearNotConfigured             Code = "YEAR_NOT_CONFIGURED"
)

// allCodes elenca ogni codice del catalogo, in ordine alfabetico.
var allCodes = []Code{
	CodeAcademicYearArchived,
	CodeAcademicYearNotEnded,
	CodeAcademicYearNotPublished,
	CodeAccountLocked,
	CodeAccountPending,
	CodeAccountRejected,
	CodeActiveSchedule,
	CodeAdminSelfDeleteForbidden,
	CodeAlreadyCheckedIn,
	CodeAlreadyExists,
	CodeAmendmentLimitReached,
	CodeAmendmentPending,
	CodeAutoConfigureFailed,
	CodeAutoConfigureUnsupported,
	CodeAutoRestartDisabled,
	CodeBackupBadManifest,
	CodeBackupInvalidArchive,
	CodeBackupInProgress,
	CodeBackupUnsafeHardlink,
	CodeBackupUnsafePath,
	CodeBackupUnsafeSQL,
	CodeBackupUnsafeSymlink,
	CodeBookingConflict,
	CodeBookingInvalid,
	CodeBookingInvalidState,
	CodeBookingOverlap,
	CodeBotTokenMissing,
	CodeBreakRequired,
	CodeCalendarImpactConfirmation,
	CodeCannotDeleteSelf,
	CodeCannotSelfDeactivate,
	CodeCannotSelfReject,
	CodeCannotSelfRoleChange,
	CodeChannelDisabled,
	CodeChannelInvalid,
	CodeCheckedIn,
	CodeCheckinInvalidQRToken,
	CodeCheckinInvalidStatus,
	CodeCheckinNetworkRestricted,
	CodeCheckinNotRequired,
	CodeCheckinQRRequired,
	CodeCheckinTooEarly,
	CodeCheckinTooLate,
	CodeCheckViolation,
	CodeCodeDuplicate,
	CodeCodeInvalid,
	CodeConcertInvalidLang,
	CodeConcertInvalidType,
	CodeConcertNotFound,
	CodeConcertTitleRequired,
	CodeConfirmationRequired,
	CodeContractHoursRequired,
	CodeCourseInvalid,
	CodeCourseRequired,
	CodeCredentialsMissing,
	CodeCriticalWarningsPresent,
	CodeDailyHoursExceeded,
	CodeDateOutsideCalendar,
	CodeDateOutsidePlan,
	CodeDestructiveSyncBlocked,
	CodeDuplicate,
	CodeEmailAlreadyRegistered,
	CodeEmptyFile,
	CodeEmptyList,
	CodeEmptyPattern,
	CodeEmptyPlan,
	CodeExclusionViolation,
	CodeFavoriteLimitReached,
	CodeFileExists,
	CodeFileFormatUnsupported,
	CodeFileRequired,
	CodeFileTooLarge,
	CodeFKConstraint,
	CodeFKViolation,
	CodeForbidden,
	CodeHashMismatch,
	CodeHoursAboveLimit,
	CodeHoursBelowThreshold,
	CodeHoursNotMatchingContract,
	CodeImpactConfirmRequired,
	CodeImportAdminSkipped,
	CodeImportPlanGenerated,
	CodeImportUserNotTeacher,
	CodeIncompleteProfile,
	CodeInstrumentCodeDuplicate,
	CodeInstrumentNotAllowedForCourse,
	CodeInstrumentNotFound,
	CodeInstrumentNotLoanable,
	CodeInternal,
	CodeInvalidAudienceTarget,
	CodeInvalidCIDR,
	CodeInvalidCode,
	CodeInvalidConsentType,
	CodeInvalidContractType,
	CodeInvalidCredentials,
	CodeInvalidDate,
	CodeInvalidEmail,
	CodeInvalidEnum,
	CodeInvalidField,
	CodeInvalidFilename,
	CodeInvalidGranted,
	CodeInvalidHours,
	CodeInvalidID,
	CodeInvalidList,
	CodeInvalidPolicyVersion,
	CodeInvalidSettings,
	CodeInvalidState,
	CodeInvalidStateForOverwrite,
	CodeInvalidToken,
	CodeInvalidTTL,
	CodeInvalidType,
	CodeInvalidYear,
	CodeInUse,
	CodeIsSystem,
	CodeLabelRequired,
	CodeLabelTooLong,
	CodeLastActiveType,
	CodeLastAdminLockout,
	CodeLoanAlreadyReturned,
	CodeLoanConflict,
	CodeLoanInvalidDate,
	CodeLoanInvalidState,
	CodeLoanQuotaExceededFamily,
	CodeLoanQuotaExceededGlobal,
	CodeLoanQuotaExceededInstrument,
	CodeMassCreation,
	CodeMassDeactivation,
	CodeMatricolaAlreadyUsed,
	CodeMatricolaRequired,
	CodeMethodNotAllowed,
	CodeMinIntervalViolated,
	CodeModuleDisabled,
	CodeModuleNotEntitled,
	CodeMonteOreMissingRoom,
	CodeMonteOreNotApproved,
	CodeNotBlockKind,
	CodeNotFound,
	CodeNotImplemented,
	CodeNoFile,
	CodeNoInstitute,
	CodeNoUpdates,
	CodeOAuthDomainNotAllowed,
	CodeOAuthEmailUntrusted,
	CodeOAuthOnly,
	CodeOriginForbidden,
	CodeOutsideSubmissionWindow,
	CodeOutOfRange,
	CodeOverrideOutOfRange,
	CodeOverrideReasonRequired,
	CodeParseFailed,
	CodePasswordNotSet,
	CodePasswordPolicy,
	CodePastBooking,
	CodePastSlot,
	CodePurposeInvalid,
	CodeQuotaExceededBuilding,
	CodeQuotaExceededEquipmentType,
	CodeQuotaExceededGlobal,
	CodeQuotaExceededRoom,
	CodeQuotaExceededRoomType,
	CodeRateLimited,
	CodeRecurrenceAllConflict,
	CodeRecurrenceConflicts,
	CodeRecurrenceDateInvalid,
	CodeRecurrenceDateRangeInvalid,
	CodeRecurrenceDateRangeTooLong,
	CodeRecurrenceEmpty,
	CodeRecurrenceExcludeInvalid,
	CodeRecurrenceFrequencyInvalid,
	CodeRecurrenceIntervalInvalid,
	CodeRecurrenceTemplateTimeInvalid,
	CodeRecurrenceWeekdayInvalid,
	CodeRecurringNotAllowed,
	CodeRequestKeyReused,
	CodeResetTokenInvalid,
	CodeRestoreInProgress,
	CodeRestoreOfflineRequired,
	CodeRevalidationRequired,
	CodeRoomNotFound,
	CodeSendFailed,
	CodeSentrySmokeTest,
	CodeSettingsIncomplete,
	CodeSettingsNotFound,
	CodeSlotLocked,
	CodeSourceNotActive,
	CodeStaleAmendment,
	CodeStaleGrid,
	CodeTargetAlreadyActive,
	CodeTargetLocked,
	CodeTargetNotFound,
	CodeTeacherNotFound,
	CodeTelegramTokenInvalid,
	CodeTemplateMissing,
	CodeTemplateNameDuplicate,
	CodeTokenExpired,
	CodeTokenForeign,
	CodeTokenInvalid,
	CodeTokenRevoked,
	CodeTooMany,
	CodeTooMuchContention,
	CodeTwoFABadTempToken,
	CodeTwoFAExpired,
	CodeTwoFAInvalidCode,
	CodeTwoFAInvalidState,
	CodeTwoFANotEnabled,
	CodeTwoFANotSetup,
	CodeTwoFARequiredForAdmin,
	CodeTwoFASendFailed,
	CodeTwoFATooManyAttempts,
	CodeTypeNotFound,
	CodeUniqueConstraint,
	CodeUniqueViolation,
	CodeUnknownCourseCode,
	CodeUploadFailed,
	CodeUserHasPassword,
	CodeUserInvalid,
	CodeUserLogicalConflict,
	CodeUserNotAvailable,
	CodeUserNotFound,
	CodeValidation,
	CodeValidationFailed,
	CodeWaitlistAlreadyClaimed,
	CodeWaitlistCancelled,
	CodeWaitlistExpired,
	CodeWaitlistInvalidState,
	CodeWaitlistNotNeeded,
	CodeWaitlistNotYourTurn,
	CodeWaitlistPast,
	CodeWebhookInfoUnsupported,
	CodeWorkingDaysOutOfRange,
	CodeWrongPassword,
	CodeWrongRole,
	CodeYearNotConfigured,
}
