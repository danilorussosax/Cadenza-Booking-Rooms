import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { LoaderCircle, Plus, RefreshCw, Save, Trash2, Users as UsersIcon } from 'lucide-react';
import {
  groupRoleMapApi,
  usersOverviewApi,
  type CadenzaRole,
  type GroupRoleMapRule,
  type TenantGroup,
  type UserOverviewRow,
  type UserOverviewStato,
} from '@/api/groupRoleMap';
import type { UpsertOAuthSettings } from '@/api/oauthSettings';
import { httpErrorMessage } from '@/lib/api';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import type { OAuthSettings } from '@/types';
import { GoogleBadge, MicrosoftBadge } from '../SsoBadges';
import { GoogleGroupsSetup } from './GoogleGroupsSetup';
import { providerConfigured } from './providers';

const ROLES: CadenzaRole[] = ['admin', 'docente', 'studente'];

const ROLE_LABEL: Record<CadenzaRole, string> = {
  admin: 'roles.admin',
  docente: 'roles.docente',
  studente: 'roles.studente',
};

// La priority non decide più nulla (vince il ruolo più alto): la si salva
// coerente con il ruolo perché l'API la richiede ancora.
const ROLE_PRIORITY: Record<CadenzaRole, number> = { admin: 1, docente: 2, studente: 3 };

const STATE: Record<UserOverviewStato, { key: string; variant: 'success' | 'warning' | 'muted' }> =
  {
    allineato: { key: 'admin.sso.state_aligned', variant: 'success' },
    disallineato: { key: 'admin.sso.state_misaligned', variant: 'warning' },
    non_mappato: { key: 'admin.sso.state_unmapped', variant: 'muted' },
  };

const SELECT_CLS =
  'h-9 w-full rounded-md border border-input bg-transparent px-2 text-sm shadow-sm focus:outline-none focus:ring-1 focus:ring-ring';

/** Una regola che inizia con "/" è un'unità organizzativa Google (es. /Docenti). */
const isOrgUnit = (name: string) => name.trim().startsWith('/');

interface Row {
  groupId: string | null;
  groupDisplayName: string;
  role: CadenzaRole;
}

/**
 * Ruolo dai gruppi (Microsoft 365 e Google Workspace): interruttore, una sola
 * tabella gruppo → ruolo e la verifica sugli utenti. Fra più gruppi vince il
 * ruolo più alto. Con Google i gruppi si leggono con un account di servizio.
 */
export function GroupsCard({
  settings,
  saving,
  onSaveSettings,
}: {
  settings: OAuthSettings;
  saving: boolean;
  onSaveSettings: (payload: UpsertOAuthSettings, message?: string) => void;
}) {
  const { t } = useTranslation();
  const enabled = settings.groupGateEnabled;
  const microsoft = settings.microsoftEnabled;
  const google = settings.googleEnabled;
  // L'elenco dei gruppi del tenant esiste solo per Microsoft.
  const credentialsSet = microsoft && providerConfigured(settings, 'microsoft');
  const [rows, setRows] = useState<Row[]>([]);
  const [tenantGroups, setTenantGroups] = useState<TenantGroup[] | null>(null);
  const [loadingRows, setLoadingRows] = useState(true);
  const [savingRows, setSavingRows] = useState(false);
  const [users, setUsers] = useState<UserOverviewRow[] | null>(null);
  const [loadingUsers, setLoadingUsers] = useState(true);

  const loadRows = useCallback(() => {
    setLoadingRows(true);
    groupRoleMapApi
      .get()
      .then((d) => {
        setRows(
          d.rules.map((r) => ({
            groupId: r.groupId,
            groupDisplayName: r.groupDisplayName,
            role: r.role,
          })),
        );
        setTenantGroups(d.tenantGroups);
      })
      .catch((e: unknown) => toast.error(httpErrorMessage(e)))
      .finally(() => {
        setLoadingRows(false);
      });
  }, []);

  const loadUsers = useCallback(() => {
    setLoadingUsers(true);
    usersOverviewApi
      .list()
      .then((d) => {
        setUsers(d.users);
      })
      .catch((e: unknown) => toast.error(httpErrorMessage(e)))
      .finally(() => {
        setLoadingUsers(false);
      });
  }, []);

  useEffect(() => {
    loadRows();
  }, [loadRows, credentialsSet]);
  useEffect(() => {
    loadUsers();
  }, [loadUsers]);

  const update = (i: number, patch: Partial<Row>) => {
    setRows((rs) => rs.map((r, idx) => (idx === i ? { ...r, ...patch } : r)));
  };

  const saveRows = async () => {
    if (rows.some((r) => !r.groupDisplayName.trim())) {
      toast.error(t('admin.sso.groups_group_required'));
      return;
    }
    setSavingRows(true);
    try {
      const rules: GroupRoleMapRule[] = rows.map((r) => ({
        groupId: r.groupId,
        groupDisplayName: r.groupDisplayName.trim(),
        role: r.role,
        priority: ROLE_PRIORITY[r.role],
      }));
      await groupRoleMapApi.update(rules);
      toast.success(t('admin.sso.groups_saved'));
      loadUsers();
    } catch (e) {
      toast.error(httpErrorMessage(e));
    } finally {
      setSavingRows(false);
    }
  };

  const realign = async (email: string) => {
    try {
      await usersOverviewApi.realign(email);
      toast.success(t('admin.sso.realigned', { email }));
      loadUsers();
    } catch (e) {
      toast.error(httpErrorMessage(e));
    }
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center justify-between gap-3 font-display text-lg">
          <span className="flex items-center gap-2">
            {microsoft && <MicrosoftBadge />}
            {google && <GoogleBadge />}
            {t('admin.sso.groups_title')}
          </span>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-5 pt-0 sm:pt-0">
        <p className="text-sm text-muted-foreground">{t('admin.sso.groups_intro')}</p>

        <div className="flex items-center justify-between gap-4 rounded-md border p-3">
          <div className="space-y-0.5">
            <Label htmlFor="ms-groups-enabled" className="text-sm font-medium">
              {t('admin.sso.groups_enable')}
            </Label>
            <p className="text-xs text-muted-foreground">{t('admin.sso.groups_enable_help')}</p>
          </div>
          <Switch
            id="ms-groups-enabled"
            checked={enabled}
            disabled={saving}
            onCheckedChange={(v) => {
              onSaveSettings({ groupGateEnabled: v });
            }}
          />
        </div>

        {enabled && (
          <>
            {google && (
              <GoogleGroupsSetup settings={settings} saving={saving} onSave={onSaveSettings} />
            )}
            <div className="space-y-3">
              {credentialsSet && tenantGroups === null && !loadingRows && (
                <p className="text-xs text-amber-700 dark:text-amber-400">
                  {t('admin.sso.groups_list_unavailable')}
                </p>
              )}
              {loadingRows ? (
                <div className="flex justify-center py-6">
                  <LoaderCircle className="h-6 w-6 animate-spin text-muted-foreground" />
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b text-left text-xs text-muted-foreground">
                        <th className="px-2 py-2 font-medium">{t('admin.sso.groups_col_group')}</th>
                        <th className="w-48 px-2 py-2 font-medium">
                          {t('admin.sso.groups_col_role')}
                        </th>
                        <th className="w-10 px-2 py-2" />
                      </tr>
                    </thead>
                    <tbody>
                      {rows.map((r, i) => (
                        <tr key={i} className="border-b align-middle">
                          <td className="px-2 py-2">
                            {/* Le regole sulle UO ("/…") si scrivono sempre a mano:
                                il menu elenca solo i gruppi Microsoft. */}
                            {tenantGroups && !isOrgUnit(r.groupDisplayName) ? (
                              <select
                                className={SELECT_CLS}
                                value={r.groupId ?? ''}
                                aria-label={t('admin.sso.groups_col_group')}
                                onChange={(e) => {
                                  const g = tenantGroups.find((x) => x.id === e.target.value);
                                  update(i, {
                                    groupId: g?.id ?? null,
                                    groupDisplayName: g?.displayName ?? '',
                                  });
                                }}
                              >
                                <option value="">
                                  {r.groupId === null && r.groupDisplayName
                                    ? r.groupDisplayName
                                    : t('admin.sso.groups_select')}
                                </option>
                                {tenantGroups.map((g) => (
                                  <option key={g.id} value={g.id}>
                                    {g.displayName}
                                  </option>
                                ))}
                              </select>
                            ) : (
                              <Input
                                value={r.groupDisplayName}
                                aria-label={t('admin.sso.groups_col_group')}
                                onChange={(e) => {
                                  update(i, { groupDisplayName: e.target.value, groupId: null });
                                }}
                                placeholder={
                                  isOrgUnit(r.groupDisplayName)
                                    ? t('admin.sso.groups_ou_placeholder')
                                    : t('admin.sso.groups_name_placeholder')
                                }
                              />
                            )}
                          </td>
                          <td className="px-2 py-2">
                            <select
                              className={SELECT_CLS}
                              value={r.role}
                              aria-label={t('admin.sso.groups_col_role')}
                              onChange={(e) => {
                                update(i, { role: e.target.value as CadenzaRole });
                              }}
                            >
                              {ROLES.map((role) => (
                                <option key={role} value={role}>
                                  {t(ROLE_LABEL[role])}
                                </option>
                              ))}
                            </select>
                          </td>
                          <td className="px-2 py-2 text-right">
                            <Button
                              size="sm"
                              variant="ghost"
                              onClick={() => {
                                setRows((rs) => rs.filter((_, idx) => idx !== i));
                              }}
                              title={t('admin.sso.groups_remove')}
                              aria-label={t('admin.sso.groups_remove')}
                            >
                              <Trash2 className="h-4 w-4 text-destructive" />
                            </Button>
                          </td>
                        </tr>
                      ))}
                      {rows.length === 0 && (
                        <tr>
                          <td colSpan={3} className="px-2 py-4 text-center text-muted-foreground">
                            {t('admin.sso.groups_empty')}
                          </td>
                        </tr>
                      )}
                    </tbody>
                  </table>
                </div>
              )}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  className="gap-1.5"
                  onClick={() => {
                    setRows((rs) => [
                      ...rs,
                      { groupId: null, groupDisplayName: '', role: 'docente' },
                    ]);
                  }}
                >
                  <Plus className="h-4 w-4" /> {t('admin.sso.groups_add')}
                </Button>
                {google && (
                  <Button
                    size="sm"
                    variant="outline"
                    className="gap-1.5"
                    onClick={() => {
                      setRows((rs) => [
                        ...rs,
                        { groupId: null, groupDisplayName: '/', role: 'docente' },
                      ]);
                    }}
                  >
                    <Plus className="h-4 w-4" /> {t('admin.sso.groups_add_ou')}
                  </Button>
                )}
                <Button size="sm" onClick={() => void saveRows()} disabled={savingRows}>
                  {savingRows ? (
                    <LoaderCircle className="h-4 w-4 animate-spin" />
                  ) : (
                    <Save className="h-4 w-4" />
                  )}
                  {t('admin.sso.groups_save')}
                </Button>
              </div>
            </div>

            <div className="space-y-3 border-t pt-5">
              <div className="flex items-center justify-between gap-2">
                <h3 className="flex items-center gap-2 font-semibold">
                  <UsersIcon className="h-4 w-4 text-primary" /> {t('admin.sso.check_title')}
                </h3>
                <Button size="sm" variant="outline" onClick={loadUsers} className="gap-1.5">
                  <RefreshCw className="h-3.5 w-3.5" /> {t('admin.sso.check_refresh')}
                </Button>
              </div>
              <p className="text-xs text-muted-foreground">{t('admin.sso.check_intro')}</p>
              {loadingUsers ? (
                <div className="flex justify-center py-6">
                  <LoaderCircle className="h-6 w-6 animate-spin text-muted-foreground" />
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="border-b text-left text-xs text-muted-foreground">
                        <th className="px-2 py-2 font-medium">{t('admin.sso.col_user')}</th>
                        <th className="px-2 py-2 font-medium">{t('admin.sso.col_groups')}</th>
                        <th className="px-2 py-2 font-medium">{t('admin.sso.col_role_now')}</th>
                        <th className="px-2 py-2 font-medium">{t('admin.sso.col_role_groups')}</th>
                        <th className="px-2 py-2 font-medium">{t('admin.sso.col_state')}</th>
                        <th className="px-2 py-2" />
                      </tr>
                    </thead>
                    <tbody>
                      {(users ?? []).map((u) => (
                        <tr key={u.email} className="border-b align-top">
                          <td className="px-2 py-2">
                            <div className="font-medium">{u.nome}</div>
                            <div className="text-xs text-muted-foreground">{u.email}</div>
                          </td>
                          <td className="px-2 py-2 text-xs">
                            {u.m365Groups.length ? (
                              u.m365Groups.join(', ')
                            ) : (
                              <span className="text-muted-foreground">—</span>
                            )}
                          </td>
                          <td className="px-2 py-2">{t(ROLE_LABEL[u.role])}</td>
                          <td className="px-2 py-2">
                            {u.roleRisolto ? (
                              t(ROLE_LABEL[u.roleRisolto])
                            ) : (
                              <span className="text-muted-foreground">—</span>
                            )}
                          </td>
                          <td className="px-2 py-2">
                            <Badge variant={STATE[u.stato].variant}>{t(STATE[u.stato].key)}</Badge>
                          </td>
                          <td className="px-2 py-2 text-right">
                            {u.stato === 'disallineato' && (
                              <Button
                                size="sm"
                                variant="ghost"
                                onClick={() => void realign(u.email)}
                                title={t('admin.sso.realign')}
                                aria-label={t('admin.sso.realign')}
                              >
                                <RefreshCw className="h-3.5 w-3.5" />
                              </Button>
                            )}
                          </td>
                        </tr>
                      ))}
                      {users?.length === 0 && (
                        <tr>
                          <td colSpan={6} className="px-2 py-4 text-center text-muted-foreground">
                            {t('admin.sso.no_users')}
                          </td>
                        </tr>
                      )}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </>
        )}
      </CardContent>
    </Card>
  );
}
