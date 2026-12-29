import { Button, Dialog, Form, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import { Link, Redirect, routerRedux } from 'dva/router';
import _ from 'lodash';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import type { Dispatch } from 'redux';

import type { DefinitionBase, WorkflowMode, WorkflowStep } from '@velaux/data';
import {
  checkSteps,
  createStrategy,
  deleteStrategy,
  getStrategy,
  getStrategySteps,
  listClusterBlueprints,
  listRolloutStepTypes,
  listStrategies,
  startRollout,
  updateStrategy,
} from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { PageHeader } from '../../components/PageHeader';
import Permission from '../../components/Permission';
import { Translation } from '../../components/Translation';
import type { ExpressionContext } from '../../components/UISchema';
import { WorkflowPrompt } from '../../components/WorkflowPrompt';
import WorkflowStudio from '../../components/WorkflowStudio';
import type { StepProblem } from '../../components/WorkflowStudio/condition';
import { stepsToCheck } from '../../components/WorkflowStudio/condition';
import { confirmOrderedSave } from '../../components/WorkflowStudio/confirm';
import { WorkflowYAML } from '../../components/WorkflowYAML';
import { WorkflowContext } from '../../context';
import { locale } from '../../utils/locale';
import { ago } from '../Operations/model';
import { namespaceOf, refusedFor, rolloutLink, strategyLink, targeting, versionOf } from './model';
import { RolloutTabs } from './rollouts';
import { NameStrategy, SaveAsStrategy } from './save-strategy';
import { Loaded, t, Tag, unread } from './shared';
import { Breaks } from './start';
import type { RolloutDraft, Strategy, StrategyDraft } from './types';

const keyOf = (s: Strategy) => `${namespaceOf(s.metadata)}/${s.metadata.name}`;

const NewStrategy = connect()((props: { strategies: Strategy[]; onClose: () => void; dispatch?: Dispatch<any> }) => {
  const [from, setFrom] = useState('');
  // A strategy is for the blueprints of its namespace, so it goes in one that has some.
  const [namespaces, setNamespaces] = useState<string[]>([]);
  const [chosen, setChosen] = useState<string>();
  const [reading, setReading] = useState(false);
  useEffect(() => {
    listClusterBlueprints()
      .then((r) => setNamespaces(_.uniq((r?.blueprints || []).map((b) => namespaceOf(b.metadata))).sort()))
      .catch(unread);
  }, []);
  const source = props.strategies.find((s) => keyOf(s) === from);
  const namespace = source ? namespaceOf(source.metadata) : chosen || namespaces[0] || namespaceOf({});
  const next = (values: { name: string; description?: string }) => {
    setReading(true);
    (source ? getStrategySteps(namespace, source.metadata.name) : Promise.resolve({ steps: [] }))
      .then(({ steps }) => {
        const draft: StrategyDraft = { ...values, namespace, steps };
        props.dispatch?.(routerRedux.push({ pathname: '/cluster-strategies/new', state: draft }));
      })
      .catch((e) => {
        setReading(false);
        unread(e);
      });
  };
  return (
    <NameStrategy
      title="New Strategy"
      ok="Next"
      taken={props.strategies.filter((s) => namespaceOf(s.metadata) === namespace)}
      busy={reading}
      onOk={next}
      onClose={props.onClose}
    >
      <Form.Item label={t('Start From')}>
        <Select
          value={from}
          style={{ width: '100%' }}
          dataSource={[
            { value: '', label: t('No Steps') },
            ...props.strategies.map((s) => ({ value: keyOf(s), label: s.metadata.name })),
          ]}
          onChange={(v: string) => setFrom(v)}
          aria-label="Start From"
        />
      </Form.Item>
      {namespaces.length > 1 && (
        <Form.Item label={t('Namespace')}>
          <Select
            value={namespace}
            disabled={!!source}
            style={{ width: '100%' }}
            dataSource={namespaces}
            onChange={(v: string) => setChosen(v)}
            aria-label="Namespace"
          />
        </Form.Item>
      )}
    </NameStrategy>
  );
}) as unknown as (props: { strategies: Strategy[]; onClose: () => void }) => JSX.Element;

export const ClusterStrategies = () => {
  const [adding, setAdding] = useState(false);
  return (
    <Loaded of="strategies" load={listStrategies}>
      {({ strategies }) => (
        <div>
          <RolloutTabs
            active="strategies"
            extra={
              <Permission request={{ resource: 'cluster:*', action: 'update' }} project="">
                <Button type="primary" onClick={() => setAdding(true)}>
                  <Translation>New Strategy</Translation>
                </Button>
              </Permission>
            }
          />
          {strategies.length ? (
            <div className="row-list ci-strategies">
              <div className="row-list-head">
                {['Strategy', 'Steps', 'Rollouts', 'Last Used'].map((h) => (
                  <span key={h}>
                    <Translation>{h}</Translation>
                  </span>
                ))}
              </div>
              {strategies.map((s) => (
                <div className="row-list-row" key={`${s.metadata.namespace}/${s.metadata.name}`}>
                  <div className="row-list-main">
                    <span className="ci-stack">
                      <Link className="row-list-title" to={strategyLink(s.metadata.name, s.metadata.namespace)}>
                        {s.metadata.name}
                      </Link>
                      <span className="row-list-type">{s.description}</span>
                    </span>
                    <span className="ci-sequence">
                      {s.steps.map((x) => (
                        <Tag key={x.name} title={x.type}>
                          {x.alias || x.name}
                        </Tag>
                      ))}
                    </span>
                    <span>{s.rollouts || <span className="row-list-muted">-</span>}</span>
                    <span className="row-list-muted">{s.lastUsed ? ago(s.lastUsed) : '-'}</span>
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <Empty message={<Translation>No strategies yet</Translation>} />
          )}
          {adding && <NewStrategy strategies={strategies} onClose={() => setAdding(false)} />}
        </div>
      )}
    </Loaded>
  );
};

// SkippedSteps names the steps that would always be skipped, each with what is wrong with its if.
const SkippedSteps = (props: { problems: StepProblem[] }) =>
  props.problems.length ? (
    <Message type="error" title={t('These steps would always be skipped')} className="ci-skipped-steps">
      {props.problems.map((p) => (
        <div key={p.step} data-skipped={p.step}>
          <b>{p.step}</b>: {p.message}
        </div>
      ))}
    </Message>
  ) : null;

// StepsStudio edits the steps of a rollout with the workflow editor: those of a strategy, or of one rollout alone.
export const StepsStudio = (props: {
  name: string;
  breadcrumb: Array<{ to?: string; title: string }>;
  title: React.ReactNode;
  description?: string;
  steps: WorkflowStep[];
  notice?: React.ReactNode;
  readOnly?: boolean;
  // mode is how steps, and those of a group, run: one after the other unless it says.
  mode?: { steps?: WorkflowMode; subSteps?: WorkflowMode };
  // stepTypes lists what a step can be, where that is not what a rollout can run.
  stepTypes?: () => Promise<{ definitions: DefinitionBase[] }>;
  expressions?: ExpressionContext;
  tags?: React.ReactNode;
  // optional is that there may be no steps at all.
  optional?: boolean;
  // fresh is steps that are saved nowhere yet, so there is something to save before any is changed.
  fresh?: boolean;
  action: string;
  // held is that the steps can't be saved until something in the notice is agreed to.
  held?: boolean;
  // more is what else can be done with the steps as they are.
  more?: (steps: WorkflowStep[], changed: boolean) => React.ReactNode;
  onSave: (steps: WorkflowStep[]) => Promise<unknown>;
  dispatch?: Dispatch<any>;
}) => {
  const mode = props.mode?.steps || 'StepByStep';
  const subMode = props.mode?.subSteps || 'DAG';
  const [steps, setSteps] = useState(props.steps);
  const [saved, setSaved] = useState(props.steps);
  const [fresh, setFresh] = useState(!!props.fresh);
  const [saving, setSaving] = useState(false);
  const [yaml, setYaml] = useState(false);
  const [definitions, setDefinitions] = useState<DefinitionBase[]>();
  const listTypes = props.stepTypes || listRolloutStepTypes;
  useEffect(() => {
    listTypes()
      .then((r) => setDefinitions(r?.definitions || []))
      .catch(unread);
  }, [listTypes]);
  const plane = !!props.expressions;
  const filled = props.expressions?.env?.variables;
  const conditions = useMemo(
    () => ({
      filled,
      check: (of: WorkflowStep[]) => checkSteps({ plane, mode, steps: of }).then((r) => r?.problems || []),
    }),
    // What a page can read is made again each time it draws, and changes only with the page.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [plane, mode, JSON.stringify(filled)]
  );
  const [problems, setProblems] = useState<StepProblem[]>([]);
  useEffect(() => {
    if (props.readOnly) {
      return;
    }
    let left = false;
    const timer = setTimeout(() => {
      conditions
        .check(stepsToCheck(steps || []) as WorkflowStep[])
        .then((found) => !left && setProblems(found))
        .catch(() => !left && setProblems([]));
    }, 350);
    return () => {
      left = true;
      clearTimeout(timer);
    };
  }, [steps, conditions, props.readOnly]);
  const changed = !props.readOnly && (fresh || !_.isEqual(steps, saved));
  const save = () => {
    setSaving(true);
    // The prompt about unsaved changes has to be gone before onSave leaves the page.
    setFresh(false);
    setSaved(steps);
    props
      .onSave(steps)
      .catch((e: any) => {
        setFresh(!!props.fresh);
        setSaved(saved);
        return refusedFor(e) || Message.error(e?.Message || t('Could not save the change'));
      })
      .finally(() => setSaving(false));
  };
  return (
    <>
      {changed && (
        <WorkflowPrompt
          changed={changed}
          title={t('Unsaved changes')}
          content={t('Do you want to save your changes?')}
          onSave={save}
          dispatch={props.dispatch}
          onClearChanged={() => {
            setFresh(false);
            setSaved(steps);
          }}
        />
      )}
      <PageHeader
        breadcrumb={props.breadcrumb}
        title={props.title}
        description={props.description}
        actions={
          <>
            <Button.Group>
              <Button className={yaml ? 'edit-mode' : 'edit-mode active'} onClick={() => setYaml(false)}>
                <Translation>Visual</Translation>
              </Button>
              <Button
                className={yaml ? 'edit-mode active' : 'edit-mode'}
                disabled={props.readOnly}
                onClick={() => setYaml(true)}
              >
                YAML
              </Button>
            </Button.Group>
            {props.more?.(steps, changed)}
            {!props.readOnly && (
              <Button
                type="primary"
                loading={saving}
                disabled={!changed || props.held || (!steps?.length && !props.optional)}
                onClick={() => confirmOrderedSave(steps, mode, subMode, save)}
              >
                <Translation>{props.action}</Translation>
              </Button>
            )}
          </>
        }
      >
        {props.tags}
        {changed && !fresh && <Tag>{t('Unsaved changes')}</Tag>}
        {props.readOnly && <Tag>{t('Read-only')}</Tag>}
      </PageHeader>
      {props.notice}
      <SkippedSteps problems={problems} />
      <div className="run-layout ci-studio">
        {yaml ? (
          <WorkflowYAML name={props.name} steps={_.cloneDeep(steps)} onChange={(s) => setSteps(s || [])} />
        ) : (
          <WorkflowContext.Provider
            value={{
              projectName: '',
              workflow: { name: props.name, steps, mode, subMode },
              expressions: props.expressions,
              conditions,
            }}
          >
            <WorkflowStudio
              mode={mode}
              subMode={subMode}
              loops={false}
              definitions={definitions}
              steps={steps}
              readOnly={props.readOnly}
              onChange={setSteps}
            />
          </WorkflowContext.Provider>
        )}
      </div>
    </>
  );
};

const crumbs = () => [
  { to: '/cluster-rollouts', title: t('Rollouts') },
  { to: '/cluster-strategies', title: t('Strategies') },
];

type StudioProps = {
  match: { params: { namespace?: string; name?: string } };
  location: { state?: unknown };
  dispatch: Dispatch<any>;
};

const RolloutLinks = (props: { names: string[]; namespace?: string }) => (
  <>
    {props.names.map((name, i) => (
      <React.Fragment key={name}>
        {i > 0 && ', '}
        <Link to={rolloutLink(name, props.namespace)}>{name}</Link>
      </React.Fragment>
    ))}
  </>
);

// DeleteStrategy is held while a rollout that has not started is to take its steps from the strategy.
const DeleteStrategy = (props: { of: Strategy; disabled: boolean; onDeleted: () => void }) => {
  const { metadata, waiting = [], running = [] } = props.of;
  const [open, setOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const remove = () => {
    setDeleting(true);
    deleteStrategy(namespaceOf(metadata), metadata.name)
      .then(() => {
        Message.success(t('Deleted'));
        props.onDeleted();
      })
      .catch((e: any) => {
        setDeleting(false);
        Message.error(e?.Message || t('Could not save the change'));
      });
  };
  return (
    <>
      <Button warning disabled={props.disabled} onClick={() => setOpen(true)}>
        <Translation>Delete</Translation>
      </Button>
      {open && (
        <Dialog
          v2
          visible
          width={520}
          title={`${t('Delete')} ${metadata.name}?`}
          locale={locale().Dialog}
          onClose={() => setOpen(false)}
          onCancel={() => setOpen(false)}
          onOk={remove}
          okProps={{ children: t('Delete'), warning: true, loading: deleting, disabled: !!waiting.length }}
        >
          {waiting.length ? (
            <div className="op-notice tone-failed">
              <strong>
                <Translation>Used by rollouts that have not started</Translation>
              </strong>
              <div>
                <RolloutLinks names={waiting} namespace={metadata.namespace} />
              </div>
            </div>
          ) : (
            <>
              {!!running.length && (
                <p>
                  <RolloutLinks names={running} namespace={metadata.namespace} />{' '}
                  {t(running.length === 1 ? 'is running and is not affected.' : 'are running and are not affected.')}
                </p>
              )}
              <p>
                <Translation>New rollouts cannot use it.</Translation>
              </p>
            </>
          )}
        </Dialog>
      )}
    </>
  );
};

type Read = { of: Strategy; steps: WorkflowStep[]; version?: string };

// readStrategy has what the steps are set to for somebody who may edit them, and only then.
const readStrategy = async (namespace: string, name: string): Promise<Read> => {
  const of = await getStrategy(namespace, name);
  return of.editable
    ? { of, ...(await getStrategySteps(namespace, name)) }
    : { of, steps: of.steps as unknown as WorkflowStep[] };
};

const StrategyStudio = ({ read, dispatch }: { read: Read; dispatch: Dispatch<any> }) => {
  const { of } = read;
  const { name } = of.metadata;
  const namespace = namespaceOf(of.metadata);
  // version is the one the steps being edited came from, so that nobody else's change is written over.
  const version = useRef(read.version || '');
  const running = of.running?.length;
  return (
    <StepsStudio
      name={name}
      breadcrumb={[...crumbs(), { title: name }]}
      title={name}
      description={of.description}
      steps={read.steps}
      readOnly={!of.editable}
      action="Save"
      dispatch={dispatch}
      more={(_steps, changed) =>
        of.editable && (
          <DeleteStrategy
            of={of}
            disabled={changed}
            onDeleted={() => dispatch(routerRedux.replace('/cluster-strategies'))}
          />
        )
      }
      notice={
        of.editable ? (
          !!running && (
            <div className="op-line tone-progressing">
              <Translation>Changes apply to new rollouts only.</Translation>
            </div>
          )
        ) : (
          <div className="op-line tone-neutral">
            <Translation>You need edit access.</Translation>
          </div>
        )
      }
      onSave={(steps) =>
        updateStrategy(namespace, name, { description: of.description, steps, version: version.current }).then(
          (left) => {
            version.current = left.version;
            Message.success(t('Saved'));
          }
        )
      }
    />
  );
};

// ClusterStrategyStudio edits a strategy, or makes one from the draft it is opened with.
export const ClusterStrategyStudio = connect()((props: StudioProps) => {
  const { namespace, name } = props.match.params;
  if (namespace && name) {
    return (
      <Loaded
        key={`${namespace}/${name}`}
        of={`${namespace}/${name}`}
        load={() => readStrategy(namespace, name)}
        going={() => false}
      >
        {(read) => <StrategyStudio read={read} dispatch={props.dispatch} />}
      </Loaded>
    );
  }
  const draft = props.location.state as StrategyDraft | undefined;
  if (!draft?.name) {
    return <Redirect to="/cluster-strategies" />;
  }
  return (
    <StepsStudio
      name={draft.name}
      breadcrumb={[...crumbs(), { title: draft.name }]}
      title={draft.name}
      description={draft.description}
      steps={draft.steps}
      fresh
      action="Create"
      dispatch={props.dispatch}
      onSave={(steps) =>
        createStrategy({ ...draft, steps }).then((made) => {
          Message.success(t('Saved'));
          props.dispatch(routerRedux.replace(strategyLink(made.name, made.namespace)));
        })
      }
    />
  );
}) as unknown as React.ComponentType<any>;

const RolloutStudio = ({ draft, dispatch }: { draft: RolloutDraft; dispatch: Dispatch<any> }) => {
  // saved is the strategy the steps were last kept as.
  const [saved, setSaved] = useState<{ name: string; steps: WorkflowStep[] }>();
  const [refused, setRefused] = useState<string>();
  const [anyway, setAnyway] = useState(false);
  const { targets, namespace } = draft;
  const title = targets.map((b) => `${b.name} ${versionOf(b.revision)}`).join(', ');
  return (
    <StepsStudio
      name={t('New Rollout')}
      breadcrumb={[crumbs()[0], { title: t('New') }]}
      title={title}
      steps={draft.steps}
      fresh
      action="Start Rollout"
      held={!!refused && !anyway}
      dispatch={dispatch}
      more={(steps) => (
        <SaveAsStrategy namespace={namespace} steps={steps} onSaved={(name) => setSaved({ name, steps })} />
      )}
      notice={
        <>
          <div className="op-line tone-progressing">
            {saved ? (
              <>
                <Translation>Saved as strategy</Translation> {saved.name}.{' '}
                <Translation>Changes apply to this rollout only.</Translation>
              </>
            ) : (
              <>
                <Translation>Changes apply to this rollout only.</Translation>{' '}
                {draft.strategy && (
                  <>
                    <Translation>Copied from</Translation> {draft.strategy}.
                  </>
                )}
              </>
            )}
          </div>
          <Breaks refused={refused} anyway={anyway} onChange={setAnyway} />
        </>
      }
      onSave={(steps) =>
        startRollout({
          ...targeting(targets),
          namespace,
          breakRequirements: draft.breakRequirements || anyway || undefined,
          ...(saved && _.isEqual(saved.steps, steps) ? { strategy: saved.name } : { steps }),
        })
          .then((made) => dispatch(routerRedux.replace(rolloutLink(made.name, made.namespace))))
          .catch((e) => {
            setRefused(refusedFor(e));
            throw e;
          })
      }
    />
  );
};

// ClusterRolloutStudio edits the steps of one rollout before it starts. No strategy changes.
export const ClusterRolloutStudio = connect()(({ location, dispatch }: StudioProps) => {
  const draft = location.state as RolloutDraft | undefined;
  return draft?.targets?.length ? (
    <RolloutStudio draft={draft} dispatch={dispatch} />
  ) : (
    <Redirect to="/cluster-rollouts" />
  );
}) as unknown as React.ComponentType<any>;
