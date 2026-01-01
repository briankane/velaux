import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import { attention } from '../attention';
import { HeldBanner } from '../held';
import { blockedBy, checksOf, clusterState, heldRun, heldState } from '../model';
import type { FleetCluster } from '../types';

const cluster = (extra: Partial<FleetCluster> = {}, status: Partial<FleetCluster['status']> = {}): FleetCluster => ({
  metadata: { name: 'eu' },
  spec: { blueprintRef: { name: 'std' } },
  status: { connection: 'Connected', dispatchedRevision: 'std-v1.0.0', health: { status: 'Healthy' }, ...status },
  ...extra,
});
const deleted = (removal: Partial<NonNullable<FleetCluster['removal']>>) =>
  cluster({
    metadata: { name: 'eu', deleting: true },
    removal: { state: 'Running', deleted: '2026-12-31T00:00:00Z', ...removal },
  });
// KubeVela says Progressing of a cluster that has yet to receive a version.
const upgrading = (up: Partial<NonNullable<FleetCluster['upgrade']>>, planesHealthy = 2) =>
  cluster(
    { upgrade: { state: 'Running', from: '1.0.0', to: '2.0.0', started: '2026-12-31T00:00:00Z', ...up } },
    { health: { status: 'Progressing', planesHealthy, planesTotal: 2 } }
  );

const words = (html: string) => text(html).replace(/\|/g, ' ').replace(/\s+/g, ' ');
const banner = (c: FleetCluster, showing?: string) => markup(React.createElement(HeldBanner, { c, showing }));
const issues = (c: FleetCluster) => attention({ clusters: [c], shared: [], pools: [], rollouts: [] });

describe('a cluster that waits for an Operation', () => {
  it('says nothing where it waits for none', () => {
    expect(banner(cluster())).to.eql('');
    expect(banner(deleted({ state: 'Going' }))).to.eql('');
    expect(heldState(cluster())).to.eql(undefined);
  });

  it('is unchanged until the Operation that removes it lets it go', () => {
    const c = deleted({ operation: 'remove-eu-1' });
    expect(words(banner(c)))
      .to.contain('eu is being removed')
      .and.contain('It stays as it is until its Operation lets it go.');
    expect(banner(c)).to.contain('/clusters/eu/operations/remove-eu-1');
    expect(clusterState(c)).to.eql({ tone: 'suspended', label: 'Removing' });
    expect(issues(c)).to.eql([]);
  });

  it('is going once that let it go, whatever its health last said', () => {
    expect(clusterState(deleted({ state: 'Going' }))).to.eql({ tone: 'progressing', label: 'Removing' });
    const health = { status: 'Degraded', message: 'deletion blocked: waits for Operation vela-system/remove-eu-1' };
    const c = cluster({ metadata: { name: 'eu', deleting: true }, removal: { state: 'Going', deleted: '' } }, {
      health,
      conditions: [{ type: 'RemovalHeld', status: 'True' }],
    } as any);
    expect(blockedBy(c)).to.eql(undefined);
    expect(blockedBy(cluster({ metadata: { name: 'eu', deleting: true } }, { health } as any))).to.eql(health.message);
    expect(blockedBy(deleted({ state: 'Running' }))).to.eql(undefined);
  });

  it('wants somebody once that failed', () => {
    const c = deleted({ state: 'Failed', operation: 'remove-eu-1' });
    expect(words(banner(c)))
      .to.contain('eu has not been removed, and its Operation failed')
      .and.contain('Restart or skip its Operation.');
    expect(clusterState(c)).to.eql({ tone: 'failed', label: 'Removal Failed' });
    expect(issues(c).map((x) => [x.tone, x.label, x.to])).to.eql([
      ['failed', 'Removal Failed', '/clusters/eu/operations/remove-eu-1'],
    ]);
  });

  it('says why no Operation could be started', () => {
    const c = deleted({ state: 'Waiting', reason: 'more than one OperationTemplate is for it' });
    expect(words(banner(c))).to.contain('More than one OperationTemplate is for it.');
    expect(issues(c).map((x) => [x.tone, x.label, x.message])).to.eql([
      ['suspended', 'Removal Waiting', 'more than one OperationTemplate is for it'],
    ]);
  });

  it('stays at its version until the upgrade is let go', () => {
    const c = upgrading({ operation: 'upgrade-eu-1' });
    expect(words(banner(c)))
      .to.contain('eu is being upgraded to 2.0.0')
      .and.contain('It stays at 1.0.0 until its Operation lets the upgrade go.');
    expect(banner(c)).to.contain('/clusters/eu/operations/upgrade-eu-1');
    expect(heldState(c)).to.eql({ tone: 'suspended', label: 'Upgrading' });
    expect(clusterState(c)).to.eql({ tone: 'healthy', label: 'Healthy' }, 'it works as before');
    expect(clusterState(upgrading({}, 1)).label).to.eql('Progressing', 'one of its planes does not');
    expect(issues(c)).to.eql([]);
  });

  it('leaves it to the page of its Operation to say so there', () => {
    const c = upgrading({ state: 'Failed', operation: 'upgrade-eu-1' });
    expect(banner(c, 'upgrade-eu-1')).to.eql('');
    expect(banner(c, 'rotate-1')).not.to.eql('');
    expect(banner(deleted({ operation: 'remove-eu-1' }), 'remove-eu-1')).to.eql('');
  });

  it('is still at its version once the upgrade failed', () => {
    const c = upgrading({ state: 'Failed', operation: 'upgrade-eu-1' });
    expect(words(banner(c)))
      .to.contain('eu is still at 1.0.0, and its Operation failed')
      .and.contain('It moves to 2.0.0 once the Operation succeeds, or somebody skips it.');
    expect(issues(c).map((x) => [x.tone, x.label, x.message, x.to])).to.eql([
      ['failed', 'Upgrade Failed', '1.0.0 → 2.0.0', '/clusters/eu/operations/upgrade-eu-1'],
    ]);
  });

  it('says what an upgrade waits for that has no Operation yet', () => {
    const c = upgrading({ state: 'Waiting', reason: 'waits for the cluster to be connected' });
    expect(words(banner(c))).to.contain('Waits for the cluster to be connected.');
    expect(issues(c).map((x) => [x.tone, x.label, x.message])).to.eql([
      ['suspended', 'Upgrade Waiting', 'waits for the cluster to be connected'],
    ]);
  });

  it('does not count waiting among the checks that passed', () => {
    const conditions = ['Connected', 'UpgradeHeld', 'RemovalHeld'].map((type) => ({ type, status: 'True' }));
    expect(checksOf(cluster({}, { conditions } as any)).map((x) => x.type)).to.eql(['Connected']);
  });
});

describe('the Operation that a cluster of a pool waits for', () => {
  it("is the platform's while that holds its removal or its upgrade", () => {
    const failed = deleted({ state: 'Failed', operation: 'remove-eu-1' });
    expect(heldRun(failed)).to.eql({
      operation: 'remove-eu-1',
      when: 'beforeRemove',
      template: 'remove-eu-1',
      result: 'Failed',
      waits: true,
    });
    expect(heldRun(upgrading({ operation: 'upgrade-eu-1' }))).to.include({ when: 'beforeUpdate', result: 'Running' });
  });

  it('is not one that has let it go, or that there is none of yet', () => {
    expect(heldRun(cluster())).to.eql(undefined);
    expect(heldRun(deleted({ state: 'Going', operation: 'remove-eu-1' }))).to.eql(undefined);
    expect(heldRun(deleted({ state: 'Waiting', reason: 'two templates' }))).to.eql(undefined);
  });
});
