import { expect, test } from '@playwright/test';
import { bearer, expectError, expectKeys, json, login } from './_client';

/**
 * Contratto Monte Ore. Il server calcola `workflow` (ready, blockers,
 * actions.teacher / actions.admin) e il frontend abilita i pulsanti da lì:
 * il backend Go deve produrre la stessa struttura e gli stessi codici.
 */

const TEACHER_ACTIONS = [
  'editPattern',
  'selectDates',
  'submit',
  'requestAmendment',
  'viewAmendments',
] as const;
const ADMIN_ACTIONS = [
  'approve',
  'reject',
  'revertToDraft',
  'unlock',
  'editSchedules',
  'reviewAmendments',
  'revalidate',
] as const;

type Workflow = {
  status: string;
  ready: boolean;
  blockers: { code: string; message: string }[];
  actions: { teacher: Record<string, boolean>; admin: Record<string, boolean> };
};

test.describe('GET /api/monte-ore/me', () => {
  test('docente → proposta dell’anno corrente con workflow calcolato dal server', async ({
    request,
  }) => {
    const res = await request.get('/api/monte-ore/me', {
      headers: bearer(await login(request, 'docente')),
    });
    expect(res.status()).toBe(200);
    const { proposal } = await json<{
      proposal: Record<string, unknown> & { workflow: Workflow };
    }>(res);
    expectKeys(
      proposal,
      [
        'id',
        'userId',
        'academicYear',
        'validFrom',
        'validTo',
        'status',
        'revision',
        'totalHoursPlanned',
        'schedules',
        'workflow',
      ],
      'proposal',
    );
    expect(proposal.academicYear).toMatch(/^\d{4}\/\d{4}$/);
    expect(proposal.validFrom).toMatch(/^\d{4}-\d{2}-\d{2}$/);

    const wf = proposal.workflow;
    expectKeys(wf, ['status', 'ready', 'blockers', 'actions'], 'workflow');
    expect(typeof wf.ready).toBe('boolean');
    expectKeys(wf.actions.teacher, TEACHER_ACTIONS, 'actions.teacher');
    expectKeys(wf.actions.admin, ADMIN_ACTIONS, 'actions.admin');
    for (const b of wf.blockers) expectKeys(b, ['code', 'message'], 'blocker');
  });

  test('proposta senza pattern: blocker EMPTY_PATTERN e invio rifiutato con lo stesso codice', async ({
    request,
  }) => {
    const token = await login(request, 'docente');
    const me = await json<{ proposal: { status: string; workflow: Workflow } }>(
      await request.get('/api/monte-ore/me', { headers: bearer(token) }),
    );
    test.skip(me.proposal.status !== 'draft', 'serve una bozza vuota (seed E2E pulito)');
    expect(me.proposal.workflow.ready).toBe(false);
    expect(me.proposal.workflow.actions.teacher.submit).toBe(false);
    expect(me.proposal.workflow.blockers.map((b) => b.code)).toContain('EMPTY_PATTERN');

    const submit = await request.post('/api/monte-ore/me/submit', {
      headers: bearer(token),
      data: {},
    });
    await expectError(submit, 400, 'EMPTY_PATTERN');
  });

  // Corretto su main il 2026-12-10 (0bb4d52): le rotte /me* sono per docenti e
  // admin; prima la GET creava una proposta anche per gli studenti.
  test('studente → 403', async ({ request }) => {
    const res = await request.get('/api/monte-ore/me', {
      headers: bearer(await login(request, 'studente')),
    });
    await expectError(res, 403);
  });
});

test.describe('area coordinatore', () => {
  test('GET /api/admin/monte-ore → { proposals } per l’admin, 403 per il docente', async ({
    request,
  }) => {
    const admin = await request.get('/api/admin/monte-ore', {
      headers: bearer(await login(request, 'admin')),
    });
    expect(admin.status()).toBe(200);
    const body = await json<{ proposals: unknown[] }>(admin);
    expect(Array.isArray(body.proposals)).toBe(true);

    await expectError(
      await request.get('/api/admin/monte-ore', {
        headers: bearer(await login(request, 'docente')),
      }),
      403,
    );
  });
});
