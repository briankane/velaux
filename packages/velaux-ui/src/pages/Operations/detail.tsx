import { Loading, Radio } from '@alifd/next';
import { Link, Redirect } from 'dva/router';
import React, { useState } from 'react';
import { AiOutlineArrowLeft } from 'react-icons/ai';

import type { Placed } from '../../api/clusterInfra';
import { getOperation } from '../../api/operation';
import { PropertyList } from '../../components/RowList';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import { usePolled } from '../../utils/polling';
import { useCapabilities } from '../../utils/useCapabilities';
import { useActing } from './acting';
import type { Acts } from './actions';
import { HeaderActions } from './actions';
import { StepGraph } from './graph';
import { holding } from './held';
import {
  ago,
  asker,
  attemptTitle,
  begun,
  environmentOf,
  going,
  inNoEnvironment,
  operationLink,
  parentOf,
  person,
  points,
  skippedLabel,
  state,
  removerOf,
  targetName,
  took,
  when,
  workflowState,
} from './model';
import { TriggerLink } from './list';
import { account } from './offers';
import { isPlaced, keyOf, placeOf, poolOf, triggerOf } from './place';
import type { On } from './place';
import { clusterMessage, messageOf } from './restarts';
import { lost, movedTo, OutOfDate, Refused, Unavailable, Unread } from './state';
import { StepList } from './steps';
import type { Operation, OperationWorkflow } from './types';
import './index.less';

const refreshEvery = (op?: Operation) => (op?.status.request ? 1000 : 5 * 1000);

const verbs: Record<string, string> = {
  approve: 'approved it',
  restart: 'restarted it',
  resume: 'resumed it',
  skip: 'skipped it',
  suspend: 'suspended it',
  terminate: 'terminated it',
};

// History is who did what to the run, the latest first, down to who started it.
export const History = ({ op }: { op: Operation }) => {
  const dropped = op.status.droppedAttempts || 0;
  const skipped = op.status.skipped;
  const by = triggerOf(op);
  const rows = [
    ...(skipped && !op.status.attempts?.some((a) => a.action === 'skip' && !a.refused)
      ? [
          {
            time: skipped.time,
            who: skipped.by ? person(skipped.by) : 'KubeVela',
            what: verbs.skip,
            more: skipped.by ? '' : 'because it ran past its timeout',
            refused: undefined,
          },
        ]
      : []),
    ...[...(op.status.attempts || [])].reverse().map((a) => ({
      time: a.startTime,
      who: asker({ user: a.by, person: a.person }),
      what: a.refused ? `asked to ${a.action} it` : verbs[a.action],
      more: [
        a.step && `${a.only ? 'just' : 'from'} ${attemptTitle(op, a.step)}`,
        a.refreshInputs && 'with its sources read again',
        a.failedOnly && 'only what failed',
        a.cluster && `in ${a.cluster}`,
      ]
        .filter(Boolean)
        .join(', '),
      refused: a.refused,
    })),
    {
      time: op.metadata.creationTimestamp,
      who: by ? by.name : asker(op.spec.invoker),
      what: begun(op) ? 'started it' : 'created it',
      more: because(op),
      refused: undefined,
    },
  ];
  return (
    <div className="op-history">
      {rows.map((r, i) => (
        <div key={i}>
          <span className="row-list-muted">{when(r.time)}</span>
          <span>
            <strong>{r.who}</strong> <Translation>{r.what}</Translation>
            {r.more && <span className="op-history-more">{r.more}</span>}
            {r.refused && (
              <span className="op-history-more op-error">
                <Translation>Refused</Translation>: {r.refused}
              </span>
            )}
          </span>
        </div>
      ))}
      {dropped > 0 && (
        <div>
          <span />
          <span className="op-history-more">
            {dropped} <Translation>earlier not kept</Translation>
          </span>
        </div>
      )}
    </div>
  );
};

// word is what a kind of target is called within a sentence.
const word = (kind = '') => (kind === 'Cluster' ? 'cluster' : kind);

// because is what KubeVela started op for, or "".
const because = (op: Operation) => {
  const { migration, removal, upgrade, target } = op.spec;
  if (migration?.changedBy) {
    return migration.part
      ? `because ${migration.changedBy} changed ${target?.name}`
      : `because ${migration.changedBy} changed the type`;
  }
  if (upgrade) {
    return target?.kind === 'Tenant' || target?.kind === 'Cluster'
      ? `to move the ${word(target.kind)} from ${upgrade.from} to ${upgrade.to} of its blueprint`
      : `because the addon was upgraded from ${upgrade.from} to ${upgrade.to}`;
  }
  if (removal?.component?.part) {
    return `because ${removal.component.part} left ${op.spec.clusters.join(', ')}`;
  }
  if (removal && target?.kind === 'Component') {
    return `because the component left ${op.spec.clusters.join(', ')}`;
  }
  if (removal) {
    return target?.kind === 'Addon'
      ? 'because the addon was disabled'
      : `because the ${word(target?.kind)} was deleted`;
  }
  return '';
};

const Fact = (props: { label: string; children: React.ReactNode }) => (
  <div>
    <dt>
      <Translation>{props.label}</Translation>
    </dt>
    <dd>{props.children}</dd>
  </div>
);

const hub = 'local';

// Clusters is where one on clusters runs, and the pool it was run on.
const Clusters = ({ op }: { op: Operation }) => {
  const pool = poolOf(op);
  const { clusters } = op.spec;
  return (
    <>
      {pool && (
        <Fact label="Pool">
          <Link to={placeOf({ of: 'pools', name: pool, namespace: op.metadata.namespace })}>{pool}</Link>
        </Fact>
      )}
      <Fact label={clusters.length > 1 ? 'Clusters' : 'Cluster'}>
        {clusters.map((c, i) => (
          <React.Fragment key={c}>
            {i > 0 && ', '}
            {c === hub ? <Translation>Hub</Translation> : <Link to={placeOf({ of: 'clusters', name: c })}>{c}</Link>}
          </React.Fragment>
        ))}
      </Fact>
    </>
  );
};

const Facts = ({ op }: { op: Operation }) => {
  const by = triggerOf(op);
  const remover = removerOf(op);
  return (
    <dl className="op-facts">
      {op.on ? (
        <Clusters op={op} />
      ) : (
        <>
          <Fact label={op.spec.removal || op.spec.upgrade ? op.spec.target?.kind || 'Target' : 'Target'}>
            {targetName(op) || '-'}
          </Fact>
          {inNoEnvironment(op) ? (
            op.spec.target?.tenant && <Fact label="Tenant">{op.spec.target.tenant}</Fact>
          ) : (
            <Fact label="Environment">{environmentOf(op)}</Fact>
          )}
        </>
      )}
      {op.spec.upgrade && (
        <Fact label="Upgrade">
          {op.spec.upgrade.from} → {op.spec.upgrade.to}
        </Fact>
      )}
      {remover?.user && <Fact label="Removed By">{asker(remover)}</Fact>}
      {op.spec.upgrade?.changedBy?.user && <Fact label="Version Changed By">{asker(op.spec.upgrade.changedBy)}</Fact>}
      {op.spec.migration && (
        <Fact label="Migration">
          {op.spec.migration.from} → {op.spec.migration.to}
        </Fact>
      )}
      {op.spec.pool && (
        <Fact label="Runs">
          <Translation>{points[op.spec.pool.when]}</Translation>
        </Fact>
      )}
      <Fact label={begun(op) ? 'Started' : 'Created'}>
        {ago((begun(op) && op.status.startTime) || op.metadata.creationTimestamp)}{' '}
        <Translation>{by ? 'by trigger' : 'by'}</Translation> {by ? <TriggerLink by={by} /> : asker(op.spec.invoker)}
      </Fact>
      {by?.plane && (
        <Fact label="Plane">
          <Link to={`${by.place}/planes/${by.plane}`}>{by.plane}</Link>
        </Fact>
      )}
      {op.status.completionTime && <Fact label="Took">{took(op.status.startTime, op.status.completionTime)}</Fact>}
      {parentOf(op) && (
        <Fact label="Part Of">
          <Link to={operationLink(op, parentOf(op)!.name)}>{parentOf(op)!.name}</Link>
        </Fact>
      )}
      {op.status.resolved?.runAs && <Fact label="Runs As">{account(op.status.resolved.runAs)}</Fact>}
    </dl>
  );
};

const ClusterCard = ({
  op,
  w,
  graph,
  onGraph,
}: {
  op: Operation;
  w: OperationWorkflow;
  graph: boolean;
  onGraph: (graph: boolean) => void;
}) => (
  <div className="row-list op-cluster-card">
    <div className="op-cluster-head">
      <span>{w.cluster}</span>
      <StatusBadge {...workflowState(op, w)} />
      <Radio.Group
        shape="button"
        size="small"
        value={graph ? 'graph' : 'list'}
        onChange={(v: any) => onGraph(v === 'graph')}
        data-view={w.cluster}
      >
        <Radio value="list">
          <Translation>List</Translation>
        </Radio>
        <Radio value="graph">
          <Translation>Graph</Translation>
        </Radio>
      </Radio.Group>
    </div>
    {clusterMessage(op, w) && <div className="op-cluster-message">{clusterMessage(op, w)}</div>}
    {graph ? <StepGraph op={op} w={w} /> : <StepList op={op} w={w} />}
  </div>
);

// OperationView is one Operation: how each cluster stands step by step, and who did what.
export const OperationView = (props: {
  op: Operation;
  on?: On;
  acts: Acts;
  onRestart: () => void;
  onSkip: () => void;
  onDue: () => void;
}) => {
  const { op, on, acts, onRestart, onSkip } = props;
  const Held = holding(op);
  // graphs are the clusters shown as a graph.
  const [graphs, setGraphs] = useState<Record<string, boolean>>({});
  const s = state(op);
  const parameters = op.status.resolved?.parameters;
  const workflows: OperationWorkflow[] = op.status.workflows?.length
    ? op.status.workflows
    : op.spec.clusters.map((cluster) => ({ cluster, status: '', steps: [] }));
  return (
    <>
      <div className="environment-bar">
        <div className="environment-bar-head">
          <Link
            className="environment-bar-back"
            to={isPlaced(on) ? `${placeOf(on)}/operations` : on ? `/applications/${on}/operations` : '/operations'}
          >
            <AiOutlineArrowLeft />
            <Translation>All Operations</Translation>
          </Link>
          <span className="environment-bar-name">{op.spec.template}</span>
          <StatusBadge tone={s.tone} label={s.label} />
          {op.status.skipped && <StatusBadge tone="neutral" label={skippedLabel(op)} />}
          <span className="op-name">{op.metadata.name}</span>
          <div className="op-actions">{!Held && <HeaderActions op={op} acts={acts} onRestart={onRestart} />}</div>
        </div>
        <Facts op={op} />
      </div>
      {Held ? (
        <Held op={op} acts={acts} onRestart={onRestart} onSkip={onSkip} onDue={props.onDue} />
      ) : (
        op.status.message && <div className={`op-line tone-${s.tone}`}>{messageOf(op)}</div>
      )}
      <div className={`op-body ${Object.values(graphs).some(Boolean) ? 'wide' : ''}`}>
        <div>
          {workflows.map((w) => (
            <ClusterCard
              key={w.cluster}
              op={op}
              w={w}
              graph={!!graphs[w.cluster]}
              onGraph={(graph) => setGraphs({ ...graphs, [w.cluster]: graph })}
            />
          ))}
        </div>
        <div className="op-aside">
          <div className="op-panel">
            <div className="row-list-detail-title">
              <Translation>Parameters</Translation>
            </div>
            {parameters && Object.keys(parameters).length > 0 ? (
              <PropertyList properties={parameters} />
            ) : (
              <span className="row-list-muted">
                <Translation>None</Translation>
              </span>
            )}
          </div>
          <div className="op-panel">
            <div className="row-list-detail-title">
              <Translation>History</Translation>
            </div>
            <History op={op} />
          </div>
        </div>
      </div>
    </>
  );
};

const Acting = ({ op, on, reload }: { op: Operation; on?: On; reload: () => Promise<void> }) => {
  const { acts, failure, onRestart, onSkip, dialogs } = useActing(op, reload);
  return (
    <>
      <Refused failure={failure} />
      <OperationView op={op} on={on} acts={acts} onRestart={onRestart} onSkip={onSkip} onDue={reload} />
      {dialogs}
    </>
  );
};

type DetailProps = { match: { params: { appName?: string; operationEnv: string; operationName: string } } };

const Polling = ({ on, env, name }: { on?: On; env: string; name: string }) => {
  const { operations } = useCapabilities();
  const { data, failure, reload } = usePolled(operations ? `${keyOf(on)}/${env}/${name}` : undefined, {
    load: () => getOperation(env, name, on),
    every: refreshEvery,
    going,
    gone: lost,
  });
  if (operations === false) {
    return <Unavailable />;
  }
  const from = isPlaced(on) ? { on } : { appName: on };
  const moved = movedTo({ ...from, operationEnv: env, operationName: name }, failure);
  if (moved) {
    return <Redirect to={moved} />;
  }
  if (!data) {
    return failure ? <Unread failure={failure} onRetry={reload} /> : <Loading visible className="op-loading" />;
  }
  return (
    <div className="op-detail">
      <OutOfDate failure={failure} />
      <Acting op={data} on={on} reload={reload} />
    </div>
  );
};

// OperationDetail is an Operation's page, kept up to date until the Operation is over. What is open on it is its own.
export const OperationDetail = (props: DetailProps) => {
  const { appName, operationEnv, operationName } = props.match.params;
  return (
    <Polling key={`${appName}/${operationEnv}/${operationName}`} on={appName} env={operationEnv} name={operationName} />
  );
};

// PlacedOperation is the page of an Operation on a cluster, on a pool or on shared infrastructure.
export const PlacedOperation = ({ on, name }: { on: Placed; name: string }) => (
  <Polling key={`${keyOf(on)}/${name}`} on={on} env="" name={name} />
);
