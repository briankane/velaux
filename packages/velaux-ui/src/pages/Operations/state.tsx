import { Button } from '@alifd/next';
import React from 'react';

import type { Placed } from '../../api/clusterInfra';
import Empty from '../../components/Empty';
import { Translation } from '../../components/Translation';
import type { Failure } from '../../utils/polling';

// notExist is the server's code for an Operation that is not there, or that the person may not see.
const notExist = 33001;

const forbidden = 403;

// noApplication is the server's code for an application that is not there.
const noApplication = 10012;

// lost is whether a failure means the person has nothing to see here, whatever they saw before.
export const lost = (f: Failure) => f.code === notExist || f.code === forbidden;

// noCluster is the server's code for a cluster that is not there.
const noCluster = 34001;

// movedTo is where to look for an Operation that is not under its application, or whose application or cluster has gone: the
// removal of one outlives it.
export const movedTo = (
  at: { appName?: string; on?: Placed; operationEnv: string; operationName: string },
  f?: Failure
) =>
  (at.appName && (f?.code === noApplication || f?.code === notExist)) ||
  (at.on?.of === 'clusters' && f?.code === noCluster)
    ? `/operations/${at.operationEnv || '-'}/${at.operationName}`
    : undefined;

export const Unavailable = () => (
  <Empty
    message={<Translation>This hub doesn&apos;t run Operations. A hub admin can turn them on in KubeVela.</Translation>}
  />
);

// Unread is a page whose first read failed.
export const Unread = (props: { failure: Failure; onRetry: () => void }) =>
  props.failure.code === notExist ? (
    <Empty message={<Translation>There is no such Operation, or you may not see it</Translation>} />
  ) : props.failure.code === forbidden ? (
    <Empty message={<Translation>You don&apos;t have access to this. Ask an admin of the project.</Translation>} />
  ) : (
    <Empty
      message={
        <div className="op-empty">
          <span>{props.failure.message || <Translation>VelaUX couldn&apos;t be reached.</Translation>}</span>
          <Button onClick={props.onRetry}>
            <Translation>Try Again</Translation>
          </Button>
        </div>
      }
    />
  );

// Refused is why what was just asked for was not done.
export const Refused = (props: { failure?: Failure }) =>
  props.failure ? (
    <div className="op-line tone-failed" role="alert">
      {props.failure.message || <Translation>VelaUX couldn&apos;t be reached.</Translation>}
    </div>
  ) : null;

// OutOfDate says that what is on the page is from before the latest read failed.
export const OutOfDate = (props: { failure?: Failure }) =>
  props.failure ? (
    <div className="op-line tone-suspended" title={props.failure.message}>
      <Translation>This may be out of date. Trying again.</Translation>
    </div>
  ) : null;
