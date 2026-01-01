import React from 'react';

import type { ApplicationRemoval, ApplicationRemovalHook } from '@velaux/data';

import { Translation } from '../../components/Translation';
import { Card } from '../Operations/held';
import { ago } from '../Operations/model';
import { sentence } from '../Operations/restarts';
import { HookFirst, OpenOperation } from '../TenantSettings/Removal';

// RecycleApplication is what recycling an application takes with it, and what runs first.
export const RecycleApplication = (props: {
  name: string;
  fromCluster: boolean;
  hook?: ApplicationRemovalHook;
  // children is what is said of its components.
  children?: React.ReactNode;
}) => (
  <div className="tenant-delete">
    <p>
      <Translation>
        {props.fromCluster
          ? 'This application is synchronizing from cluster, recycling from this environment means this application will be deleted.'
          : 'Are you sure you want to recycle the application from this environment?'}
      </Translation>
    </p>
    <HookFirst name={props.name} hook={props.hook} stays="keeps running." />
    {props.children}
  </div>
);

const standing: Record<ApplicationRemoval['state'], string> = {
  Going: '',
  Waiting: 'Everything it runs is still up.',
  Running: 'Everything it runs stays up until its Operation lets it go.',
  Failed: 'Everything it runs is still up. It goes once the Operation succeeds, or somebody skips it.',
};

// ApplicationHeld says that an application somebody recycled waits, for what, and what there is to do about it.
export const ApplicationHeld = (props: { name: string; env: string; removal?: ApplicationRemoval }) => {
  const { name, env, removal } = props;
  if (!removal || removal.state === 'Going') {
    return null;
  }
  const failed = removal.state === 'Failed';
  return (
    <Card
      tone={failed ? 'failed' : 'suspended'}
      title={
        <>
          {name}{' '}
          <Translation>{failed ? 'is being recycled, and its Operation failed' : 'is being recycled'}</Translation>
        </>
      }
      aside={
        <>
          <Translation>Recycled</Translation> {ago(removal.deleted)}
        </>
      }
      actions={removal.operation && <OpenOperation removal={removal} appName={name} env={env} button />}
    >
      <p>
        <Translation>{standing[removal.state]}</Translation>
        {removal.reason && ` ${sentence(removal.reason)}.`}
      </p>
    </Card>
  );
};
