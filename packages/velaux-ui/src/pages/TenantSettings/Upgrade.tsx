import { Button } from '@alifd/next';
import React from 'react';

import type { TenantUpgrade, UpgradeHook } from '../../api/tenantSettings';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { Card } from '../Operations/held';
import { ago } from '../Operations/model';
import { sentence } from '../Operations/restarts';
import { nextStep, OpenOperation } from './Removal';
import '../Operations/index.less';

const say = (text: string, up: TenantUpgrade, name = '') =>
  i18n.t(text, { name, from: up.from, to: up.to || i18n.t('a later version') }).toString();

const failed = (up: TenantUpgrade) => up.state === 'Failed';

// restartable is whether the person can only ask for a restart from here, as they may not open the Operation.
const restartable = (up: TenantUpgrade) => failed(up) && !!up.canRestart && !up.canOpen;

const Restart = ({ onRestart, text }: { onRestart: () => void; text?: boolean }) => (
  <Button text={text} type="primary" onClick={onRestart} data-action="restart-upgrade">
    <Translation>Restart</Translation>
  </Button>
);

// UpgradeBadge is how a Tenant's upgrade stands in a word.
export const UpgradeBadge = ({ upgrade }: { upgrade: TenantUpgrade }) => (
  <StatusBadge
    tone={failed(upgrade) ? 'failed' : 'suspended'}
    label={failed(upgrade) ? 'Upgrade Failed' : 'Upgrading'}
    title={upgrade.reason && sentence(upgrade.reason)}
  />
);

// UpgradeNote is how the upgrade of a row's Tenant stands, and what there is to do about it.
export const UpgradeNote = ({ upgrade, onRestart }: { upgrade: TenantUpgrade; onRestart: () => void }) => (
  <>
    <UpgradeBadge upgrade={upgrade} />
    <div className="tenant-hint tenant-removal">
      <span>
        {upgrade.reason ? (
          sentence(upgrade.reason)
        ) : (
          <Translation>{failed(upgrade) ? nextStep(upgrade) : 'It waits for its Operation.'}</Translation>
        )}
      </span>
      <OpenOperation removal={upgrade} />
      {restartable(upgrade) && <Restart text onRestart={onRestart} />}
    </div>
  </>
);

const standing: Record<TenantUpgrade['state'], string> = {
  Waiting: 'It stays at {{from}} for now.',
  Running: 'It stays at {{from}} until its Operation lets the upgrade go.',
  Failed: 'It moves to {{to}} once the Operation succeeds, or somebody skips it.',
};

// UpgradeBanner says on a Tenant's own page that what the Platform sets up for it is to move to a later version.
export const UpgradeBanner = (props: { alias: string; upgrade: TenantUpgrade; onRestart: () => void }) => {
  const { alias, upgrade } = props;
  const open = !!upgrade.operation && upgrade.canOpen;
  return (
    <div className="tenant-note">
      <Card
        tone={failed(upgrade) ? 'failed' : 'suspended'}
        title={say(
          failed(upgrade)
            ? '{{name}} is still at {{from}}, and its Operation failed'
            : '{{name}} is being upgraded to {{to}}',
          upgrade,
          alias
        )}
        aside={
          <>
            <Translation>Started</Translation> {ago(upgrade.started)}
          </>
        }
        actions={
          (open || restartable(upgrade)) && (
            <>
              <OpenOperation removal={upgrade} button />
              {restartable(upgrade) && <Restart onRestart={props.onRestart} />}
            </>
          )
        }
      >
        <p>
          {say(standing[upgrade.state], upgrade)}
          {upgrade.reason && ` ${sentence(upgrade.reason)}.`}
          {failed(upgrade) && !upgrade.canOpen && (
            <>
              {' '}
              <Translation>{nextStep(upgrade)}</Translation>
            </>
          )}
        </p>
      </Card>
    </div>
  );
};

// UpgradeFirst says what runs before the Tenant or the cluster called name moves to another version, and that it stays if that fails.
export const UpgradeFirst = ({ name, hook }: { name: string; hook: UpgradeHook }) => (
  <div className="op-notice tone-progressing tenant-hook">
    <strong>
      {hook.template} <Translation>runs first.</Translation>
    </strong>{' '}
    {name} <Translation>stays at</Translation> {hook.from} <Translation>until it reaches</Translation>{' '}
    <strong>{hook.step}</strong>. <Translation>If it fails, nothing changes.</Translation>
  </div>
);
