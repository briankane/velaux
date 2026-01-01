import { Button } from '@alifd/next';
import { Link } from 'dva/router';
import React from 'react';

import type { Removal, RemovalHook, TenantSettings } from '../../api/tenantSettings';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { Card } from '../Operations/held';
import { ago, operationLink } from '../Operations/model';
import { sentence } from '../Operations/restarts';
import '../Operations/index.less';

// underWay is whether anything on a Tenant's page is on its way out, or waits to be upgraded.
export const underWay = (s: TenantSettings) =>
  !!s.removal ||
  !!s.upgrade ||
  s.children.some((c) => c.upgrade) ||
  s.children.some((c) => c.removal) ||
  Object.keys(s.projectRemovals || {}).length > 0;

// OpenOperation leads to the Operation a removal or an upgrade waits for, for whoever may read it. That of an application is in env.
export const OpenOperation = ({
  removal,
  appName,
  env,
  button,
}: {
  removal: Pick<Removal, 'operation' | 'canOpen'>;
  appName?: string;
  env?: string;
  button?: boolean;
}) =>
  removal.operation && removal.canOpen ? (
    <Link
      className={button ? 'next-btn next-medium next-btn-primary' : undefined}
      to={operationLink({ appName, env: env || '' }, removal.operation)}
    >
      <Translation>Open Operation</Translation>
    </Link>
  ) : null;

// nextStep is what somebody can do about a removal or an upgrade whose Operation failed.
export const nextStep = (r: Pick<Removal, 'canOpen' | 'canRestart' | 'restartRefused'>) => {
  if (r.canOpen) {
    return 'Restart or skip its Operation.';
  }
  if (r.restartRefused) {
    return 'It could not be restarted. Ask a hub admin.';
  }
  return r.canRestart ? 'Restart it, or ask a hub admin.' : 'Ask a hub admin.';
};

// RemovalNote is how the removal of a row's Tenant or Project stands, and what there is to do about it.
export const RemovalNote = ({ removal, onRestart }: { removal: Removal; onRestart: () => void }) => {
  const failed = removal.state === 'Failed';
  return (
    <>
      <StatusBadge tone={failed ? 'failed' : 'suspended'} label={failed ? 'Removal Failed' : 'Removing'} />
      {removal.state !== 'Going' && (
        <div className="tenant-hint tenant-removal">
          <span>
            {removal.reason ? (
              sentence(removal.reason)
            ) : (
              <Translation>{failed ? nextStep(removal) : 'It waits for its Operation.'}</Translation>
            )}
          </span>
          <OpenOperation removal={removal} />
          {failed && removal.canRestart && !removal.canOpen && (
            <Button text type="primary" onClick={onRestart} data-action="restart">
              <Translation>Restart</Translation>
            </Button>
          )}
        </div>
      )}
    </>
  );
};

const standing: Record<Removal['state'], string> = {
  Going: 'Its projects and everybody’s access are going.',
  Waiting: 'Everything still works as before.',
  Running: 'Everything still works as before, until its Operation lets it go.',
  Failed: 'Everything still works as before. It goes once the Operation succeeds, or somebody skips it.',
};

// RemovalBanner says on a Tenant's own page that it is on its way out.
export const RemovalBanner = (props: { alias: string; removal: Removal; onRestart: () => void }) => {
  const { alias, removal } = props;
  const failed = removal.state === 'Failed';
  const restart = failed && removal.canRestart && !removal.canOpen;
  const open = !!removal.operation && removal.canOpen;
  return (
    <div className="tenant-note">
      <Card
        tone={failed ? 'failed' : 'suspended'}
        title={
          <>
            {alias}{' '}
            <Translation>{failed ? 'is being removed, and its Operation failed' : 'is being removed'}</Translation>
          </>
        }
        aside={
          <>
            <Translation>Deleted</Translation> {ago(removal.deleted)}
          </>
        }
        actions={
          (open || restart) && (
            <>
              <OpenOperation removal={removal} button />
              {restart && (
                <Button type="primary" onClick={props.onRestart} data-action="restart">
                  <Translation>Restart</Translation>
                </Button>
              )}
            </>
          )
        }
      >
        <p>
          <Translation>{standing[removal.state]}</Translation>
          {removal.reason && ` ${sentence(removal.reason)}.`}
          {failed && !removal.canOpen && (
            <>
              {' '}
              <Translation>{nextStep(removal)}</Translation>
            </>
          )}
        </p>
      </Card>
    </div>
  );
};

// HookFirst says what runs before name is removed, and how name stays if that fails.
export const HookFirst = ({ name, hook, stays }: { name: string; hook?: RemovalHook; stays?: string }) =>
  hook ? (
    <div className="op-notice tone-progressing tenant-hook">
      <strong>
        {hook.template} <Translation>runs first.</Translation>
      </strong>{' '}
      <Translation>Nothing is taken down until it reaches</Translation> <strong>{hook.step}</strong>.{' '}
      <Translation>If it fails,</Translation> {name} <Translation>{stays || 'stays as it is.'}</Translation>
    </div>
  ) : null;

// DeleteTenant is what deleting a child Tenant takes with it, and what runs first.
export const DeleteTenant = (props: { alias: string; projects: number; hook?: RemovalHook }) => (
  <div className="tenant-delete">
    <p>
      {props.projects > 0 && (
        <>
          <Translation>Its</Translation> {props.projects}{' '}
          <Translation>{props.projects === 1 ? 'project goes with it.' : 'projects go with it.'}</Translation>{' '}
        </>
      )}
      <Translation>Everybody loses their access. What runs in its namespaces stays.</Translation>
    </p>
    <HookFirst name={props.alias} hook={props.hook} />
  </div>
);

export const DeleteProject = (props: { name: string; hook?: RemovalHook }) => (
  <div className="tenant-delete">
    <p>
      <Translation>Everybody loses their access. Its namespace and what runs there stay.</Translation>
    </p>
    <HookFirst name={props.name} hook={props.hook} />
  </div>
);
