import React from 'react';

import type { AddonUpgrade, AddonUpgradeHook } from '@velaux/data';

import { Translation } from '../../../../components/Translation';
import i18n from '../../../../i18n';
import { Card } from '../../../Operations/held';
import { ago } from '../../../Operations/model';
import { sentence } from '../../../Operations/restarts';
import { OpenOperation } from '../../../TenantSettings/Removal';
import '../../../Operations/index.less';
import './index.less';

// UpgradeFirst says what runs before name moves to another version, and that it stays where it is if that fails.
export const UpgradeFirst = ({ name, hook }: { name: string; hook: AddonUpgradeHook }) => (
  <div className="op-notice tone-progressing addon-upgrade-first">
    <strong>
      {hook.template} <Translation>runs first.</Translation>
    </strong>{' '}
    {hook.to} <Translation>is not installed until it reaches</Translation> <strong>{hook.step}</strong>.{' '}
    <Translation>If it fails,</Translation> {name} <Translation>stays at</Translation> {hook.from}.
  </div>
);

const titles: Record<AddonUpgrade['state'], string> = {
  Waiting: '{{name}} is being upgraded to {{to}}',
  Running: '{{name}} is being upgraded to {{to}}',
  Failed: '{{name}} is still at {{from}}, and its Operation failed',
};

const standing: Record<AddonUpgrade['state'], string> = {
  Waiting: '{{from}} stays installed until this is sorted out.',
  Running: '{{from}} stays installed until its Operation lets the upgrade go.',
  Failed: 'It moves to {{to}} once the Operation succeeds, or somebody skips it.',
};

// AddonUpgradeCard says that an addon waits to be upgraded, for what, and what there is to do about it. cancel is the button
// that calls the upgrade off.
export const AddonUpgradeCard = (props: { name: string; upgrade: AddonUpgrade; cancel?: React.ReactNode }) => {
  const { name, upgrade } = props;
  const failed = upgrade.state === 'Failed';
  const say = (text: string) => i18n.t(text, { name, from: upgrade.from, to: upgrade.to }).toString();
  return (
    <div className="addon-upgrade">
      <Card
        tone={failed ? 'failed' : 'suspended'}
        title={say(titles[upgrade.state])}
        aside={
          <>
            <Translation>Started</Translation> {ago(upgrade.started)}
          </>
        }
        actions={
          <>
            <OpenOperation removal={upgrade} button />
            {props.cancel}
          </>
        }
      >
        <p>
          {say(standing[upgrade.state])}
          {upgrade.reason && ` ${sentence(upgrade.reason)}.`}
          {failed && !upgrade.canOpen && (
            <>
              {' '}
              <Translation>Ask a hub admin.</Translation>
            </>
          )}
        </p>
      </Card>
    </div>
  );
};
