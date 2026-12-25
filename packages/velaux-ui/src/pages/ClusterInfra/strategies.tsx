import { Button, Dialog, Field, Form, Input, Message, Select } from '@alifd/next';
import { connect } from 'dva';
import { Link, Redirect, routerRedux } from 'dva/router';
import _ from 'lodash';
import React, { useEffect, useState } from 'react';
import type { Dispatch } from 'redux';

import type { DefinitionBase, WorkflowStep } from '@velaux/data';
import {
  createStrategy,
  getStrategy,
  listRolloutStepTypes,
  listStrategies,
  startRollout,
  updateStrategy,
} from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { PageHeader } from '../../components/PageHeader';
import { Translation } from '../../components/Translation';
import { WorkflowPrompt } from '../../components/WorkflowPrompt';
import WorkflowStudio from '../../components/WorkflowStudio';
import { confirmOrderedSave } from '../../components/WorkflowStudio/confirm';
import { WorkflowYAML } from '../../components/WorkflowYAML';
import { WorkflowContext } from '../../context';
import { checkName } from '../../utils/common';
import { locale } from '../../utils/locale';
import { ago } from '../Operations/model';
import { movesClusters, namespaceOf, rolloutLink, strategyLink, versionOf } from './model';
import { RolloutTabs } from './rollouts';
import { Loaded, t, Tag, unread } from './shared';
import type { RolloutDraft, Strategy, StrategyDraft } from './types';

const NewStrategy = connect()((props: { strategies: Strategy[]; onClose: () => void; dispatch?: Dispatch<any> }) => {
  const field = Field.useField();
  const [from, setFrom] = useState('');
  const next = () =>
    field.validate((error: any, values: any) => {
      if (error) {
        return;
      }
      const source = props.strategies.find((s) => s.metadata.name === from);
      const draft: StrategyDraft = {
        name: values.name,
        description: values.description,
        steps: _.cloneDeep(source?.steps || []),
      };
      props.dispatch?.(routerRedux.push({ pathname: '/cluster-strategies/new', state: draft }));
    });
  return (
    <Dialog
      v2
      visible
      width={520}
      title={t('New Strategy')}
      locale={locale().Dialog}
      onClose={props.onClose}
      onCancel={props.onClose}
      onOk={next}
      okProps={{ children: t('Next') }}
    >
      <Form labelAlign="top" className="ci-dialog" field={field}>
        <Form.Item label={t('Name')} required>
          <Input
            {...field.init('name', {
              rules: [
                { required: true, pattern: checkName, message: t('Please enter a valid name') },
                {
                  validator: (_rule: any, value: any, done: (e?: string) => void) =>
                    done(props.strategies.some((s) => s.metadata.name === value) ? t('Name is used.') : undefined),
                },
              ],
            })}
            maxLength={63}
            name="name"
          />
        </Form.Item>
        <Form.Item label={t('Description')}>
          <Input {...field.init('description')} name="description" />
        </Form.Item>
        <Form.Item label={t('Start From')}>
          <Select
            value={from}
            style={{ width: '100%' }}
            dataSource={[
              { value: '', label: t('No Steps') },
              ...props.strategies.map((s) => ({ value: s.metadata.name, label: s.metadata.name })),
            ]}
            onChange={(v: string) => setFrom(v)}
            aria-label="Start From"
          />
        </Form.Item>
      </Form>
    </Dialog>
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
              <Button type="primary" onClick={() => setAdding(true)}>
                <Translation>New Strategy</Translation>
              </Button>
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
            <Empty message={<Translation>No strategies yet. Without one, every cluster moves at once.</Translation>} />
          )}
          {adding && <NewStrategy strategies={strategies} onClose={() => setAdding(false)} />}
        </div>
      )}
    </Loaded>
  );
};

// StepsStudio edits the steps of a rollout with the workflow editor: those of a strategy, or of one rollout alone.
const StepsStudio = (props: {
  name: string;
  breadcrumb: Array<{ to?: string; title: string }>;
  title: React.ReactNode;
  description?: string;
  steps: WorkflowStep[];
  notice?: React.ReactNode;
  readOnly?: boolean;
  // fresh is steps that are saved nowhere yet, so there is something to save before any is changed.
  fresh?: boolean;
  action: string;
  onSave: (steps: WorkflowStep[]) => Promise<unknown>;
  dispatch?: Dispatch<any>;
}) => {
  const [steps, setSteps] = useState(props.steps);
  const [saved, setSaved] = useState(props.steps);
  const [fresh, setFresh] = useState(!!props.fresh);
  const [saving, setSaving] = useState(false);
  const [yaml, setYaml] = useState(false);
  const [definitions, setDefinitions] = useState<DefinitionBase[]>();
  useEffect(() => {
    listRolloutStepTypes()
      .then((r) => setDefinitions(r?.definitions || []))
      .catch(unread);
  }, []);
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
        Message.error(e?.Message || t('The hub refused the change'));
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
            {!props.readOnly && (
              <Button
                type="primary"
                loading={saving}
                disabled={!changed || !steps?.length}
                onClick={() => confirmOrderedSave(steps, 'StepByStep', 'DAG', save)}
              >
                <Translation>{props.action}</Translation>
              </Button>
            )}
          </>
        }
      >
        {changed && !fresh && <Tag>{t('Unsaved changes')}</Tag>}
        {props.readOnly && <Tag>{t('Read-only')}</Tag>}
      </PageHeader>
      {props.notice}
      {!!steps?.length && !movesClusters(steps) && (
        <div className="op-line tone-suspended">
          <Translation>No step moves any clusters. Add a roll-clusters or start-cluster-rollout step.</Translation>
        </div>
      )}
      <div className="run-layout ci-studio">
        {yaml ? (
          <WorkflowYAML name={props.name} steps={_.cloneDeep(steps)} onChange={(s) => setSteps(s || [])} />
        ) : (
          <WorkflowContext.Provider
            value={{ projectName: '', workflow: { name: props.name, steps, mode: 'StepByStep', subMode: 'DAG' } }}
          >
            <WorkflowStudio
              mode="StepByStep"
              subMode="DAG"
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

const crumbs = [
  { to: '/cluster-rollouts', title: 'Rollouts' },
  { to: '/cluster-strategies', title: 'Strategies' },
];

type StudioProps = {
  match: { params: { namespace?: string; name?: string } };
  location: { state?: unknown };
  dispatch: Dispatch<any>;
};

// ClusterStrategyStudio edits a strategy, or makes one from the draft it is opened with.
export const ClusterStrategyStudio = connect()((props: StudioProps) => {
  const { namespace, name } = props.match.params;
  if (namespace && name) {
    return (
      <Loaded key={`${namespace}/${name}`} of={`${namespace}/${name}`} load={() => getStrategy(namespace, name)}>
        {(s, reload) => (
          <StepsStudio
            name={name}
            breadcrumb={[...crumbs, { title: name }]}
            title={name}
            description={s.description}
            steps={s.steps}
            readOnly={!s.editable}
            action="Save"
            dispatch={props.dispatch}
            notice={
              !!s.running && (
                <div className="op-line tone-progressing">
                  {t(
                    s.running === 1
                      ? 'A rollout is running with this strategy. A change is for the rollouts that start after it.'
                      : 'Rollouts are running with this strategy. A change is for the rollouts that start after it.'
                  )}
                </div>
              )
            }
            onSave={(steps) =>
              updateStrategy(namespace, name, { description: s.description, steps }).then(() => {
                Message.success(t('Saved'));
                return reload();
              })
            }
          />
        )}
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
      breadcrumb={[...crumbs, { title: draft.name }]}
      title={draft.name}
      description={draft.description}
      steps={draft.steps}
      fresh
      action="Create"
      dispatch={props.dispatch}
      onSave={(steps) =>
        createStrategy({ ...draft, steps }).then(() => {
          Message.success(t('Saved'));
          props.dispatch(routerRedux.replace(strategyLink(draft.name)));
        })
      }
    />
  );
}) as unknown as React.ComponentType<any>;

// ClusterRolloutStudio edits the steps of one rollout before it starts. No strategy changes.
export const ClusterRolloutStudio = connect()((props: StudioProps) => {
  const draft = props.location.state as RolloutDraft | undefined;
  if (!draft) {
    return <Redirect to="/cluster-rollouts" />;
  }
  return (
    <StepsStudio
      name={draft.blueprint || t('New Rollout')}
      breadcrumb={[crumbs[0], { title: 'New' }]}
      title={draft.blueprint ? `${draft.blueprint} ${versionOf(draft.revision)}` : t('New Rollout')}
      steps={draft.steps}
      fresh
      action="Start Rollout"
      dispatch={props.dispatch}
      notice={
        <div className="op-line tone-progressing">
          <Translation>These steps are for this rollout only.</Translation>{' '}
          {draft.strategy && (
            <>
              <Translation>They started as a copy of</Translation> {draft.strategy}.
            </>
          )}
        </div>
      }
      onSave={(steps) =>
        startRollout({ blueprint: draft.blueprint, namespace: draft.namespace, revision: draft.revision, steps }).then(
          (r: any) => props.dispatch(routerRedux.replace(rolloutLink(r.name, namespaceOf(draft))))
        )
      }
    />
  );
}) as unknown as React.ComponentType<any>;
