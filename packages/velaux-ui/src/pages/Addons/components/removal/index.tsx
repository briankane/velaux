import React from 'react';

import type { AddonRemoval, AddonRemovalHook } from '@velaux/data';

import { Translation } from '../../../../components/Translation';
import { Card } from '../../../Operations/held';
import { ago } from '../../../Operations/model';
import { sentence } from '../../../Operations/restarts';
import { HookFirst, OpenOperation } from '../../../TenantSettings/Removal';
import './index.less';

// removalHeld is whether an addon somebody disabled is still all there.
export const removalHeld = (removal?: AddonRemoval) => !!removal && removal.state !== 'Going';

// DisableAddon is what disabling an addon takes with it, and what runs first.
export const DisableAddon = ({ name, hook }: { name: string; hook?: AddonRemovalHook }) => (
  <div className="addon-disable">
    <p>
      <Translation>
        Everything it installed goes, in every cluster. It is refused while an application still uses it.
      </Translation>
    </p>
    <HookFirst name={name} hook={hook} stays="stays installed." />
  </div>
);

const standing: Record<AddonRemoval['state'], string> = {
  Going: '',
  Waiting: 'Nothing it installed has been taken down.',
  Running: 'Nothing it installed is taken down until its Operation lets it go.',
  Failed: 'Nothing it installed has been taken down. It goes once the Operation succeeds, or somebody skips it.',
};

// AddonRemovalCard says that an addon somebody disabled waits, for what, and what there is to do about it.
export const AddonRemovalCard = ({ name, removal }: { name: string; removal: AddonRemoval }) => {
  const failed = removal.state === 'Failed';
  return (
    <div className="addon-removal">
      <Card
        tone={failed ? 'failed' : 'suspended'}
        title={
          <>
            {name}{' '}
            <Translation>{failed ? 'is being removed, and its Operation failed' : 'is being removed'}</Translation>
          </>
        }
        aside={
          <>
            <Translation>Disabled</Translation> {ago(removal.deleted)}
          </>
        }
        actions={removal.operation && removal.canOpen && <OpenOperation removal={removal} button />}
      >
        <p>
          <Translation>{standing[removal.state]}</Translation>
          {removal.reason && ` ${sentence(removal.reason)}.`}
          {failed && !removal.canOpen && (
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
