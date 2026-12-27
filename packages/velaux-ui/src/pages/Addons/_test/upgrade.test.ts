import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import type { AddonBaseStatus, AddonRemoval, AddonUpgrade } from '@velaux/data';

import { markup, text } from '../../../utils/_test/render';
import CardContent, { addonLabel, addonTone } from '../components/card-conten';
import { AddonUpgradeCard, UpgradeFirst } from '../components/upgrade';

const none = () => undefined;
const upgrade = (rest: Partial<AddonUpgrade> = {}): AddonUpgrade => ({
  state: 'Failed',
  from: '1.4.0',
  to: '2.1.0',
  started: new Date(Date.now() - 40 * 60 * 1000).toISOString(),
  operation: 'upgrade-kafka-1',
  ...rest,
});
const card = (u: AddonUpgrade) =>
  markup(React.createElement(AddonUpgradeCard, { name: 'kafka', upgrade: u, cancel: 'Cancel Upgrade' }));

describe('an addon whose upgrade waits', () => {
  it('leads to its Operation for whoever may read it, and says whom to ask otherwise', () => {
    const open = card(upgrade({ canOpen: true }));
    expect(open).to.contain('href="/operations/-/upgrade-kafka-1"');
    expect(text(open))
      .to.contain('kafka is still at 1.4.0, and its Operation failed|Started|40m ago')
      .and.contain('It moves to 2.1.0 once the Operation succeeds, or somebody skips it.')
      .and.contain('Cancel Upgrade')
      .and.not.contain('hub admin');
    expect(card(upgrade())).not.to.contain('href');
    expect(text(card(upgrade())))
      .to.contain('Ask a hub admin.')
      .and.contain('Cancel Upgrade');
  });

  it('says what it waits for', () => {
    expect(text(card(upgrade({ state: 'Running' }))))
      .to.contain('kafka is being upgraded to 2.1.0')
      .and.contain('1.4.0 stays installed until its Operation lets the upgrade go.')
      .and.not.contain('failed')
      .and.not.contain('hub admin');
    expect(text(card(upgrade({ state: 'Waiting', operation: undefined, reason: 'two templates are for it' }))))
      .to.contain('1.4.0 stays installed until this is sorted out.')
      .and.contain('Two templates are for it.');
  });

  it('is in the list as one that is there', () => {
    const status = (name: string, u?: AddonUpgrade): AddonBaseStatus => ({ name, phase: 'enabled', upgrade: u });
    const html = text(
      markup(
        React.createElement(CardContent, {
          addonLists: ['nats', 'valkey', 'cilium', 'kafka'].map((name) => ({ name, version: '2.1.0' })),
          enabledAddons: [
            status('valkey'),
            status('kafka', upgrade()),
            status('cilium', upgrade({ state: 'Running' })),
          ],
          removingAddons: [],
          selectTags: [],
          clickAddon: none,
        })
      )
    );
    expect(html).to.match(/kafka.*Upgrade Failed.*cilium.*Upgrading.*valkey.*Enabled.*nats.*Not enabled/);
    expect(
      [upgrade(), upgrade({ state: 'Waiting' }), undefined].map((u) => addonTone('enabled', undefined, u))
    ).to.deep.equal(['failed', 'progressing', 'healthy']);
    const failed: AddonRemoval = { state: 'Failed', deleted: '' };
    expect(addonLabel('disabling', failed, upgrade())).to.equal('Removal Failed');
  });
});

describe('choosing a version', () => {
  it('says what runs before it is installed', () => {
    const hook = { template: 'back-up-kafka', step: 'Upgrade the addon', from: '1.4.0', to: '2.1.0' };
    expect(text(markup(React.createElement(UpgradeFirst, { name: 'kafka', hook }))).replace(/\|/g, ' ')).to.match(
      /back-up-kafka\s+runs first\.\s+2\.1\.0\s+is not installed until it reaches\s+Upgrade the addon\s*\.\s+If it fails,\s+kafka\s+stays at\s+1\.4\.0/
    );
  });
});
