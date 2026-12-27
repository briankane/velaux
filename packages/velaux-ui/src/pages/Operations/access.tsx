import { Button, Dialog, Icon, Loading, Message } from '@alifd/next';
import React, { useEffect, useRef, useState } from 'react';
import CopyToClipboard from 'react-copy-to-clipboard';
import { AiOutlineCopy } from 'react-icons/ai';

import { getAccess, grantAccess } from '../../api/operation';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import type { Failure } from '../../utils/polling';
import { failureOf, usePolled } from '../../utils/polling';
import { sentence } from './restarts';
import { Refused } from './state';
import type { Access, AccessRule, Offer } from './types';

// readEvery is how long to rest between reads while KubeVela gives the access.
const readEvery = 2000;
// askTimes is how often KubeVela is asked about the run once it has given the access, which takes a moment to count.
const askTimes = 3;

// ruleText is a rule in words: get, patch secrets.
export const ruleText = (r: AccessRule) => {
  const of = r.resources.flatMap((name) => r.apiGroups.map((group) => (group ? `${name}.${group}` : name)));
  const named = r.resourceNames?.length ? ` ${i18n.t('named')} ${r.resourceNames.join(', ')}` : '';
  return `${r.verbs.join(', ')} ${of.join(', ')}${named}`;
};

const Rules = ({ rules }: { rules: AccessRule[] }) => (
  <ul>
    {rules.map((r) => (
      <li key={ruleText(r)}>{ruleText(r)}</li>
    ))}
  </ul>
);

// Grants is what granting access does, before anybody grants it.
export const Grants = ({ access }: { access: Access }) => {
  const also = access.alsoIn || [];
  const added = access.added || [];
  return (
    <div className="op-access">
      <dl className="row-list-properties">
        <dt>
          <Translation>Account</Translation>
        </dt>
        <dd>{access.account}</dd>
        <dt>
          <Translation>Namespace</Translation>
        </dt>
        <dd>{access.namespace}</dd>
        <dt>
          <Translation>Application</Translation>
        </dt>
        <dd>{access.application}</dd>
      </dl>
      <strong>
        <Translation>The account may then do this in</Translation> {access.namespace}:
      </strong>
      <Rules rules={access.rules} />
      {also.length > 0 && access.rules.length > added.length && (
        <div className="op-help">
          <Translation>
            It has the same rules in each namespace, so these include what other Operations need.
          </Translation>
        </div>
      )}
      {also.length > 0 && added.length > 0 && (
        <div className="op-notice tone-suspended">
          <Translation>It already has access in</Translation> {also.join(', ')}.{' '}
          <Translation>These rules are new, and count there too:</Translation>
          <Rules rules={added} />
        </div>
      )}
      <div className="op-help">
        <Translation>Who may run this Operation doesn&apos;t change.</Translation>
      </div>
    </div>
  );
};

// HandOver is the change as YAML, for somebody who may make it.
export const HandOver = ({ access }: { access: Access }) => (
  <>
    <div>
      {access.why && `${sentence(access.why)}. `}
      <Translation>Give this to a hub admin:</Translation>
    </div>
    <div className="op-yaml">
      <CopyToClipboard text={access.yaml} onCopy={() => Message.success(i18n.t('Copied').toString())}>
        <Button size="small" data-action="copy-access">
          <AiOutlineCopy /> <Translation>Copy</Translation>
        </Button>
      </CopyToClipboard>
      <pre>{access.yaml}</pre>
    </div>
  </>
);

// AccessStatus is how to give the account its access, or how far that has got.
export const AccessStatus = (props: { access: Access; still: boolean; onSetUp: () => void }) => {
  const { access } = props;
  switch (access.state) {
    case 'Applying':
      return (
        <div className="op-access-going">
          <Icon type="loading" size="small" />
          <Translation>KubeVela is setting up the access.</Translation>
        </div>
      );
    case 'Ready':
      return props.still ? (
        <div>
          <Translation>
            The access is set up, but the account still can&apos;t do this. A hub admin can look at
          </Translation>{' '}
          {access.application}.
        </div>
      ) : (
        <div className="op-access-going">
          <Icon type="loading" size="small" />
          <Translation>The access is set up. Checking again.</Translation>
        </div>
      );
    case 'Failed':
      return (
        <div>
          <Translation>KubeVela couldn&apos;t set up the access. A hub admin can look at</Translation>{' '}
          {access.application}.{access.message && <div>{sentence(access.message)}</div>}
        </div>
      );
    default:
      return access.mayGrant ? (
        <Button type="primary" onClick={props.onSetUp} data-action="set-up-access">
          <Translation>Set Up Access</Translation>
        </Button>
      ) : (
        <HandOver access={access} />
      );
  }
};

const GrantDialog = (props: { access: Access; onGrant: () => Promise<void>; onClose: () => void }) => {
  const [failure, setFailure] = useState<Failure>();
  const [granting, setGranting] = useState(false);
  const grant = async () => {
    setGranting(true);
    setFailure(undefined);
    try {
      await props.onGrant();
      props.onClose();
    } catch (e) {
      setFailure(failureOf(e));
      setGranting(false);
    }
  };
  return (
    <Dialog
      v2
      visible
      width={560}
      title={<Translation>Set Up Access</Translation>}
      locale={{ ...locale().Dialog, ok: <Translation>Grant</Translation> } as any}
      okProps={{ loading: granting, disabled: granting || !props.access.mayGrant }}
      onOk={grant}
      onCancel={props.onClose}
      onClose={props.onClose}
    >
      <Refused failure={failure} />
      <Grants access={props.access} />
    </Dialog>
  );
};

// SetUpAccess gives a template's account what it lacks, or says who can. onReady is called once KubeVela has given it.
export const SetUpAccess = (props: { appName: string; offer: Offer; component?: string; onReady: () => void }) => {
  const { appName, offer, component } = props;
  const { data, failure, reload } = usePolled(`${offer.env}/${offer.id}/${component || ''}`, {
    load: () => getAccess(appName, offer.env, offer.id, component),
    every: readEvery,
    going: (a) => a.state === 'Applying',
  });
  const [open, setOpen] = useState(false);
  const [asked, setAsked] = useState(0);
  const onReady = useRef(props.onReady);
  onReady.current = props.onReady;
  const ready = data?.state === 'Ready';
  useEffect(() => {
    if (!ready || asked > askTimes) {
      return undefined;
    }
    const timer = setTimeout(() => {
      if (asked < askTimes) {
        onReady.current();
      }
      setAsked(asked + 1);
    }, asked * readEvery);
    return () => clearTimeout(timer);
  }, [ready, asked]);
  if (!data) {
    return failure ? (
      <div>
        {failure.message || <Translation>VelaUX couldn&apos;t be reached.</Translation>}{' '}
        <Button text type="primary" onClick={reload}>
          <Translation>Try Again</Translation>
        </Button>
      </div>
    ) : (
      <Loading visible size="medium" inline />
    );
  }
  const grant = async () => {
    try {
      await grantAccess(appName, offer.env, offer.id, component, data.revision);
    } finally {
      // Refused, it may be because this is no longer what is there.
      await reload();
    }
  };
  return (
    <>
      <AccessStatus access={data} still={asked > askTimes} onSetUp={() => setOpen(true)} />
      {open && <GrantDialog access={data} onGrant={grant} onClose={() => setOpen(false)} />}
    </>
  );
};
