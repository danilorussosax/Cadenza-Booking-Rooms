'use strict';

// Lato 1.x del confronto (TestIntegrazioneConfronto1x*): esegue i servizi
// Monte Ore veri della 1.x sul database tenant creato dal test Go e stampa
// i risultati in JSON.
//
//   node confronto1x.js <radice del repo> <file dei risultati>   < passi.json
//
// I risultati vanno in un file perché il logger della 1.x scrive su stdout.
//
// L'ambiente (DB_*, INSTITUTION_TZ, TZ) lo imposta il test. Non avvia server
// né scheduler: carica modelli e servizi. Dove la logica sta nella rotta
// (GET /me, PUT /me, pattern, toggle, invio, approvazione di una variazione
// con roomId) il passo ricopia la rotta riga per riga.
//
// Ingresso: { steps: [{ now, op, ...argomenti }] }. Uscita: un esito per
// passo, { ok: valore } oppure { error: { status, code, message, params,
// violations, details } }.

const path = require('path');

const root = process.argv[2];
const req = (p) => require(path.join(root, 'backend', p));

async function main() {
  const input = JSON.parse(require('fs').readFileSync(0, 'utf8'));
  const institutionTime = req('lib/institutionTime');
  // Come nel server: emailService imposta la locale italiana di dayjs.
  req('services/emailService');
  const models = req('models');
  const {
    sequelize,
    MonteOreProposal,
    MonteOreSchedule,
    MonteOreSettings,
    MonteOreSlot,
    MonteOreAmendment,
    Room,
    Building,
    User,
    Booking,
  } = models;
  const workflow = req('services/monteOreWorkflowService');
  const calendar = req('services/monteOreCalendarService');
  const config = req('services/academicYearConfig');
  const yearCtx = req('services/academicYearContext');
  const slotService = req('services/monteOreSlotService');
  const { resolveAnnualThreshold } = req('services/monteOreThresholdService');
  const { validateDailyConstraints } = req('services/monteOreDailyValidator');
  const generator = req('services/monteOreBookingGenerator');
  const shared = req('routes/monteOre/shared');
  const { mapSequelizeError } = req('lib/dbErrors');
  const dayjs = require(path.join(root, 'backend', 'node_modules', 'dayjs'));

  const json = (v) => (v === undefined ? null : JSON.parse(JSON.stringify(v)));
  const errOut = (err) => {
    if (err && err.status && err.code) {
      return {
        status: err.status,
        code: err.code,
        message: err.message,
        params: err.params ?? null,
        violations: err.violations ?? null,
        details: err.details ?? null,
      };
    }
    const mapped = mapSequelizeError(err);
    if (mapped) {
      return {
        status: mapped.status,
        code: mapped.code,
        message: mapped.message,
        params: null,
        violations: null,
        details: mapped.details ?? null,
      };
    }
    return {
      status: (err && err.status) || 500,
      code: (err && err.code) || null,
      message: String(err && err.message),
      params: null,
      violations: null,
      details: null,
      internal: !(err && err.status),
    };
  };

  const pure = {
    currentAcademicYear: (at) => calendar.currentAcademicYear(new Date(at)),
    nextAcademicYear: (at) => calendar.nextAcademicYear(new Date(at)),
    academicYearPhase: (y, r) => calendar.academicYearPhase(y, r),
    computeWeeks: (s, susp) => calendar.computeWeeks(s, susp),
    isSubmissionWindowOpen: (s, at) => calendar.isSubmissionWindowOpen(s, new Date(at)),
    resolveTarget: (at, next, active) =>
      calendar.resolveTargetAcademicYearForTeacher(new Date(at), next, active),
    computeEaster: (y) => calendar.computeEaster(y),
    defaultSettingsFor: (y) => config.defaultSettingsFor(y),
    validateSettings: (s) => (config.validateSettings(s), true),
    buildContext: (y, s, u, at) => {
      const c = yearCtx.buildContext(y, s, u, new Date(at));
      return {
        academicYear: c.academicYear,
        status: c.status,
        legacy: c.legacy,
        canSubmit: c.canSubmit,
        reason: c.reason,
        viaIndividualGrant: c.viaIndividualGrant,
      };
    },
    validateDaily: (items, s) => validateDailyConstraints(items, s),
    checkHours: (total, rule) => (workflow.checkHours(total, rule), true),
    atLocal: (date, hhmm) =>
      generator.slotInstants({ date, startTime: hhmm, endTime: hhmm }).startTime,
    // applyOperations + validatePlan su un piano costruito a mano (snapshot
    // del contratto presente: nessuna lettura dal database).
    applyAndValidate: async (plan, ops, requireRooms) => {
      const slots = workflow.expandRooms(plan, plan.slots);
      const { slots: out, changed } = workflow.applyOperations(plan, slots, ops);
      const v = await workflow.validatePlan(plan, out, { requireRooms });
      return {
        slots: out,
        changed: [...changed].sort((a, b) => a - b),
        totalMinutes: v.totalMinutes,
      };
    },
  };

  const loadUser = (id) => User.findByPk(id);
  const scheduleInclude = [
    { model: Room, as: 'room', include: [{ model: Building, as: 'building' }] },
  ];

  const ops = {
    pure: (s) => pure[s.fn](...s.args),
    teacherYear: (s) =>
      yearCtx.resolveTeacherYear({ body: { academicYear: s.explicit || undefined } }),
    threshold: async (s) => {
      // GET /me/threshold
      const resolved = await resolveAnnualThreshold(s.userId, s.year);
      const settings = await MonteOreSettings.findOne({
        where: { academicYear: s.year },
        attributes: ['maxHoursPerDay', 'dailyBreakAfterHours', 'dailyBreakMinutes'],
      });
      return {
        academicYear: s.year,
        ...resolved,
        dailyConstraints: {
          maxHoursPerDay: settings?.maxHoursPerDay ?? null,
          dailyBreakAfterHours: settings?.dailyBreakAfterHours ?? null,
          dailyBreakMinutes: settings?.dailyBreakMinutes ?? null,
        },
      };
    },
    me: async (s) => {
      // GET /me (routes/monteOre/teacherProposals.js)
      const year = s.year;
      const settings = await MonteOreSettings.findOne({ where: { academicYear: year } });
      if (settings && settings.status !== 'published')
        workflow.fail(
          'Anno non pubblicato per la compilazione',
          'ACADEMIC_YEAR_NOT_PUBLISHED',
          409,
        );
      const range = settings
        ? { validFrom: settings.lessonsStartDate, validTo: settings.lessonsEndDate }
        : shared.defaultRangeForYear(year);
      const existing = await MonteOreProposal.findOne({
        where: { userId: s.userId, academicYear: year },
      });
      const proposal =
        existing ||
        (
          await MonteOreProposal.findCreateFind({
            where: { userId: s.userId, academicYear: year },
            defaults: {
              userId: s.userId,
              academicYear: year,
              validFrom: range.validFrom,
              validTo: range.validTo,
              status: 'draft',
            },
          })
        )[0];
      const full = await MonteOreProposal.findByPk(proposal.id, {
        include: [{ model: MonteOreSchedule, as: 'schedules', include: scheduleInclude }],
        order: [
          [{ model: MonteOreSchedule, as: 'schedules' }, 'dayOfWeek', 'ASC'],
          [{ model: MonteOreSchedule, as: 'schedules' }, 'startTime', 'ASC'],
        ],
      });
      const plan = await workflow.loadPlan(full.id);
      const user = await loadUser(s.userId);
      const windowOpen = (await yearCtx.getAcademicYearContext(year, user)).canSubmit;
      return {
        proposal: {
          ...shared.serializeProposal(full),
          workflow: await workflow.describePlan(plan, { windowOpen }),
        },
      };
    },
    putMe: async (s) => {
      const proposal = await workflow.transact(async (transaction) => {
        const proposal = await shared.findOwnProposalEditable(s.userId, s.year, transaction);
        const body = s.body;
        const updates = {};
        if (body.notes !== undefined) updates.notes = body.notes;
        if (body.validFrom) updates.validFrom = body.validFrom;
        if (body.validTo) updates.validTo = body.validTo;
        const from = updates.validFrom || proposal.validFrom;
        const to = updates.validTo || proposal.validTo;
        if (from > to || !dayjs(from).isValid() || !dayjs(to).isValid())
          workflow.fail('Periodo non valido');
        await proposal.update(updates, { transaction });
        await workflow.reopenIfRejected(proposal, transaction);
        return proposal;
      });
      return { proposal: proposal.toJSON() };
    },
    createSchedule: async (s) => {
      const schedule = await workflow.transact(async (transaction) => {
        const proposal = await shared.findOwnProposalEditable(s.userId, s.year, transaction);
        const data = shared.sanitizeSchedule(s.body);
        if (!data.bookingType) data.bookingType = 'lezione';
        if (data.dayOfWeek === undefined || !data.startTime || !data.endTime)
          workflow.fail('dayOfWeek, startTime, endTime sono obbligatori');
        const schedule = await MonteOreSchedule.create(
          { proposalId: proposal.id, ...data },
          { transaction },
        );
        await workflow.reopenIfRejected(proposal, transaction);
        return schedule;
      });
      return { schedule: schedule.toJSON() };
    },
    updateSchedule: async (s) => {
      const schedule = await workflow.transact(async (transaction) => {
        const proposal = await shared.findOwnProposalEditable(s.userId, s.year, transaction);
        const schedule = await MonteOreSchedule.findOne({
          where: { id: s.scheduleId, proposalId: proposal.id },
          transaction,
        });
        if (!schedule) workflow.fail('Riga non trovata', 'NOT_FOUND', 404);
        await schedule.update(shared.sanitizeSchedule(s.body), { transaction });
        return schedule;
      });
      return { schedule: schedule.toJSON() };
    },
    deleteSchedule: async (s) => {
      await workflow.transact(async (transaction) => {
        const proposal = await shared.findOwnProposalEditable(s.userId, s.year, transaction);
        const schedule = await MonteOreSchedule.findOne({
          where: { id: s.scheduleId, proposalId: proposal.id },
          transaction,
        });
        if (!schedule) workflow.fail('Riga non trovata', 'NOT_FOUND', 404);
        const active = await MonteOreSlot.count({
          where: { scheduleId: schedule.id, isActive: true },
          transaction,
        });
        if (active && !s.confirmRemoval)
          workflow.fail(
            `La fascia contiene ${active} date selezionate. Deselezionale prima di eliminare la fascia.`,
            'ACTIVE_SCHEDULE',
          );
        await schedule.destroy({ transaction });
        await slotService.recomputeTotals(proposal.id, { transaction });
      });
      return { message: 'Riga eliminata' };
    },
    regenerate: async (s) => {
      const proposal = await shared.findOwnProposalEditable(s.userId, s.year);
      const result = await workflow.transact(async (transaction) => {
        await shared.findOwnProposalEditable(s.userId, proposal.academicYear, transaction);
        return slotService.regenerateSlotsFromPattern(proposal.id, {
          transaction,
          confirmRemoval: s.confirmRemoval === true,
        });
      });
      return { result };
    },
    toggle: (s) =>
      toggleRoute(s).catch((err) => {
        // La rotta rende SLOT_LOCKED e AMENDMENT_LIMIT_REACHED con 400.
        if (err.code === 'SLOT_LOCKED' || err.code === 'AMENDMENT_LIMIT_REACHED')
          err.status = err.status || 400;
        throw err;
      }),
    toggleRaw: async (s) => {
      const { isTeacherEditable, isAmendable } = req('services/monteOrePlanRules');
      const slot = await MonteOreSlot.findByPk(s.slotId);
      if (!slot) throw Object.assign(new Error('Slot non trovato'), { status: 404, code: null });
      const proposal = await MonteOreProposal.findByPk(slot.proposalId);
      if (!proposal || proposal.userId !== s.userId)
        throw Object.assign(new Error('Non autorizzato'), { status: 403, code: null });
      if (proposal.status === 'submitted')
        workflow.fail(
          'La proposta è in attesa di approvazione e non può essere modificata',
          'INVALID_STATE',
        );
      if (isTeacherEditable(proposal.status)) {
        const updated = await workflow.transact(async (transaction) => {
          await shared.findOwnProposalEditable(s.userId, proposal.academicYear, transaction);
          return slotService.toggleSlot(slot.id, { transaction });
        });
        return { slot: updated.toJSON() };
      }
      if (isAmendable(proposal.status)) {
        const amendment = await workflow.requestAmendment(proposal.id, s.userId, {
          operations: [
            { kind: slot.isActive ? 'toggle_off' : 'toggle_on', slotId: slot.id, payload: {} },
          ],
          notes: s.notes,
          requestKey: s.requestKey,
        });
        return { amendment: amendment.toJSON() };
      }
      workflow.fail('Stato non gestito');
    },
    mySlots: async (s) => {
      const proposal = await MonteOreProposal.findOne({
        where: { userId: s.userId, academicYear: s.year },
      });
      if (!proposal) return { slots: [] };
      const slots = await MonteOreSlot.findAll({
        where: { proposalId: proposal.id },
        order: [
          ['date', 'ASC'],
          ['startTime', 'ASC'],
        ],
      });
      return { slots: slots.map((x) => x.toJSON()) };
    },
    calendar: async (s) => {
      const settings = await MonteOreSettings.findOne({ where: { academicYear: s.year } });
      if (!settings)
        workflow.fail(
          'Configurazione monte ore non disponibile per questo AA',
          'SETTINGS_NOT_FOUND',
          404,
        );
      const suspensions = await models.MonteOreSuspension.findAll({
        where: { academicYear: s.year, instituteId: settings.instituteId },
      });
      return { settings: settings.toJSON(), weeks: calendar.computeWeeks(settings, suspensions) };
    },
    submit: async (s) => {
      const user = await loadUser(s.userId);
      const c = await yearCtx.getAcademicYearContext(s.year, user);
      if (!c.canSubmit)
        workflow.fail(
          'Sei fuori dalla finestra di inserimento del monte ore',
          'OUTSIDE_SUBMISSION_WINDOW',
        );
      const proposal = await workflow.submitPlan(s.userId, s.year);
      return { proposal: proposal.toJSON() };
    },
    requestAmendment: async (s) => ({
      amendment: json(
        await workflow.requestAmendment(s.proposalId, s.userId, {
          operations: s.operations,
          notes: s.notes,
          requestKey: s.requestKey,
        }),
      ),
    }),
    describe: async (s) =>
      workflow.describePlan(await workflow.loadPlan(s.id), { windowOpen: s.windowOpen }),
    adminGet: async (s) => {
      const userAttrs = [
        'id',
        'firstName',
        'lastName',
        'email',
        'role',
        'matricola',
        'courseId',
        'contractType',
        'monteOreAnnualHoursOverride',
        'monteOreBypassDayConstraint',
        'monteOreOverrideReason',
      ];
      const proposal = await MonteOreProposal.findByPk(s.id, {
        include: [
          { model: User, as: 'user', attributes: userAttrs },
          { model: MonteOreSchedule, as: 'schedules', include: scheduleInclude },
          { model: MonteOreSlot, as: 'slots' },
          { model: User, as: 'approver', attributes: ['id', 'firstName', 'lastName'] },
        ],
        order: [
          [{ model: MonteOreSchedule, as: 'schedules' }, 'dayOfWeek', 'ASC'],
          [{ model: MonteOreSchedule, as: 'schedules' }, 'startTime', 'ASC'],
        ],
      });
      if (!proposal) workflow.fail('Proposta non trovata', 'NOT_FOUND', 404);
      const plan = await workflow.loadPlan(proposal.id);
      return {
        proposal: {
          ...shared.serializeProposal(proposal),
          workflow: await workflow.describePlan(plan),
        },
      };
    },
    checkArchived: (s) =>
      new Promise((resolve, reject) =>
        shared.rejectArchivedYear({ params: { id: s.id } }, null, (err) =>
          err ? reject(err) : resolve(true),
        ),
      ),
    approve: async (s) => ({
      proposal: json(
        await workflow.approvePlan(s.id, await loadUser(s.actorId), s.assignments || []),
      ),
    }),
    reject: async (s) => ({
      proposal: (await workflow.rejectPlan(s.id, await loadUser(s.actorId), s.reason)).toJSON(),
    }),
    revert: async (s) => ({ proposal: (await workflow.revertToDraft(s.id, s.reason)).toJSON() }),
    unlock: async (s) => {
      const r = await workflow.unlockPlan(s.id);
      return { proposal: r.proposal.toJSON(), cleared: r.cleared };
    },
    preview: async (s) => json(await workflow.preview(s.id, s.assignments || [])),
    revalidate: async (s) => ({
      amendment: json(
        await workflow.decideAmendment(s.id, null, await loadUser(s.actorId), {
          administrative: true,
          operations: s.operations,
          reason: s.reason,
        }),
      ),
    }),
    approveAmendment: async (s) => {
      const body = s.body || {};
      let operations = body.operations;
      if (!operations && body.roomId) {
        const a = await MonteOreAmendment.findOne({ where: { id: s.aid, proposalId: s.id } });
        if (a)
          operations = workflow.amendmentOperations(a).map((op) => ({
            ...op,
            payload: { ...op.payload, roomId: Number(body.roomId) },
          }));
      }
      const amendment = await workflow.decideAmendment(s.id, s.aid, await loadUser(s.actorId), {
        operations,
        reason: body.reason || (body.roomId ? 'Aula assegnata dal revisore' : undefined),
      });
      return { amendment: json(amendment) };
    },
    rejectAmendment: async (s) => ({
      amendment: json(
        await workflow.decideAmendment(s.id, s.aid, await loadUser(s.actorId), {
          reject: true,
          reason: s.reason,
        }),
      ),
    }),
    contractFields: async (s) => {
      const { contractFields } = req('services/teacherContractService');
      return contractFields(s.body || {}, s.userId ? await loadUser(s.userId) : null);
    },
    flagChanged: async (s) => {
      // Modifica del contratto di un utente: campi validati e piani da
      // rivalidare nella stessa transazione.
      const { contractFields, flagChangedPlans } = req('services/teacherContractService');
      return workflow.transact(async (transaction) => {
        const user = await User.findByPk(s.userId, { transaction });
        const fields = await contractFields(s.body || {}, user, transaction);
        await flagChangedPlans(user, fields, transaction);
        await user.update(fields, { transaction });
        return fields;
      });
    },
    dump: async () => {
      const q = async (sql) => await sequelize.query(sql, { type: sequelize.QueryTypes.SELECT });
      return {
        proposals: await q('SELECT * FROM monte_ore_proposals ORDER BY id'),
        schedules: await q('SELECT * FROM monte_ore_schedules ORDER BY id'),
        slots: await q('SELECT * FROM monte_ore_slots ORDER BY id'),
        amendments: await q('SELECT * FROM monte_ore_amendments ORDER BY id'),
        bookings: await q(
          'SELECT id, "userId", "roomId", "startTime", "endTime", purpose, type, notes, status, origin, "cancelReason", "deletedAt" FROM bookings ORDER BY id',
        ),
      };
    },
  };

  const toggleRoute = ops.toggleRaw;
  const out = [];
  try {
    for (const step of input.steps) {
      institutionTime.setClock(new Date(step.now));
      try {
        out.push({ ok: json(await ops[step.op](step)) });
      } catch (err) {
        out.push({ error: errOut(err) });
      }
    }
  } finally {
    await sequelize.close();
  }
  require('fs').writeFileSync(process.argv[3], JSON.stringify(out));
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
