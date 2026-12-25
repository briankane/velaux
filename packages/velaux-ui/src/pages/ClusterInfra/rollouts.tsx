import { Button, Dialog, Message } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useState } from 'react';

import type { WorkflowStepStatus } from '@velaux/data';
import { actOnRollout, getRollout, listRollouts } from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import { PageHeader } from '../../components/PageHeader';
import { PageTab, PageTabs } from '../../components/PageTabs';
import PipelineGraph from '../../components/PipelineGraph';
import { stepStatus } from '../../components/PipelineGraph/status';
import { Translation } from '../../components/Translation';
import { locale } from '../../utils/locale';
import { ago, person, took, when } from '../Operations/model';
import {
  blueprintLink,
  isShared,
  isOver,
  namespaceOf,
  rolloutClusterState,
  rolloutLink,
  rolloutState,
  strategyLink,
  versionOf,
  placeLink,
} from './model';
import {
  childAt,
  childrenOf,
  nested,
  nestedSpec,
  parentOf,
  passedOver,
  rolloutOf,
  targetsOf,
  toCome,
  waitingStep,
  writtenStep,
} from './nesting';
import { NewRollout } from './new-rollout';
import { RolloutPlanes } from './planes';
import { SaveAsStrategy } from './save-strategy';
import { Badge, Fact, FitGraph, Loaded, Section, t, Tag } from './shared';
import type { BlueprintRef, Rollout, RolloutAction, RolloutChild, RolloutCluster, RolloutCounts } from './types';

// Progress is how many of a rollout's clusters are there, and how many failed or were put back. There are more to come
// where not every rollout it is to start has been.
export const Progress = ({ counts, more }: { counts?: RolloutCounts; more?: boolean }) => {
  const { total = 0, updated = 0, failed = 0, putBack = 0 } = counts || {};
  if (!total) {
    return <span className="row-list-muted">-</span>;
  }
  const rest = [failed && `${failed} ${t('failed')}`, putBack && `${putBack} ${t('rolled back')}`]
    .filter(Boolean)
    .join(', ');
  return (
    <span className="ci-progress">
      <span className="ci-spread-bar">
        <i className="moved" style={{ flex: updated }} />
        <i className="failed" style={{ flex: failed + putBack }} />
        <i style={{ flex: Math.max(0, total - updated - failed - putBack) }} />
      </span>
      <span>
        {updated} <Translation>of</Translation> {total}
        {more && ` ${t('so far')}`}
        {rest && <span className="op-error"> {rest}</span>}
      </span>
    </span>
  );
};

export const RolloutTabs = (props: { active: 'rollouts' | 'strategies'; extra?: React.ReactNode }) => (
  <>
    <ListTitle title="Rollouts" extButtons={[props.extra]} />
    <PageTabs>
      <PageTab label="Rollouts" to="/cluster-rollouts" active={props.active === 'rollouts'} />
      <PageTab label="Strategies" to="/cluster-strategies" active={props.active === 'strategies'} />
    </PageTabs>
  </>
);

const more = (r: Rollout) => !isOver(r) && toCome(r).length > 0;

const StrategyLink = (props: { name: string; namespace?: string }) => (
  <Link to={strategyLink(props.name, props.namespace)}>{props.name}</Link>
);

// strategyOf is what a rollout's steps came from.
const strategyOf = (r: Rollout) =>
  r.spec.strategyRef ? (
    <StrategyLink name={r.spec.strategyRef.name} namespace={r.metadata.namespace} />
  ) : (
    t(r.spec.workflow ? 'Custom Steps' : 'All at Once')
  );

const strategyOfChild = (r: Rollout, c: RolloutChild) =>
  c.strategy ? <StrategyLink name={c.strategy} namespace={r.metadata.namespace} /> : t('All at Once');

// notStarted is how a blueprint stands in a rollout that has started none of it: it waits, unless the rollout is over.
const notStarted = (r: Rollout) => ({ tone: 'neutral' as const, label: isOver(r) ? 'Not Started' : 'Waiting' });

const Ago = (props: { from?: string; to?: string }) => (
  <span className="op-time">
    <span>{props.from ? ago(props.from) : '-'}</span>
    {props.to && (
      <span className="row-list-type">
        <Translation>Took</Translation> {took(props.from, props.to)}
      </span>
    )}
  </span>
);

const BlueprintAt = (props: { name: string; revision?: string; namespace?: string }) => (
  <span className="ci-stack">
    <Link to={blueprintLink(props.name, props.namespace)}>{props.name}</Link>
    <span className="row-list-type">{versionOf(props.revision)}</span>
  </span>
);

const count = (n: number, one: string, many: string) => `${n} ${t(n === 1 ? one : many)}`;

const RolloutRow = ({ r }: { r: Rollout }) => {
  const { name, namespace, creationTimestamp } = r.metadata;
  const target = r.spec.targetBlueprint;
  const targets = targetsOf(r).length;
  return (
    <div className="row-list-row" data-rollout={name}>
      <div className="row-list-main">
        <Link className="row-list-title" to={rolloutLink(name, namespace)}>
          {name}
        </Link>
        {target ? (
          <BlueprintAt name={target.name} revision={r.status.targetRevision || target.revision} namespace={namespace} />
        ) : (
          <span>
            {targets ? count(targets, 'Blueprint', 'Blueprints') : count(childrenOf(r).length, 'Rollout', 'Rollouts')}
          </span>
        )}
        <span>
          <Badge state={rolloutState(r.status.phase)} title={r.status.message} />
        </span>
        <Progress counts={r.status.counts} more={more(r)} />
        <span>{strategyOf(r)}</span>
        <Ago from={r.status.startTime || creationTimestamp} to={r.status.completionTime} />
        <span>{person(r.spec.invoker?.user)}</span>
      </div>
    </div>
  );
};

// ChildRow is a rollout that r started.
const ChildRow = ({ r, c }: { r: Rollout; c: RolloutChild }) => (
  <div className="row-list-row ci-child" data-rollout={c.name}>
    <div className="row-list-main">
      <Link className="row-list-title" to={rolloutLink(c.name, r.metadata.namespace)}>
        {c.name}
      </Link>
      <BlueprintAt name={c.blueprint} revision={c.revision} namespace={r.metadata.namespace} />
      <span>
        <Badge state={rolloutState(c.phase)} title={c.message} />
      </span>
      <Progress counts={c.counts} />
      <span>{strategyOfChild(r, c)}</span>
      <Ago from={c.startTime} to={c.completionTime} />
      <span />
    </div>
  </div>
);

// ToComeRow is a blueprint that r is for and has started no rollout of.
const ToComeRow = ({ r, b }: { r: Rollout; b: BlueprintRef }) => (
  <div className="row-list-row ci-child" data-to-come={b.name}>
    <div className="row-list-main">
      <span className="row-list-title row-list-muted">-</span>
      <BlueprintAt name={b.name} revision={b.revision} namespace={r.metadata.namespace} />
      <span>
        <Badge state={notStarted(r)} />
      </span>
      <Progress />
      <span className="row-list-muted">-</span>
      <Ago />
      <span />
    </div>
  </div>
);

const keyOf = (r: Rollout, name = r.metadata.name) => `${r.metadata.namespace}/${name}`;

// onTheirOwn are the rollouts to list by themselves: each but those shown under the one that started them.
const onTheirOwn = (rollouts: Rollout[]) => {
  const shown = new Set(rollouts.flatMap((r) => childrenOf(r).map((c) => keyOf(r, c.name))));
  return rollouts.filter((r) => !parentOf(r) || !shown.has(keyOf(r)));
};

export const ClusterRollouts = () => (
  <div>
    <RolloutTabs active="rollouts" extra={<NewRollout key="new" />} />
    <Loaded of="rollouts" load={listRollouts} going={(l) => l.rollouts.some((r) => !isOver(r))}>
      {({ rollouts }) =>
        rollouts.length ? (
          <div className="row-list ci-rollouts">
            <div className="row-list-head">
              {['Rollout', 'Blueprint', 'Status', 'Clusters Updated', 'Strategy', 'Started', 'By'].map((h) => (
                <span key={h}>
                  <Translation>{h}</Translation>
                </span>
              ))}
            </div>
            {onTheirOwn(rollouts).map((r) => (
              <React.Fragment key={keyOf(r)}>
                <RolloutRow r={r} />
                {childrenOf(r).map((c) => (
                  <ChildRow key={c.name} r={r} c={c} />
                ))}
                {toCome(r).map((b) => (
                  <ToComeRow key={b.name} r={r} b={b} />
                ))}
              </React.Fragment>
            ))}
          </div>
        ) : (
          <Empty message={<Translation>Nothing has been rolled out yet. Start one from a blueprint.</Translation>} />
        )
      }
    </Loaded>
  </div>
);

const actions: Array<{ action: RolloutAction; label: string; ask?: string }> = [
  { action: 'pause', label: 'Pause' },
  { action: 'unpause', label: 'Resume' },
  {
    action: 'terminate',
    label: 'Terminate',
    ask: 'The rollout stops. Updated clusters stay on the new version.',
  },
];

const stepTitle = (r: Rollout, name: string) => {
  const step = writtenStep(r, name);
  return (step?.name === name && step.meta?.alias) || name;
};

const ClustersOf = ({ r, clusters }: { r: Rollout; clusters: RolloutCluster[] }) => (
  <div className="row-list ci-rollout-clusters">
    <div className="row-list-head">
      {[
        isShared(clusters) ? 'Shared Infrastructure' : 'Cluster',
        'Step',
        'Version',
        'Status',
        'Updated',
        'Message',
      ].map((h) => (
        <span key={h}>
          <Translation>{h}</Translation>
        </span>
      ))}
    </div>
    {clusters.map((c) => (
      <div className="row-list-row" key={c.name} data-cluster={c.name}>
        <div className="row-list-main">
          <Link className="row-list-title" to={placeLink(c, r.metadata.namespace)}>
            {c.name}
          </Link>
          <span>{c.step ? stepTitle(r, c.step) : '-'}</span>
          <span>{c.from ? `${versionOf(c.from)} → ${versionOf(c.to)}` : versionOf(c.to)}</span>
          <span>
            <Badge state={rolloutClusterState(c, isOver(r))} />
          </span>
          <span className="row-list-muted">{c.movedAt ? ago(c.movedAt) : '-'}</span>
          <span className={c.status === 'Failed' ? 'op-error' : 'row-list-type'}>{c.message}</span>
        </div>
      </div>
    ))}
  </div>
);

// Children are the rollouts that r started, each with its clusters once it is opened, then what it has still to start.
const Children = ({ r, picked, onPick }: { r: Rollout; picked?: string; onPick: (name?: string) => void }) => (
  <Section title="Rollouts">
    <div className="row-list ci-child-rollouts">
      <div className="row-list-head">
        {['Blueprint', 'Version', 'Step', 'Status', 'Clusters Updated', 'Strategy', 'Message'].map((h) => (
          <span key={h}>
            <Translation>{h}</Translation>
          </span>
        ))}
      </div>
      {childrenOf(r).map((c) => {
        const child = rolloutOf(r, c);
        const clusters = child?.status.clusters || [];
        const from = Array.from(new Set(clusters.map((x) => x.from).filter(Boolean)));
        const to = versionOf(c.revision);
        const open = c.name === picked;
        return (
          <div className={`row-list-row ${open ? 'expanded' : ''}`} key={c.name} data-child={c.name}>
            <div className="row-list-main" onClick={() => onPick(open ? undefined : c.name)}>
              <span className="ci-stack">
                <span className="row-list-title">{c.blueprint}</span>
                <span className="row-list-type">{c.name}</span>
              </span>
              <span>{from.length === 1 && versionOf(from[0]) !== to ? `${versionOf(from[0])} → ${to}` : to}</span>
              <span>{stepTitle(r, c.step)}</span>
              <span>
                <Badge state={rolloutState(c.phase)} />
              </span>
              <Progress counts={c.counts} />
              <span>{strategyOfChild(r, c)}</span>
              <span className={c.phase === 'Failed' ? 'op-error' : 'row-list-type'}>{c.message}</span>
            </div>
            {open && (
              <div className="ci-child-detail">
                {child && clusters.length > 0 && <ClustersOf r={child} clusters={clusters} />}
                <Link to={rolloutLink(c.name, r.metadata.namespace)}>
                  <Translation>Open This Rollout</Translation>
                </Link>
              </div>
            )}
          </div>
        );
      })}
      {toCome(r).map((b) => (
        <div className="row-list-row" key={b.name} data-to-come={b.name}>
          <div className="row-list-main">
            <span className="row-list-title">{b.name}</span>
            <span>{versionOf(b.revision)}</span>
            <span className="row-list-muted">-</span>
            <span>
              <Badge state={notStarted(r)} />
            </span>
            <Progress />
            <span className="row-list-muted">-</span>
            <span className="row-list-muted">-</span>
          </div>
        </div>
      ))}
    </div>
  </Section>
);

// marksOf is how many clusters of a step, or of the rollout it started, are there.
const marksOf = (r: Rollout, x: WorkflowStepStatus) => {
  const c = childAt(r, x.id);
  const start = c?.name === x.id ? c : undefined;
  const mine = ((c ? rolloutOf(r, c) : r)?.status.clusters || []).filter((k) => k.step === x.name);
  const total = start ? start.counts?.total || 0 : mine.length;
  const back = start ? start.counts?.putBack || 0 : mine.filter((k) => k.putBack).length;
  const there = start ? start.counts?.updated || 0 : mine.filter((k) => k.status === 'Moved' && !k.putBack).length;
  if (!start && !total) {
    return null;
  }
  return (
    <span className="op-graph-children">
      {[
        start && `${start.blueprint} ${versionOf(start.revision)}`,
        total &&
          (back
            ? `${back} ${t('rolled back')}`
            : `${there} ${t('of')} ${total} ${t(isShared(mine) ? 'updated' : total === 1 ? 'cluster' : 'clusters')}`),
      ]
        .filter(Boolean)
        .join(' · ')}
    </span>
  );
};

// badgeOf is how a step stands or, where it started a rollout, how that does.
const badgeOf = (r: Rollout, x: WorkflowStepStatus) => {
  const c = childrenOf(r).find((k) => k.name === x.id);
  return c
    ? rolloutState(c.phase)
    : x.phase === 'suspending'
    ? { ...stepStatus(x), tone: 'suspended' as const }
    : stepStatus(x);
};

const labelOf = (r: Rollout, x: WorkflowStepStatus) =>
  childrenOf(r).some((c) => c.name === x.id)
    ? { label: 'Rollout' }
    : childrenOf(r).some((c) => c.step === x.name)
    ? { label: 'Rollouts', holds: ['rollout', 'rollouts'] as [string, string] }
    : undefined;

const RolloutView = ({ r, reload }: { r: Rollout; reload: () => void }) => {
  const [step, setStep] = useState<string>();
  const { status, spec, metadata } = r;
  const s = rolloutState(status.phase);
  const children = childrenOf(r);
  const targets = targetsOf(r);
  const parent = parentOf(r);
  const startsOthers = !!(children.length || targets.length);
  const [child, setChild] = useState(children.find((c) => !c.completionTime)?.name);
  const clusters = status.clusters || [];
  const target = spec.targetBlueprint;
  const shown = step ? clusters.filter((c) => c.step === step) : clusters;
  const act = (action: RolloutAction, at?: string) =>
    actOnRollout(namespaceOf(metadata), metadata.name, action, at)
      .then(reload)
      .catch((e: any) => Message.error(e?.Message || t('Could not save the change')));
  const waiting = waitingStep(r);
  return (
    <>
      <PageHeader
        breadcrumb={[
          { to: '/cluster-rollouts', title: t('Rollouts') },
          ...(parent ? [{ to: rolloutLink(parent.name, metadata.namespace), title: parent.name }] : []),
          { title: metadata.name },
        ]}
        title={target ? `${target.name} ${versionOf(status.targetRevision)}` : metadata.name}
        actions={[
          spec.workflow && <SaveAsStrategy key="save" namespace={metadata.namespace} rollout={metadata.name} />,
          ...actions
            .filter((a) => r.may?.includes(a.action))
            .map((a) => (
              <Button
                key={a.action}
                warning={a.action === 'terminate'}
                onClick={() =>
                  a.ask
                    ? Dialog.confirm({
                        title: `${t('Terminate the Rollout')}?`,
                        content: t(a.ask),
                        locale: locale().Dialog,
                        onOk: () => act(a.action),
                      })
                    : act(a.action)
                }
              >
                <Translation>{a.label}</Translation>
              </Button>
            )),
        ]}
      >
        <Badge state={s} />
        {target && <span className="op-name">{metadata.name}</span>}
      </PageHeader>
      {waiting ? (
        <div className="op-held tone-suspended">
          <div className="op-held-head">
            <span className="op-held-title">
              <Translation>Waiting for approval at</Translation> {stepTitle(r, waiting.name)}
            </span>
            <span className="op-held-aside">{ago(waiting.firstExecuteTime)}</span>
          </div>
          <p>{waiting.message || status.message}</p>
          {r.may?.includes('resume') && (
            <div className="op-held-actions">
              <Button type="primary" onClick={() => act('resume', waiting.name)}>
                <Translation>Approve</Translation>
              </Button>
            </div>
          )}
        </div>
      ) : (
        status.message && <div className={`op-line tone-${s.tone}`}>{status.message}</div>
      )}
      <div className="environment-bar">
        <dl className="op-facts ci-facts">
          <Fact label={isShared(status.clusters || []) ? 'Infrastructure Updated' : 'Clusters Updated'}>
            <Progress counts={status.counts} more={more(r)} />
          </Fact>
          {target ? (
            <Fact label="Blueprint">
              <Link to={blueprintLink(target.name, metadata.namespace)}>{target.name}</Link>
            </Fact>
          ) : (
            <>
              {targets.length > 0 && (
                <Fact label="Blueprints">
                  {targets.map((b) => (
                    <Tag key={b.name}>
                      <Link to={blueprintLink(b.name, metadata.namespace)}>{b.name}</Link> {versionOf(b.revision)}
                    </Tag>
                  ))}
                </Fact>
              )}
              <Fact label="Rollouts Done">
                {children.filter((c) => c.phase === 'Succeeded').length} <Translation>of</Translation>{' '}
                {children.length + toCome(r).length}
                {!targets.length && !isOver(r) && ` ${t('so far')}`}
              </Fact>
            </>
          )}
          {parent && (
            <Fact label="Part Of">
              <Link to={rolloutLink(parent.name, metadata.namespace)}>{parent.name}</Link>
            </Fact>
          )}
          <Fact label="Strategy">{strategyOf(r)}</Fact>
          <Fact label="Started">
            {ago(status.startTime || metadata.creationTimestamp)} <Translation>by</Translation>{' '}
            {person(spec.invoker?.user)}
          </Fact>
          {status.completionTime && <Fact label="Took">{took(status.startTime, status.completionTime)}</Fact>}
        </dl>
      </div>
      <Section title="Steps">
        <div className="row-list">
          <FitGraph>
            {(zoom) => (
              <PipelineGraph
                name={metadata.name}
                steps={nested(r)}
                spec={nestedSpec(r)}
                groupLabel={(x) => labelOf(r, x)}
                selectGroups={!!children.length}
                mode="StepByStep"
                zoom={zoom}
                selected={child || step}
                badge={(x) => badgeOf(r, x)}
                marks={(x) => marksOf(r, x)}
                onNodeClick={(x) => {
                  const at = childAt(r, x.id);
                  at ? setChild(at.name) : setStep(x.name === step ? undefined : x.name);
                }}
              />
            )}
          </FitGraph>
        </div>
        {passedOver(r).map((x) => (
          <div className="op-line tone-neutral ci-passed-over" key={x.name}>
            <strong>{stepTitle(r, x.name)}</strong>: {x.message}
          </div>
        ))}
      </Section>
      {startsOthers ? (
        <Children r={r} picked={child} onPick={setChild} />
      ) : (
        <>
          <RolloutPlanes r={r} />
          <Section
            title={isShared(status.clusters || []) ? 'Shared Infrastructure' : 'Clusters'}
            aside={
              step && (
                <Button text type="primary" onClick={() => setStep(undefined)}>
                  {`${t('Only')} ${stepTitle(r, step)}. ${t('Show All')}`}
                </Button>
              )
            }
          >
            {shown.length ? (
              <ClustersOf r={r} clusters={shown} />
            ) : (
              <div className="ci-none">
                <Translation>No clusters</Translation>
              </div>
            )}
          </Section>
        </>
      )}
      <Section title="History">
        <div className="op-panel op-history">
          {[...(status.requests || [])].reverse().map((q, i) => (
            <div key={i}>
              <span className="row-list-muted">{when(q.time)}</span>
              <span>
                <strong>{person(q.by)}</strong>{' '}
                <Translation>
                  {q.action === 'Resume' ? (q.step ? 'approved' : 'resumed it') : 'terminated it'}
                </Translation>{' '}
                {q.step && stepTitle(r, q.step)}
              </span>
            </div>
          ))}
          <div>
            <span className="row-list-muted">{when(metadata.creationTimestamp)}</span>
            <span>
              <strong>{person(spec.invoker?.user)}</strong> <Translation>started it</Translation>
            </span>
          </div>
        </div>
      </Section>
    </>
  );
};

// ClusterRolloutDetail is one rollout: its steps, and where each cluster is.
export const ClusterRolloutDetail = (props: { match: { params: { namespace: string; name: string } } }) => {
  const { namespace, name } = props.match.params;
  return (
    <Loaded
      key={`${namespace}/${name}`}
      of={`${namespace}/${name}`}
      load={() => getRollout(namespace, name)}
      going={(r) => !isOver(r)}
    >
      {(r, reload) => <RolloutView r={r} reload={reload} />}
    </Loaded>
  );
};
