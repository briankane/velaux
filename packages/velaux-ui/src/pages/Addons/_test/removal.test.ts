import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import type { AddonBaseStatus, AddonRemoval } from '@velaux/data';

import { markup, text } from '../../../utils/_test/render';
import CardContent from '../components/card-conten';
import { AddonRemovalCard, DisableAddon, removalHeld } from '../components/removal';

const none = () => undefined;
const removal = (rest: Partial<AddonRemoval> = {}): AddonRemoval => ({
  state: 'Failed',
  deleted: new Date(Date.now() - 40 * 60 * 1000).toISOString(),
  operation: 'remove-kafka-1',
  ...rest,
});
const card = (r: AddonRemoval) => markup(React.createElement(AddonRemovalCard, { name: 'kafka', removal: r }));

describe('an addon that is being removed', () => {
  it('leads to its Operation for whoever may read it, and says whom to ask otherwise', () => {
    const open = card(removal({ canOpen: true }));
    expect(open).to.contain('href="/operations/-/remove-kafka-1"');
    expect(text(open))
      .to.contain('kafka|is being removed, and its Operation failed|Disabled|40m ago|Nothing it installed has been')
      .and.not.contain('hub admin');
    expect(card(removal())).not.to.contain('href');
    expect(text(card(removal()))).to.contain('Ask a hub admin.');
  });

  it('says what it waits for', () => {
    expect(text(card(removal({ state: 'Running' }))))
      .to.contain('until its Operation lets it go')
      .and.not.contain('failed')
      .and.not.contain('hub admin');
    expect(text(card(removal({ state: 'Waiting', operation: undefined, reason: 'two templates are for it' })))).to.contain(
      'Two templates are for it.'
    );
  });

  it('is held until it is let go', () => {
    expect([undefined, removal({ state: 'Going' }), removal()].map(removalHeld)).to.deep.equal([false, false, true]);
  });

  it('is in the list as one that is there, and says when its removal failed', () => {
    const addon = (name: string) => ({ name, version: '1.0.0' });
    const status = (name: string, r?: AddonRemoval): AddonBaseStatus => ({
      name,
      phase: r ? 'disabling' : 'enabled',
      removal: r,
    });
    const html = text(
      markup(
        React.createElement(CardContent, {
          addonLists: ['nats', 'cilium', 'valkey', 'kafka'].map(addon),
          enabledAddons: [status('valkey')],
          removingAddons: [status('kafka', removal()), status('cilium', removal({ state: 'Going' }))],
          selectTags: [],
          clickAddon: none,
        })
      )
    );
    const at = ['kafka', 'valkey', 'nats', 'cilium'].map((name) => html.indexOf(name));
    expect(at).to.deep.equal([...at].sort((a, b) => a - b));
    expect(html).to.match(/kafka.*Removal Failed.*valkey.*Enabled.*nats.*Not enabled.*cilium.*Disabling/);
  });
});

describe('disabling an addon', () => {
  const asked = (hook?: { template: string; step: string }) =>
    text(markup(React.createElement(DisableAddon, { name: 'kafka', hook })));

  it('says what runs first', () => {
    expect(asked({ template: 'drain-kafka', step: 'Remove the addon' })).to.contain(
      'drain-kafka|runs first.|Nothing is taken down until it reaches|Remove the addon|.|If it fails,|kafka|stays installed.'
    );
    expect(asked()).to.contain('Everything it installed goes').and.not.contain('runs first');
  });
});
