import { Link } from 'dva/router';
import React from 'react';

import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import type { Migration } from './migrations';
import { operationLink } from './model';
import './index.less';

const Badge = ({ failed }: { failed: boolean }) => (
  <StatusBadge tone={failed ? 'failed' : 'progressing'} label={failed ? 'Migration Failed' : 'Migrating'} />
);

const hasFailed = (m: Migration) => m.state === 'MigrationFailed';

// MigrationBadge is how a component's change of type stands, by the worst of its clusters.
export const MigrationBadge = ({ migrations }: { migrations: Migration[] }) =>
  migrations.length ? <Badge failed={migrations.some(hasFailed)} /> : null;

// MigrationDetail is the change of type of a component and of its parts in each cluster, with the Operation it goes through. That is a link where
// the hub has pages for Operations.
export const MigrationDetail = (props: { appName: string; migrations: Migration[]; linked: boolean }) => {
  const { appName, migrations, linked } = props;
  if (migrations.length === 0) {
    return null;
  }
  const moves = new Map<string, Migration[]>();
  migrations.forEach((m) => {
    const move = `${m.part || ''} ${m.from} ${m.to}`;
    moves.set(move, [...(moves.get(move) || []), m]);
  });
  const failed = migrations.filter(hasFailed);
  return (
    <div className="op-migration">
      <div className="row-list-detail-title">
        <Translation>Migration</Translation>
      </div>
      {Array.from(moves).map(([move, all]) => (
        <React.Fragment key={move}>
          <div className="op-migration-types">
            {all[0].part && <span className="op-migration-part">{all[0].part}</span>}
            <code>{all[0].from}</code> → <code>{all[0].to}</code>
          </div>
          {all.map((m) => (
            <div key={`${m.env}/${m.cluster}`} className="op-migration-row">
              <span>{`${m.env} · ${m.cluster}`}</span>
              <Badge failed={hasFailed(m)} />
              {linked ? (
                <Link to={operationLink({ appName, env: m.env }, m.operation)} title={m.operation}>
                  <Translation>Open Operation</Translation>
                </Link>
              ) : (
                <code>{m.operation}</code>
              )}
            </div>
          ))}
        </React.Fragment>
      ))}
      {failed.length > 0 && (
        <p>
          <Translation>Where it failed, the old type still runs.</Translation>{' '}
          {failed.every((m) => m.part) ? (
            <Translation>Restart or skip the Operation.</Translation>
          ) : (
            <>
              <Translation>Restart the Operation, or go back to the old type in</Translation>{' '}
              <Link to={`/applications/${appName}/revisions`}>
                <Translation>Revisions</Translation>
              </Link>
              .
            </>
          )}
        </p>
      )}
    </div>
  );
};
