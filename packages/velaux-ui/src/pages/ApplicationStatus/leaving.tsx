import React, { useEffect, useState } from 'react';

import type { ComponentLeaving, LeavingComponent } from '@velaux/data';

import { listLeavingComponents } from '../../api/application';
import { getOperation } from '../../api/operation';
import { Translation } from '../../components/Translation';
import type { Failure } from '../../utils/polling';
import { failureOf, usePolled } from '../../utils/polling';
import { useActing } from '../Operations/acting';
import { ActButton } from '../Operations/actions';
import { Card } from '../Operations/held';
import { sentence } from '../Operations/restarts';
import { lost, Refused } from '../Operations/state';
import type { Operation } from '../Operations/types';
import { OpenOperation } from '../TenantSettings/Removal';
import '../Operations/index.less';

const placeOf = (l: { cluster: string; namespace?: string }) =>
  l.namespace ? `${l.cluster}/${l.namespace}` : l.cluster;

// together are the components that leave more than one cluster in the same way, as one.
const together = (components: LeavingComponent[]) => {
  const all = new Map<string, LeavingComponent & { places: string[] }>();
  components.forEach((c) => {
    const key = JSON.stringify([c.component, c.template, c.refused]);
    const one = all.get(key) || { ...c, places: [] };
    one.places.push(placeOf(c));
    all.set(key, one);
  });
  return Array.from(all.values());
};

// Leavers says what a deployment, or a recycling, takes out of which cluster, and what runs before it does. All of an
// application goes when it is recycled, so only what waits is worth naming then.
export const Leavers = (props: { components: LeavingComponent[]; recycling?: boolean }) => {
  const { recycling } = props;
  const waits = (c: LeavingComponent) => !!c.template || !!c.refused;
  const all = together(recycling ? props.components.filter(waits) : props.components);
  if (all.length === 0) {
    return null;
  }
  return (
    <div className="op-notice tone-progressing app-leavers">
      <strong>
        <Translation>{recycling ? 'These Wait for an Operation' : 'This Takes Down'}</Translation>
      </strong>
      <ul>
        {all.map((c) => (
          <li key={`${c.component}/${c.places}`}>
            <strong>{c.component}</strong> <Translation>{c.refused ? 'waits in' : 'leaves'}</Translation>{' '}
            {c.places.join(', ')}
            {c.refused && `: ${c.refused}`}
            {c.template && (
              <>
                {' '}
                <Translation>once</Translation> <strong>{c.template}</strong> <Translation>reaches</Translation>{' '}
                <strong>{c.step}</strong>
              </>
            )}
          </li>
        ))}
      </ul>
      {all.some(waits) && (
        <Translation>
          {recycling
            ? 'What they depend on stays up with them. Everything else goes at once.'
            : 'If its Operation fails, a component keeps running where it is.'}
        </Translation>
      )}
    </div>
  );
};

type Asked = { key: string; components: LeavingComponent[]; failure?: Failure };

// WhatLeaves asks KubeVela what deploying an application with workflow takes down, or recycling it where there is none.
export const WhatLeaves = (props: {
  appName: string;
  env?: string;
  workflow?: string;
  // onWaits is called where something waits for an Operation.
  onWaits?: () => void;
}) => {
  const { appName, env, workflow } = props;
  const [asked, setAsked] = useState<Asked>();
  const key = `${env}/${workflow}`;
  useEffect(() => {
    let shown = true;
    if (env) {
      listLeavingComponents({ appName, envName: env, workflowName: workflow }).then(
        ({ components }) => {
          if (shown) {
            setAsked({ key, components });
            if (components.some((c) => c.template || c.refused)) {
              props.onWaits?.();
            }
          }
        },
        (e) => shown && setAsked({ key, components: [], failure: failureOf(e) })
      );
    }
    return () => {
      shown = false;
    };
  }, [appName, key]);
  if (asked?.key !== key) {
    return null;
  }
  if (asked.failure) {
    return (
      <div className="op-notice tone-suspended app-leavers">
        <Translation>What this takes out of a cluster is not known.</Translation>{' '}
        {asked.failure.message && sentence(asked.failure.message)}
      </div>
    );
  }
  return <Leavers components={asked.components} recycling={!workflow} />;
};

const nameOf = (l: ComponentLeaving) => l.part || l.component;

const standing: Record<ComponentLeaving['state'], string> = {
  Waiting: 'It stays up there until its Operation lets it go.',
  Failed: 'It is still up there. It goes once the Operation succeeds, or somebody skips it.',
  Refused: 'It is still up there, and its Operation could not be started.',
};

// Acting are the buttons on the failed Operation of a component that leaves.
const Acting = (props: { op: Operation; reload: () => Promise<void> }) => {
  const { op } = props;
  const { acts, failure, onRestart, onSkip, dialogs } = useActing(op, props.reload);
  return (
    <>
      <ActButton op={op} acts={acts} action="restart" label="Restart" primary onClick={onRestart} />
      <ActButton op={op} acts={acts} action="skip" label="Skip" onClick={onSkip} />
      <Refused failure={failure} />
      {dialogs}
    </>
  );
};

const FailedActions = (props: { appName: string; env: string; operation: string; onChanged: () => void }) => {
  const { appName, env, operation } = props;
  const { data, reload } = usePolled(`${env}/${operation}`, {
    load: () => getOperation(env, operation, appName),
    every: 15000,
    going: () => true,
    gone: lost,
  });
  if (!data) {
    return null;
  }
  return <Acting op={data} reload={() => reload().then(props.onChanged)} />;
};

// Leaving says which components are still in a cluster only because an Operation has yet to let them go, and what there is
// to do about each.
export const Leaving = (props: {
  appName: string;
  env: string;
  leaving?: ComponentLeaving[];
  onChanged: () => void;
}) => {
  const { appName, env, leaving = [], onChanged } = props;
  return (
    <>
      {leaving.map((l) => {
        const failed = l.state === 'Failed';
        const operation = l.operation;
        // KubeVela gives the namespace every time. It tells nothing unless the component leaves another there too.
        const name = nameOf(l);
        const others = leaving.filter((o) => nameOf(o) === name && o.cluster === l.cluster);
        const place = others.length > 1 ? placeOf(l) : l.cluster;
        return (
          <Card
            key={`${name}/${placeOf(l)}`}
            tone={failed ? 'failed' : 'suspended'}
            title={
              <>
                {name} <Translation>is leaving</Translation> {place}
                {failed && <Translation>, and its Operation failed</Translation>}
              </>
            }
            aside={l.type}
            actions={
              operation && (
                <>
                  {failed && <FailedActions appName={appName} env={env} operation={operation} onChanged={onChanged} />}
                  <OpenOperation removal={{ operation, canOpen: true }} appName={appName} env={env} />
                </>
              )
            }
          >
            <p>
              <Translation>{standing[l.state]}</Translation>
              {l.state === 'Refused' && l.message && ` ${sentence(l.message)}.`}
            </p>
          </Card>
        );
      })}
    </>
  );
};
