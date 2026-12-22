import { Button, Checkbox, Dialog, Form, Input, Message, NumberPicker, Select, Table } from '@alifd/next';
import React, { useCallback, useEffect, useState } from 'react';
import { AiOutlineLock } from 'react-icons/ai';

import {
  addChild,
  addProject,
  loadTenantSettings,
  removeChild,
  removeProject,
  setPeople,
  setPolicies,
  setSharing,
} from '../../api/tenantSettings';
import type {
  Member,
  SessionLimits,
  Subject,
  DestinationSelector,
  TenantCluster,
  TenantSettings as Settings,
  TenantAdmin,
} from '../../api/tenantSettings';
import { PageHeader } from '../../components/PageHeader';
import { SharingTab } from './Sharing';
import { PlatformMark } from '../../components/PlatformMark';
import { PageTab, PageTabs } from '../../components/PageTabs';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { shortDuration } from '../../utils/shortDuration';
import { tenantName } from '../../utils/tenantBase';
import './index.less';

const roles = ['admin', 'developer', 'operator', 'viewer', 'author'];
const tabs = [
  { id: 'overview', label: 'Overview' },
  { id: 'members', label: 'Members' },
  { id: 'projects', label: 'Projects' },
  { id: 'children', label: 'Child Tenants' },
  { id: 'sharing', label: 'Sharing' },
  { id: 'policies', label: 'Policies' },
];

type Props = { match: { params: { tab?: string } }; location: { search: string } };

const t = (s: string) => i18n.t(s).toString();

const who = (s: Subject) => (s.kind === 'Group' ? `${s.name} (group)` : s.name);

const subject = (kind: string, name: string): Subject => ({ kind, apiGroup: 'rbac.authorization.k8s.io', name });

/** ReadOnly says who changes a section the person may only read. */
const ReadOnly = ({ by }: { by: string }) => (
  <div className="tenant-readonly">
    <AiOutlineLock size={14} />
    <span>{by}</span>
  </div>
);

/** SubjectDialog asks for a user or group; for a member, their role and the roles they may assume; for an admin,
 * whether they hold the role or take it for a session. */
const SubjectDialog = (props: {
  title: string;
  member?: boolean;
  admin?: boolean;
  onClose: () => void;
  onOk: (s: Subject, role?: string, assume?: string[], session?: boolean) => void;
}) => {
  const [kind, setKind] = useState('User');
  const [name, setName] = useState('');
  const [role, setRole] = useState('developer');
  const [assume, setAssume] = useState<string[]>([]);
  const [session, setSession] = useState(false);
  return (
    <Dialog
      v2
      visible
      title={<Translation>{props.title}</Translation>}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      okProps={{ disabled: !name.trim() }}
      onOk={() =>
        props.onOk(
          subject(kind, name.trim()),
          props.member ? role : undefined,
          props.member ? assume : undefined,
          props.admin ? session : undefined
        )
      }
    >
      <Form labelAlign="top">
        <Form.Item label={<Translation>Kind</Translation>}>
          <Select value={kind} onChange={(v: string) => setKind(v)} dataSource={['User', 'Group']} />
        </Form.Item>
        <Form.Item label={<Translation>Name</Translation>} required>
          <Input value={name} onChange={(v: string) => setName(v)} />
        </Form.Item>
        {props.member && (
          <Form.Item label={<Translation>Role</Translation>}>
            <Select value={role} onChange={(v: string) => setRole(v)} dataSource={roles} />
          </Form.Item>
        )}
        {props.member && (
          <Form.Item label={<Translation>May assume</Translation>}>
            <Select mode="multiple" value={assume} onChange={(v: string[]) => setAssume(v)} dataSource={roles} />
          </Form.Item>
        )}
        {props.admin && (
          <Form.Item>
            <Checkbox checked={session} onChange={(v: boolean) => setSession(v)}>
              <Translation>Admin only during a session</Translation>
            </Checkbox>
            <div className="tenant-hint">
              <Translation>They start a session to act as admin, under the rules the level above sets.</Translation>
            </div>
          </Form.Item>
        )}
      </Form>
    </Dialog>
  );
};

/** NameDialog asks for a name and, for a Tenant, an alias. */
const NameDialog = (props: {
  title: string;
  alias?: boolean;
  onClose: () => void;
  onOk: (name: string, alias: string) => void;
}) => {
  const [name, setName] = useState('');
  const [alias, setAlias] = useState('');
  const valid = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(name);
  return (
    <Dialog
      v2
      visible
      title={<Translation>{props.title}</Translation>}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      okProps={{ disabled: !valid }}
      onOk={() => props.onOk(name, alias)}
    >
      <Form labelAlign="top">
        <Form.Item
          label={<Translation>Name</Translation>}
          required
          help={name && !valid ? t('Lower case letters, numbers and hyphens') : undefined}
          validateState={name && !valid ? 'error' : undefined}
        >
          <Input value={name} onChange={(v: string) => setName(v)} />
        </Form.Item>
        {props.alias && (
          <Form.Item label={<Translation>Alias</Translation>}>
            <Input value={alias} onChange={(v: string) => setAlias(v)} />
          </Form.Item>
        )}
      </Form>
    </Dialog>
  );
};

const describeLimits = (s?: SessionLimits) =>
  (s?.limits || [])
    .map(
      (l) =>
        `${l.count} per ${shortDuration(l.per)}${l.scope && l.scope !== 'PersonAndRole' ? ` (${l.scope === 'Person' ? 'per person' : 'per role'})` : ''}`
    )
    .join(', ');

const describeApproval = (s?: SessionLimits) => {
  if (!s?.approval) {
    return '';
  }
  const a = s.approval.approvers;
  const by = [
    ...(a.subjects || []).map(who),
    ...(a.projectAdmins ? [t('project admins')] : []),
    ...(a.roleHolders ? [t('role holders')] : []),
  ].join(', ');
  return `${s.approval.count || 1} of ${by}`;
};

/** SessionDialog edits one role's session rules. */
const SessionDialog = (props: {
  role: string;
  value?: SessionLimits;
  onClose: () => void;
  onOk: (s?: SessionLimits) => void;
}) => {
  const v = props.value || {};
  const [maxDuration, setMaxDuration] = useState(shortDuration(v.maxDuration));
  const [requireReason, setRequireReason] = useState(!!v.requireReason);
  const [limit, setLimit] = useState<number | undefined>(v.limits?.[0]?.count);
  const [per, setPer] = useState(shortDuration(v.limits?.[0]?.per) || '24h');
  const [scope, setScope] = useState(v.limits?.[0]?.scope || 'PersonAndRole');
  const [approval, setApproval] = useState(!!v.approval);
  const [projectAdmins, setProjectAdmins] = useState(v.approval?.approvers.projectAdmins ?? true);
  const [roleHolders, setRoleHolders] = useState(!!v.approval?.approvers.roleHolders);
  const [approvers, setApprovers] = useState((v.approval?.approvers.subjects || []).map((s) => s.name).join(', '));
  const [count, setCount] = useState(v.approval?.count || 1);
  const build = (): SessionLimits => ({
    maxDuration: maxDuration || undefined,
    requireReason: requireReason || undefined,
    limits: limit ? [{ count: limit, per, scope }] : undefined,
    approval: approval
      ? {
          approvers: {
            projectAdmins: projectAdmins || undefined,
            roleHolders: roleHolders || undefined,
            subjects: approvers
              .split(',')
              .map((s) => s.trim())
              .filter(Boolean)
              .map((n) => subject('User', n)),
          },
          count,
        }
      : undefined,
  });
  return (
    <Dialog
      v2
      visible
      width={560}
      title={`${t('Session rules')}: ${props.role}`}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      onOk={() => props.onOk(build())}
    >
      <Form labelAlign="top" className="tenant-session-form">
        <Form.Item
          label={<Translation>Longest session</Translation>}
          help={t('For example 15m or 1h; empty for the hub default')}
        >
          <Input value={maxDuration} onChange={(x: string) => setMaxDuration(x)} />
        </Form.Item>
        <Form.Item>
          <Checkbox checked={requireReason} onChange={(x: boolean) => setRequireReason(x)}>
            <Translation>A reason is required</Translation>
          </Checkbox>
        </Form.Item>
        <Form.Item label={<Translation>At most</Translation>}>
          <div className="tenant-inline">
            <NumberPicker min={1} value={limit} onChange={(x: number) => setLimit(x)} placeholder={t('No limit')} />
            <span>
              <Translation>sessions per</Translation>
            </span>
            <Input value={per} onChange={(x: string) => setPer(x)} style={{ width: 90 }} />
            <Select
              value={scope}
              onChange={(x: string) => setScope(x)}
              dataSource={[
                { value: 'PersonAndRole', label: t('per person, this role') },
                { value: 'Person', label: t('per person, any role') },
                { value: 'Role', label: t('this role, everyone') },
              ]}
            />
          </div>
        </Form.Item>
        <Form.Item>
          <Checkbox checked={approval} onChange={(x: boolean) => setApproval(x)}>
            <Translation>Sessions need approval</Translation>
          </Checkbox>
        </Form.Item>
        {approval && (
          <div className="tenant-approval">
            <Checkbox checked={projectAdmins} onChange={(x: boolean) => setProjectAdmins(x)}>
              <Translation>Project admins approve</Translation>
            </Checkbox>
            <Checkbox checked={roleHolders} onChange={(x: boolean) => setRoleHolders(x)}>
              <Translation>Holders of this role approve</Translation>
            </Checkbox>
            <Form.Item label={<Translation>Also these people</Translation>}>
              <Input value={approvers} onChange={(x: string) => setApprovers(x)} placeholder="ann, bob" />
            </Form.Item>
            <Form.Item label={<Translation>Approvals needed</Translation>}>
              <NumberPicker min={1} value={count} onChange={(x: number) => setCount(x)} />
            </Form.Item>
          </div>
        )}
      </Form>
    </Dialog>
  );
};

/** TenantSettings administers the Tenant the page is in, or the one named in the address. */
const TenantSettings = (props: Props) => {
  const name = new URLSearchParams(props.location.search).get('tenant') || tenantName();
  const tab = props.match.params.tab || 'overview';
  const [s, setS] = useState<Settings>();
  const [error, setError] = useState<string>();
  const [dialog, setDialog] = useState<React.ReactNode>();

  const load = useCallback(() => {
    loadTenantSettings(name)
      .then((r) => setS(r))
      .catch((e: any) => setError(e?.Message || t('This Tenant could not be read')));
  }, [name]);
  useEffect(() => load(), [load]);

  const save = (p: Promise<Settings>, done?: string) => {
    setDialog(undefined);
    p.then((r) => {
      setS(r);
      if (done) {
        Message.success(t(done));
      }
    }).catch((e: any) => Message.error(e?.Message || t('The hub refused the change')));
  };

  if (error) {
    return <div className="tenant-settings-empty">{error}</div>;
  }
  if (!s) {
    return null;
  }
  const above = s.parent
    ? `${t('Set by the admins of')} ${s.path[s.path.length - 2] || s.parent}`
    : t('Set by hub admins');
  const own = s.platform ? t('Chosen by hub admins') : t('Changed by this Tenant’s admins');
  const fixed = t('The Platform holds only its own Project');
  const admins = s.admins || [];
  const members = s.members || [];
  const query = new URLSearchParams(props.location.search).get('tenant') ? `?tenant=${name}` : '';
  const people = (a: TenantAdmin[], m: Member[]) => save(setPeople(s.name, { admins: a, members: m }), 'Saved');
  const policies = (
    p: Partial<{
      sessions: Record<string, SessionLimits>;
      allowedDestinations: DestinationSelector[];
      attributes: Record<string, string>;
    }>
  ) =>
    save(
      setPolicies(s.name, {
        sessions: s.sessions || {},
        allowedDestinations: s.allowedDestinations || [],
        attributes: s.attributes || {},
        ...p,
      }),
      'Saved'
    );
  const confirm = (title: string, content: string, ok: () => void) =>
    Dialog.confirm({ type: 'confirm', title: t(title), content: t(content), onOk: ok, locale: locale().Dialog });

  return (
    <div className="tenant-settings">
      <PageHeader
        title={
          s.platform ? (
            <span className="platform-inline">
              <PlatformMark size={26} />
              {s.alias}
            </span>
          ) : (
            s.alias
          )
        }
        breadcrumb={[{ title: 'Tenant Settings' }, { title: s.alias }]}
        description={s.path.length > 1 ? s.path.join(' / ') : ''}
      />
      <PageTabs>
        {tabs.map((x) => (
          <PageTab key={x.id} label={x.label} to={`/tenant-settings/${x.id}${query}`} active={tab === x.id} />
        ))}
      </PageTabs>

      {tab === 'overview' && (
        <div className="tenant-overview">
          {[
            ['Path', s.path.join(' / ')],
            ['Admins', admins.map((a) => who(a.subject) + (a.assume ? ` (${t('by session')})` : '')).join(', ') || '-'],
            ['Members', String(members.length)],
            ['Projects', String((s.projects || []).length)],
            ['Child Tenants', s.children.map((c) => c.alias).join(', ') || '-'],
            ['Namespace', s.home],
          ].map(([k, v]) => (
            <div className="tenant-overview-row" key={k}>
              <span className="tenant-overview-key">
                <Translation>{k}</Translation>
              </span>
              <span>{v}</span>
            </div>
          ))}
        </div>
      )}

      {tab === 'overview' && s.homeProject && !s.platform && (
        <Message type="notice" className="tenant-note">
          {t(
            'This Tenant and its project share a namespace. Developers in the project can change the Configs and definitions every project of the Tenant uses.'
          )}
        </Message>
      )}

      {tab === 'sharing' && (
        <SharingTab
          settings={s}
          readOnly={!s.can.people && <ReadOnly by={own} />}
          open={setDialog}
          onSave={(project, rules) => save(setSharing(s.name, project, rules), 'Saved')}
        />
      )}

      {tab === 'members' && (
        <div className="tenant-section">
          {!s.can.people && <ReadOnly by={own} />}
          <div className="tenant-section-head">
            <h3>
              <Translation>Admins</Translation>
            </h3>
            {s.can.people && (
              <Button
                type="primary"
                onClick={() =>
                  setDialog(
                    <SubjectDialog
                      title="Add Admin"
                      admin
                      onClose={() => setDialog(undefined)}
                      onOk={(x, _role, _assume, session) =>
                        people([...admins, { subject: x, assume: session || undefined }], members)
                      }
                    />
                  )
                }
              >
                <Translation>Add Admin</Translation>
              </Button>
            )}
          </div>
          <Table dataSource={admins} locale={locale().Table}>
            <Table.Column title={t('Name')} cell={(_: any, __: number, a: TenantAdmin) => a.subject.name} />
            <Table.Column title={t('Kind')} cell={(_: any, __: number, a: TenantAdmin) => a.subject.kind} />
            <Table.Column
              title={t('Admin')}
              cell={(_: any, __: number, a: TenantAdmin) => (a.assume ? t('During a session') : t('Always'))}
            />
            {s.can.people && (
              <Table.Column
                width={120}
                cell={(_: any, i: number) => (
                  <Button
                    text
                    warning
                    onClick={() =>
                      people(
                        admins.filter((__, j) => j !== i),
                        members
                      )
                    }
                  >
                    <Translation>Remove</Translation>
                  </Button>
                )}
              />
            )}
          </Table>
          <div className="tenant-section-head">
            <h3>
              <Translation>Members</Translation>
            </h3>
            {s.can.people && (
              <Button
                type="primary"
                onClick={() =>
                  setDialog(
                    <SubjectDialog
                      title="Add Member"
                      member
                      onClose={() => setDialog(undefined)}
                      onOk={(x, role, assume) =>
                        people(admins, [...members, { subject: x, role, assume: assume?.length ? assume : undefined }])
                      }
                    />
                  )
                }
              >
                <Translation>Add Member</Translation>
              </Button>
            )}
          </div>
          <Table dataSource={members} locale={locale().Table}>
            <Table.Column title={t('Name')} cell={(_: any, __: number, m: Member) => m.subject.name} />
            <Table.Column title={t('Kind')} cell={(_: any, __: number, m: Member) => m.subject.kind} />
            <Table.Column title={t('Role')} cell={(_: any, __: number, m: Member) => m.role || '-'} />
            <Table.Column
              title={t('May assume')}
              cell={(_: any, __: number, m: Member) => (m.assume || []).join(', ') || '-'}
            />
            {s.can.people && (
              <Table.Column
                width={120}
                cell={(_: any, i: number) => (
                  <Button
                    text
                    warning
                    onClick={() =>
                      people(
                        admins,
                        members.filter((__, j) => j !== i)
                      )
                    }
                  >
                    <Translation>Remove</Translation>
                  </Button>
                )}
              />
            )}
          </Table>
        </div>
      )}

      {tab === 'projects' && (
        <div className="tenant-section">
          {!s.can.projects && <ReadOnly by={s.platform ? fixed : own} />}
          <div className="tenant-section-head">
            <h3>
              <Translation>Projects</Translation>
            </h3>
            {s.can.projects && (
              <Button
                type="primary"
                onClick={() =>
                  setDialog(
                    <NameDialog
                      title="New Project"
                      onClose={() => setDialog(undefined)}
                      onOk={(n) => save(addProject(s.name, n), 'Created')}
                    />
                  )
                }
              >
                <Translation>New Project</Translation>
              </Button>
            )}
          </div>
          <Table dataSource={(s.projects || []).map((p) => ({ name: p }))} locale={locale().Table}>
            <Table.Column title={t('Name')} dataIndex="name" />
            <Table.Column
              title={t('Holds')}
              cell={(_: any, __: number, p: { name: string }) =>
                p.name === s.homeProject ? t('Applications and shared Configs') : t('Applications')
              }
            />
            {s.can.projects && (
              <Table.Column
                width={120}
                cell={(_: any, __: number, p: { name: string }) =>
                  p.name !== s.homeProject && (
                    <Button
                      text
                      warning
                      onClick={() =>
                        confirm('Delete Project', 'The Project goes; its namespace and what runs there stay.', () =>
                          save(removeProject(s.name, p.name), 'Deleted')
                        )
                      }
                    >
                      <Translation>Delete</Translation>
                    </Button>
                  )
                }
              />
            )}
          </Table>
        </div>
      )}

      {tab === 'children' && (
        <div className="tenant-section">
          {!s.can.children && <ReadOnly by={s.platform ? fixed : own} />}
          <div className="tenant-section-head">
            <h3>
              <Translation>Child Tenants</Translation>
            </h3>
            {s.can.children && (
              <Button
                type="primary"
                onClick={() =>
                  setDialog(
                    <NameDialog
                      title="New Child Tenant"
                      alias
                      onClose={() => setDialog(undefined)}
                      onOk={(n, a) => save(addChild(s.name, { name: n, alias: a }), 'Created')}
                    />
                  )
                }
              >
                <Translation>New Child Tenant</Translation>
              </Button>
            )}
          </div>
          <Table dataSource={s.children} locale={locale().Table}>
            <Table.Column
              title={t('Name')}
              cell={(_: any, __: number, c: { name: string; alias: string }) => (
                <a
                  href={`${window.location.pathname.replace(/\/tenant-settings\/.*$/, '')}/tenant-settings/overview?tenant=${c.name}`}
                >
                  {c.alias}
                </a>
              )}
            />
            <Table.Column title={t('Projects')} dataIndex="projects" />
            {s.can.children && (
              <Table.Column
                width={120}
                cell={(_: any, __: number, c: { name: string; alias: string }) => (
                  <Button
                    text
                    warning
                    onClick={() =>
                      confirm('Delete Child Tenant', 'The Tenant goes; its namespaces and what runs there stay.', () =>
                        save(removeChild(s.name, c.name), 'Deleted')
                      )
                    }
                  >
                    <Translation>Delete</Translation>
                  </Button>
                )}
              />
            )}
          </Table>
        </div>
      )}

      {tab === 'policies' && (
        <div className="tenant-section">
          {!s.can.policies && <ReadOnly by={above} />}
          <div className="tenant-section-head">
            <h3>
              <Translation>Session rules</Translation>
            </h3>
          </div>
          <Table dataSource={roles.map((r) => ({ role: r, s: (s.sessions || {})[r] }))} locale={locale().Table}>
            <Table.Column title={t('Role')} dataIndex="role" />
            <Table.Column
              title={t('Longest session')}
              cell={(_: any, __: number, x: any) => shortDuration(x.s?.maxDuration) || '-'}
            />
            <Table.Column
              title={t('Reason')}
              cell={(_: any, __: number, x: any) => (x.s?.requireReason ? t('Required') : '-')}
            />
            <Table.Column title={t('Limits')} cell={(_: any, __: number, x: any) => describeLimits(x.s) || '-'} />
            <Table.Column title={t('Approval')} cell={(_: any, __: number, x: any) => describeApproval(x.s) || '-'} />
            {s.can.policies && (
              <Table.Column
                width={120}
                cell={(_: any, __: number, x: any) => (
                  <Button
                    text
                    type="primary"
                    onClick={() =>
                      setDialog(
                        <SessionDialog
                          role={x.role}
                          value={x.s}
                          onClose={() => setDialog(undefined)}
                          onOk={(v) => policies({ sessions: { ...(s.sessions || {}), [x.role]: v as SessionLimits } })}
                        />
                      )
                    }
                  >
                    <Translation>Edit</Translation>
                  </Button>
                )}
              />
            )}
          </Table>

          <div className="tenant-section-head">
            <h3>
              <Translation>Allowed Destinations</Translation>
            </h3>
            {s.can.policies && (
              <Button
                onClick={() =>
                  setDialog(
                    <DestinationDialog
                      clusters={s.clusters || []}
                      onClose={() => setDialog(undefined)}
                      onOk={(x) => policies({ allowedDestinations: [...(s.allowedDestinations || []), x] })}
                    />
                  )
                }
              >
                <Translation>Add Destination</Translation>
              </Button>
            )}
          </div>
          <Table dataSource={s.allowedDestinations || []} locale={locale().Table}>
            <Table.Column
              title={t('Clusters')}
              cell={(_: any, __: number, x: DestinationSelector) =>
                [...(x.clusters || []), Object.entries(x.clusterSelector?.matchLabels || {}).map(pair).join(' + ')]
                  .filter(Boolean)
                  .join(', ') || t('Every cluster')
              }
            />
            <Table.Column
              title={t('Namespaces')}
              cell={(_: any, __: number, x: DestinationSelector) => (x.envs || []).join(', ')}
            />
            {s.can.policies && (
              <Table.Column
                width={120}
                cell={(_: any, i: number) => (
                  <Button
                    text
                    warning
                    onClick={() => policies({ allowedDestinations: (s.allowedDestinations || []).filter((__, j) => j !== i) })}
                  >
                    <Translation>Remove</Translation>
                  </Button>
                )}
              />
            )}
          </Table>

          <div className="tenant-section-head">
            <h3>
              <Translation>Attributes</Translation>
            </h3>
            {s.can.policies && (
              <Button
                onClick={() =>
                  setDialog(
                    <AttributeDialog
                      onClose={() => setDialog(undefined)}
                      onOk={(k, v) => policies({ attributes: { ...(s.attributes || {}), [k]: v } })}
                    />
                  )
                }
              >
                <Translation>Add Attribute</Translation>
              </Button>
            )}
          </div>
          <Table dataSource={Object.entries(s.attributes || {}).map(([k, v]) => ({ k, v }))} locale={locale().Table}>
            <Table.Column title={t('Key')} dataIndex="k" />
            <Table.Column title={t('Value')} dataIndex="v" />
            {s.can.policies && (
              <Table.Column
                width={120}
                cell={(_: any, __: number, x: { k: string }) => (
                  <Button
                    text
                    warning
                    onClick={() => {
                      const next = { ...(s.attributes || {}) };
                      delete next[x.k];
                      policies({ attributes: next });
                    }}
                  >
                    <Translation>Remove</Translation>
                  </Button>
                )}
              />
            )}
          </Table>
        </div>
      )}
      {dialog}
    </div>
  );
};

/** DestinationDialog asks for clusters, by name, by label or both, and the namespaces there. */
const DestinationDialog = (props: {
  clusters: TenantCluster[];
  onClose: () => void;
  onOk: (d: DestinationSelector) => void;
}) => {
  const [names, setNames] = useState<string[]>(props.clusters.length === 1 ? [props.clusters[0].name] : []);
  const [labels, setLabels] = useState<string[]>([]);
  const [envs, setEnvs] = useState('');
  const list = envs
    .split(',')
    .map((x) => x.trim())
    .filter(Boolean);
  const known = Array.from(new Set(props.clusters.flatMap((c) => Object.entries(c.labels || {}).map(pair)))).sort();
  const matched = props.clusters.filter(
    (c) => labels.length > 0 && labels.every((l) => Object.entries(c.labels || {}).map(pair).includes(l))
  );
  return (
    <Dialog
      v2
      visible
      title={<Translation>Add Destination</Translation>}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      okProps={{ disabled: (names.length === 0 && labels.length === 0) || list.length === 0 }}
      onOk={() =>
        props.onOk({
          clusters: names.length > 0 ? names : undefined,
          clusterSelector:
            labels.length > 0
              ? { matchLabels: Object.fromEntries(labels.map((l) => [l.slice(0, l.indexOf('=')), l.slice(l.indexOf('=') + 1)])) }
              : undefined,
          envs: list,
        })
      }
    >
      <Form labelAlign="top">
        <Form.Item label={<Translation>Clusters</Translation>}>
          <Select
            mode="multiple"
            showSearch
            style={{ width: '100%' }}
            placeholder={t('Please select')}
            notFoundContent={t('No clusters to choose from')}
            locale={locale().Select}
            value={names}
            onChange={(v: string[]) => setNames(v)}
            dataSource={props.clusters.map((c) => ({ value: c.name, label: clusterName(c) }))}
          />
        </Form.Item>
        <Form.Item
          label={<Translation>Clusters with labels</Translation>}
          help={
            labels.length > 0
              ? `${t('Matches now')}: ${matched.map(clusterName).join(', ') || t('none')}`
              : t('Includes clusters that join later')
          }
        >
          <Select
            mode="multiple"
            showSearch
            style={{ width: '100%' }}
            placeholder={t('Please select')}
            notFoundContent={t('No labels to choose from')}
            locale={locale().Select}
            value={labels}
            onChange={(v: string[]) => setLabels(v)}
            dataSource={known.map((l) => ({ value: l, label: l }))}
          />
        </Form.Item>
        <Form.Item
          label={<Translation>Namespaces</Translation>}
          required
          help={t('Comma separated; a trailing * matches a prefix')}
        >
          <Input value={envs} onChange={(v: string) => setEnvs(v)} placeholder="shop-*" />
        </Form.Item>
      </Form>
    </Dialog>
  );
};

const pair = ([k, v]: [string, string]) => `${k}=${v}`;

const clusterName = (c: TenantCluster) => (c.alias && c.alias !== c.name ? `${c.alias} (${c.name})` : c.name);

/** AttributeDialog asks for a key and its value. */
const AttributeDialog = (props: { onClose: () => void; onOk: (k: string, v: string) => void }) => {
  const [k, setK] = useState('');
  const [v, setV] = useState('');
  return (
    <Dialog
      v2
      visible
      title={<Translation>Add Attribute</Translation>}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      okProps={{ disabled: !k.trim() }}
      onOk={() => props.onOk(k.trim(), v)}
    >
      <Form labelAlign="top">
        <Form.Item label={<Translation>Key</Translation>} required>
          <Input value={k} onChange={(x: string) => setK(x)} />
        </Form.Item>
        <Form.Item label={<Translation>Value</Translation>}>
          <Input value={v} onChange={(x: string) => setV(x)} />
        </Form.Item>
      </Form>
    </Dialog>
  );
};

export default TenantSettings;
