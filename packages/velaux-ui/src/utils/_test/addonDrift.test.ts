import { expect } from 'chai';

import { scenarioName, triggerText } from '../addonDrift';

describe('triggerText', () => {
  it('names the drawer action for an addon VelaUX or the CLI installed', () => {
    expect(triggerText({ kind: 'AddonUpgrade' })).to.equal('Upgrade');
    expect(triggerText({ kind: 'AddonEnableChangedParameters' })).to.equal('Saving changed properties');
  });
  it('names the owning application', () => {
    const application = { namespace: 'team-a', name: 'platform' };
    expect(triggerText({ kind: 'ComponentChange', application })).to.equal(
      'A change to the addon component of team-a/platform'
    );
    expect(triggerText({ kind: 'ApplicationRestart', application })).to.equal('A workflow restart of team-a/platform');
    expect(triggerText({ kind: 'DefinitionChange', application })).to.equal(
      'A definition change, as team-a/platform auto-updates'
    );
  });
  it('shows an unknown kind as it is', () => {
    expect(triggerText({ kind: 'Something' })).to.equal('Something');
  });
});

describe('scenarioName', () => {
  const scenarios = { gateway: { label: 'if the cluster serves the Gateway API', hidden: true }, bare: {} };
  it('uses the label metadata.cue gives', () => {
    expect(scenarioName('gateway', scenarios)).to.equal('if the cluster serves the Gateway API');
  });
  it('falls back to the key', () => {
    expect(scenarioName('bare', scenarios)).to.equal('bare');
    expect(scenarioName('missing', undefined)).to.equal('missing');
  });
});
