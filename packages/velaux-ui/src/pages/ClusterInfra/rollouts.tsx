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
import { NewRollout } from './chain';
import {
  blueprintLink,
  clusterLink,
  isOver,
  namespaceOf,
  nested,
  nestedSpec,
  rolloutClusterState,
  rolloutLink,
  rolloutState,
  strategyLink,
  versionOf,
} from './model';
import { RolloutPlanes } from './planes';
import { Badge, Fact, FitGraph, Loaded, Section, t } from './shared';
import type { Rollout, RolloutAction, RolloutCluster } from './types';

// Progress is how many of a rollout's clusters are there, and how many failed or were put back.
const Progress = ({ r }: { r: Rollout }) => {
  const { total = 0, updated = 0, failed = 0, putBack = 0 } = r.status.counts || {};
  if (!total) {
    return <span className="row-list-muted">-</span>;
  }
  const rest = [failed && `${failed} ${t('failed')}`, putBack && `${putBack} ${t('put back')}`]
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
        {r.rollouts?.some((c) => !c.status.phase) && !isOver(r) && ` ${t('so far')}`}
        {rest && <span className="op-error"> {rest}</span>}
      </span>
    </span>
  );
};

export const RolloutTabs = (props: { active: 'rollouts' | 'strategies'; extra?: React.ReactNode }) => (
  <>
    <ListTitle title="Rollouts" subTitle="Blueprint versions on their way to clusters" extButtons={[props.extra]} />
    <PageTabs>
      <PageTab label="Rollouts" to="/cluster-rollouts" active={props.active === 'rollouts'} />
      <PageTab label="Strategies" to="/cluster-strategies" active={props.active === 'strategies'} />
    </PageTabs>
  </>
);

// strategyOf is what a rollout's steps came from.
const strategyOf = (r: Rollout) =>
  r.spec.strategyRef ? (
    <Link to={strategyLink(r.spec.strategyRef.name, r.metadata.namespace)}>{r.spec.strategyRef.name}</Link>
  ) : (
    t(r.spec.workflow ? 'Its Own Steps' : 'All at Once')
  );

// stateOf is how a rollout stands. One its parent has not started yet has no phase.
const stateOf = (r: Rollout, over = false) =>
  r.status.phase || !r.parent
    ? rolloutState(r.status.phase)
    : { tone: 'neutral' as const, label: over ? 'Not Started' : 'Waiting' };

const startedAt = (r: Rollout) => r.status.startTime || (r.parent ? undefined : r.metadata.creationTimestamp);

// RolloutRow is a rollout, or, of a rollout, one that its steps start.
const RolloutRow = ({ r, of }: { r: Rollout; of?: Rollout }) => {
  const target = r.spec.targetBlueprint;
  const name = target && of ? r.parent?.step : r.metadata.name;
  return (
    <div className={`row-list-row ${of ? 'ci-child' : ''}`} data-rollout={r.metadata.name}>
      <div className="row-list-main">
        {of && !r.status.phase ? (
          <span className="row-list-title">{name}</span>
        ) : (
          <Link className="row-list-title" to={rolloutLink(r.metadata.name, r.metadata.namespace)}>
            {name}
          </Link>
        )}
        {target ? (
          <span className="ci-stack">
            <Link to={blueprintLink(target.name, r.metadata.namespace)}>{target.name}</Link>
            <span className="row-list-type">{versionOf(r.status.targetRevision || target.revision)}</span>
          </span>
        ) : (
          <span>
            {r.rollouts?.length || 0} <Translation>in turn</Translation>
          </span>
        )}
        <span className="ci-stack">
          <span>
            <Badge state={stateOf(r, of && isOver(of))} title={r.status.message} />
          </span>
        </span>
        <Progress r={r} />
        <span>{strategyOf(r)}</span>
        <span className="op-time">
          <span>{startedAt(r) ? ago(startedAt(r)) : '-'}</span>
          {r.status.completionTime && (
            <span className="row-list-type">
              <Translation>Took</Translation> {took(r.status.startTime, r.status.completionTime)}
            </span>
          )}
        </span>
        <span>{of ? '' : person(r.spec.invoker?.user)}</span>
      </div>
    </div>
  );
};

export const ClusterRollouts = () => (
  <div>
    <RolloutTabs active="rollouts" extra={<NewRollout key="new" />} />
    <Loaded of="rollouts" load={listRollouts} going={(l) => l.rollouts.some((r) => !isOver(r))}>
      {({ rollouts }) =>
        rollouts.length ? (
          <div className="row-list ci-rollouts">
            <div className="row-list-head">
              {['Rollout', 'Blueprint', 'Status', 'Clusters Moved', 'Strategy', 'Started', 'By'].map((h) => (
                <span key={h}>
                  <Translation>{h}</Translation>
                </span>
              ))}
            </div>
            {rollouts
              .filter((r) => !r.parent)
              .map((r) => (
                <React.Fragment key={`${r.metadata.namespace}/${r.metadata.name}`}>
                  <RolloutRow r={r} />
                  {(r.rollouts || []).map((c) => (
                    <RolloutRow key={c.metadata.name} r={c} of={r} />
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
  { action: 'resume', label: 'Resume' },
  {
    action: 'terminate',
    label: 'Terminate',
    ask: 'It stops here. Clusters already moved stay on the new version.',
  },
];

const stepTitle = (r: Rollout, name: string) => r.status.steps?.find((s) => s.name === name)?.meta?.alias || name;

const ClustersOf = ({ r, clusters }: { r: Rollout; clusters: RolloutCluster[] }) => (
  <div className="row-list ci-rollout-clusters">
    <div className="row-list-head">
      {['Cluster', 'Step', 'Version', 'Status', 'Moved', 'Message'].map((h) => (
        <span key={h}>
          <Translation>{h}</Translation>
        </span>
      ))}
    </div>
    {clusters.map((c) => (
      <div className="row-list-row" key={c.name} data-cluster={c.name}>
        <div className="row-list-main">
          <Link className="row-list-title" to={clusterLink(c.name)}>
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

// Children are the rollouts that a rollout's steps start, each with its clusters once it is opened.
const Children = ({ r, picked, onPick }: { r: Rollout; picked?: string; onPick: (name?: string) => void }) => (
  <Section title="Rollouts">
    <div className="row-list ci-child-rollouts">
      <div className="row-list-head">
        {['Blueprint', 'Version', 'Status', 'Clusters Moved', 'Strategy', 'Message'].map((h) => (
          <span key={h}>
            <Translation>{h}</Translation>
          </span>
        ))}
      </div>
      {(r.rollouts || []).map((c) => {
        const from = Array.from(new Set((c.status.clusters || []).map((x) => x.from).filter(Boolean)));
        const to = versionOf(c.status.targetRevision || c.spec.targetBlueprint?.revision);
        const open = c.metadata.name === picked;
        return (
          <div className={`row-list-row ${open ? 'expanded' : ''}`} key={c.metadata.name} data-child={c.metadata.name}>
            <div className="row-list-main" onClick={() => onPick(open ? undefined : c.metadata.name)}>
              <span className="row-list-title">{c.spec.targetBlueprint?.name}</span>
              <span>{from.length === 1 ? `${versionOf(from[0])} → ${to}` : to}</span>
              <span>
                <Badge state={stateOf(c, isOver(r))} />
              </span>
              <Progress r={c} />
              <span>{strategyOf(c)}</span>
              <span className={c.status.phase === 'Failed' ? 'op-error' : 'row-list-type'}>{c.status.message}</span>
            </div>
            {open && (
              <div className="ci-child-detail">
                {c.status.clusters?.length ? (
                  <ClustersOf r={c} clusters={c.status.clusters} />
                ) : (
                  <span className="row-list-muted">
                    <Translation>Its clusters are picked when it starts.</Translation>
                  </span>
                )}
                {c.status.phase && (
                  <Link to={rolloutLink(c.metadata.name, c.metadata.namespace)}>
                    <Translation>Open This Rollout</Translation>
                  </Link>
                )}
              </div>
            )}
          </div>
        );
      })}
    </div>
  </Section>
);

// marksOf is how many clusters of a step, or of the rollout it starts, are there.
const marksOf = (r: Rollout, x: WorkflowStepStatus) => {
  const inside = r.rollouts?.find((c) => c.parent?.step === x.name || x.id?.startsWith(`${c.metadata.name}/`));
  const mine =
    inside && inside.parent?.step === x.id
      ? inside.status.clusters || []
      : ((inside || r).status.clusters || []).filter((c) => c.step === x.name);
  const there = mine.filter((c) => c.status === 'Moved' && !c.putBack).length;
  const back = mine.filter((c) => c.putBack).length;
  return mine.length ? (
    <span className="op-graph-children">
      {back
        ? `${back} ${t('put back')}`
        : `${there} ${t('of')} ${mine.length} ${t(mine.length === 1 ? 'cluster' : 'clusters')}`}
    </span>
  ) : null;
};

const RolloutView = ({ r, reload }: { r: Rollout; reload: () => void }) => {
  const [step, setStep] = useState<string>();
  const { status, spec, metadata } = r;
  const s = rolloutState(status.phase);
  const children = r.rollouts || [];
  const [child, setChild] = useState(children.find((c) => c.status.phase && !isOver(c))?.metadata.name);
  const clusters = status.clusters || [];
  const target = spec.targetBlueprint;
  const shown = step ? clusters.filter((c) => c.step === step) : clusters;
  const act = (action: RolloutAction) =>
    actOnRollout(namespaceOf(metadata), metadata.name, action)
      .then(reload)
      .catch((e: any) => Message.error(e?.Message || t('The hub refused the change')));
  const waiting = (status.workflow?.steps || []).find((x) => x.phase === 'suspending');
  return (
    <>
      <PageHeader
        breadcrumb={[
          { to: '/cluster-rollouts', title: 'Rollouts' },
          ...(r.parent ? [{ to: rolloutLink(r.parent.name, metadata.namespace), title: r.parent.name }] : []),
          { title: r.parent?.step || metadata.name },
        ]}
        title={target ? `${target.name} ${versionOf(status.targetRevision)}` : metadata.name}
        actions={actions
          .filter((a) => r.may?.includes(a.action) && !(waiting && a.action === 'resume'))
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
          ))}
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
              <Button type="primary" onClick={() => act('resume')}>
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
          <Fact label="Clusters Moved">
            <Progress r={r} />
          </Fact>
          {target ? (
            <Fact label="Blueprint">
              <Link to={blueprintLink(target.name, metadata.namespace)}>{target.name}</Link>
            </Fact>
          ) : (
            <Fact label="Rollouts Done">
              {children.filter((c) => c.status.phase === 'Succeeded').length} <Translation>of</Translation>{' '}
              {children.length}
            </Fact>
          )}
          {r.parent && (
            <Fact label="Part Of">
              <Link to={rolloutLink(r.parent.name, metadata.namespace)}>{r.parent.name}</Link>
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
                groupLabel={children.length ? 'Rollout' : undefined}
                selectGroups={!!children.length}
                mode="StepByStep"
                zoom={zoom}
                selected={children.find((c) => c.metadata.name === child)?.parent?.step || step}
                badge={(x) => (x.phase === 'suspending' ? { ...stepStatus(x), tone: 'suspended' } : stepStatus(x))}
                marks={(x) => marksOf(r, x)}
                onNodeClick={(x) => {
                  // In a rollout of rollouts, a step stands for the one it starts, or is in.
                  const at = children.find((c) => c.parent?.step === x.name || x.id?.startsWith(`${c.metadata.name}/`));
                  at ? setChild(at.metadata.name) : setStep(x.name === step ? undefined : x.name);
                }}
              />
            )}
          </FitGraph>
        </div>
      </Section>
      {children.length ? (
        <Children r={r} picked={child} onPick={setChild} />
      ) : (
        <>
          <RolloutPlanes r={r} />
          <Section
            title="Clusters"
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
                <Translation>This step moves no clusters.</Translation>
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
