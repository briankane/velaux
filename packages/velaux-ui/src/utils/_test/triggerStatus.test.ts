import { expect } from 'chai';

import { firingResult, observedSummary, triggerOverview, triggerState } from '../triggerStatus';

describe('triggerState', () => {
  it('reads a suspended trigger as suspended, whatever it did last', () => {
    expect(triggerState({ name: 't', suspended: true, lastResult: 'Failed' }).label).to.equal('Suspended');
  });
  it('reads the last firing', () => {
    expect(triggerState({ name: 't', lastResult: 'Succeeded' })).to.deep.equal({ label: 'Fired', tone: 'healthy' });
    expect(triggerState({ name: 't', lastResult: 'Failed', message: 'boom' }).tone).to.equal('failed');
    expect(triggerState({ name: 't', lastResult: 'Dropped' }).label).to.equal('Dropped');
  });
  it('reads a message with no firing as waiting', () => {
    expect(triggerState({ name: 't', message: 'kind not installed' })).to.deep.equal({
      label: 'Waiting',
      tone: 'progressing',
    });
  });
  it('reads a trigger that has not fired as watching', () => {
    expect(triggerState({ name: 't' }).label).to.equal('Watching');
  });
});

describe('firingResult', () => {
  it('keeps an unknown result as it is', () => {
    expect(firingResult('Odd')).to.deep.equal({ label: 'Odd', tone: 'neutral' });
  });
});

describe('observedSummary', () => {
  it('prefers the version, then the tag, then the short commit', () => {
    expect(observedSummary({ chart: 'redis', version: '1.1.0' })).to.equal('1.1.0');
    expect(observedSummary({ tag: 'v2', digest: 'sha256:x' })).to.equal('v2');
    expect(observedSummary({ ref: 'main', commit: '0123456789ab' })).to.equal('0123456');
    expect(observedSummary(undefined)).to.equal(undefined);
  });
});

describe('triggerOverview', () => {
  const statuses = [
    {
      envName: 'dev',
      status: { triggers: [{ name: 'rotate', lastFired: '2026-12-20T10:00:00Z', lastResult: 'Failed' }] },
    },
    {
      envName: 'prod',
      status: { triggers: [{ name: 'rotate', lastFired: '2026-12-20T11:00:00Z', lastResult: 'Succeeded' }] },
    },
    { envName: 'qa' },
  ];
  it('takes the latest firing in any environment and names those failing', () => {
    expect(triggerOverview(['rotate', 'nightly'], statuses)).to.deep.equal([
      { name: 'rotate', lastFired: '2026-12-20T11:00:00Z', lastResult: 'Succeeded', lastEnv: 'prod', failing: ['dev'] },
      { name: 'nightly', failing: [] },
    ]);
  });
});
