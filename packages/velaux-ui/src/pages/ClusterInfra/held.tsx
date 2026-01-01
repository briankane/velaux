import { Link } from 'dva/router';
import React from 'react';

import { Translation } from '../../components/Translation';
import { Card } from '../Operations/held';
import { ago } from '../Operations/model';
import { sentence } from '../Operations/restarts';
import { heldOperationLink } from './model';
import { say } from './shared';
import type { FleetCluster } from './types';

const Held = (props: {
  c: FleetCluster;
  failed: boolean;
  title: string;
  verb: string;
  since: string;
  standing: string;
  reason?: string;
  operation?: string;
}) => (
  <Card
    tone={props.failed ? 'failed' : 'suspended'}
    title={props.title}
    aside={
      <>
        <Translation>{props.verb}</Translation> {ago(props.since)}
      </>
    }
    actions={
      props.operation && (
        <Link className="next-btn next-medium next-btn-primary" to={heldOperationLink(props.c, props.operation)}>
          <Translation>Open Operation</Translation>
        </Link>
      )
    }
  >
    <p>
      {props.standing}
      {props.reason && ` ${sentence(props.reason)}.`}
      {props.failed && (
        <>
          {' '}
          <Translation>Restart or skip its Operation.</Translation>
        </>
      )}
    </p>
  </Card>
);

const removing = {
  Waiting: 'It stays as it is for now.',
  Running: 'It stays as it is until its Operation lets it go.',
  Failed: 'It goes once the Operation succeeds, or somebody skips it.',
};

const upgrading = {
  Waiting: 'It stays at {{from}} for now.',
  Running: 'It stays at {{from}} until its Operation lets the upgrade go.',
  Failed: 'It moves to {{to}} once the Operation succeeds, or somebody skips it.',
};

// HeldBanner says that the removal or the upgrade of c waits, for what, and what there is to do about it. showing is the
// Operation whose page it is on, which says so itself.
export const HeldBanner = ({ c, showing }: { c: FleetCluster; showing?: string }) => {
  const name = c.alias || c.metadata.name;
  const { removal, upgrade } = c;
  if (showing && showing === (removal || upgrade)?.operation) {
    return null;
  }
  if (removal && removal.state !== 'Going') {
    const failed = removal.state === 'Failed';
    return (
      <Held
        c={c}
        failed={failed}
        title={say(failed ? '{{name}} has not been removed, and its Operation failed' : '{{name}} is being removed', {
          name,
        })}
        verb="Deleted"
        since={removal.deleted}
        standing={say(removing[removal.state], {})}
        reason={removal.reason}
        operation={removal.operation}
      />
    );
  }
  if (!upgrade || removal) {
    return null;
  }
  const failed = upgrade.state === 'Failed';
  const { from, to } = upgrade;
  return (
    <Held
      c={c}
      failed={failed}
      title={say(
        failed ? '{{name}} is still at {{from}}, and its Operation failed' : '{{name}} is being upgraded to {{to}}',
        { name, from, to }
      )}
      verb="Started"
      since={upgrade.started}
      standing={say(upgrading[upgrade.state], { from, to })}
      reason={upgrade.reason}
      operation={upgrade.operation}
    />
  );
};
