import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import type { TenantSettings, TenantUpgrade } from '../../../api/tenantSettings';
import { markup, text } from '../../../utils/_test/render';
import { underWay } from '../Removal';
import { TenantUpgradeFirst, UpgradeBadge, UpgradeBanner, UpgradeNote } from '../Upgrade';

const none = () => undefined;
const upgrade = (rest: Partial<TenantUpgrade> = {}): TenantUpgrade => ({
  state: 'Failed',
  from: '1.0.0',
  to: '2.0.0',
  started: new Date(Date.now() - 40 * 60 * 1000).toISOString(),
  operation: 'upgrade-acme-1',
  ...rest,
});
const note = (u: TenantUpgrade) => markup(React.createElement(UpgradeNote, { upgrade: u, onRestart: none }));
const banner = (u: TenantUpgrade) =>
  markup(React.createElement(UpgradeBanner, { alias: 'Acme', upgrade: u, onRestart: none }));
const link = 'href="/operations/-/upgrade-acme-1"';
const restart = 'data-action="restart-upgrade"';

describe('a Tenant that waits to be upgraded', () => {
  it('leads to its Operation for whoever may read it', () => {
    const may = upgrade({ canOpen: true, canRestart: true });
    [note(may), banner(may)].forEach((html) => expect(html).to.contain(link).and.not.contain(restart));
    expect(text(note(may))).to.equal('Upgrade Failed|Restart or skip its Operation.|Open Operation');
    expect(text(banner(may)))
      .to.contain('Acme is still at 1.0.0, and its Operation failed')
      .and.contain('40m ago')
      .and.contain('It moves to 2.0.0 once the Operation succeeds, or somebody skips it.')
      .and.not.contain('hub admin');
  });

  it('can be restarted by somebody who may not read it, and else says whom to ask', () => {
    const own = upgrade({ canRestart: true });
    [note(own), banner(own)].forEach((html) => {
      expect(html).to.contain(restart).and.not.contain('href');
      expect(text(html)).to.contain('Restart it, or ask a hub admin.');
    });
    [note(upgrade()), banner(upgrade())].forEach((html) => {
      expect(html).not.to.contain(restart);
      expect(text(html)).to.contain('Ask a hub admin.');
    });
    const refused = upgrade({ restartRefused: true });
    [note(refused), banner(refused)].forEach((html) => {
      expect(html).not.to.contain(restart);
      expect(text(html)).to.contain('It could not be restarted. Ask a hub admin.');
    });
  });

  it('says what it waits for, and where it stays until then', () => {
    const running = upgrade({ state: 'Running', canOpen: true });
    expect(text(note(running))).to.equal('Upgrading|It waits for its Operation.|Open Operation');
    expect(text(banner(running)))
      .to.contain('Acme is being upgraded to 2.0.0')
      .and.contain('It stays at 1.0.0 until its Operation lets the upgrade go.')
      .and.not.contain('failed');
    const waiting = upgrade({
      state: 'Waiting',
      operation: undefined,
      reason: 'waits for Tenant b to be upgraded first',
    });
    expect(text(note(waiting))).to.equal('Upgrading|Waits for Tenant b to be upgraded first');
    expect(text(banner(waiting))).to.contain('It stays at 1.0.0 for now. Waits for Tenant b to be upgraded first.');
    expect(markup(React.createElement(UpgradeBadge, { upgrade: waiting }))).to.contain(
      'title="Waits for Tenant b to be upgraded first"'
    );
  });

  it('can be going to a version nobody can name', () => {
    expect(text(banner(upgrade({ state: 'Running', to: undefined })))).to.contain(
      'is being upgraded to a later version'
    );
  });

  it('keeps the page up to date, as does one of its children', () => {
    const s = { children: [] } as unknown as TenantSettings;
    expect(underWay({ ...s, upgrade: upgrade() })).to.equal(true);
    expect(underWay({ ...s, children: [{ name: 'a', alias: 'A', projects: 0, upgrade: upgrade() }] })).to.equal(true);
  });

  it('is told beforehand what runs first, and that it stays if that fails', () => {
    const hook = { template: 'back-up', step: 'Move the Tenant', from: '1.0.0', to: '2.0.0' };
    expect(
      text(markup(React.createElement(TenantUpgradeFirst, { name: 'Acme', hook }))).replace(/\|/g, ' ')
    ).to.contain(
      'back-up runs first. Acme stays at 1.0.0 until it reaches Move the Tenant . If it fails, nothing changes.'
    );
  });
});
