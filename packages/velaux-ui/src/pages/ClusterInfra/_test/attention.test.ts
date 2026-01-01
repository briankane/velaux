import { expect } from 'chai';

import { attention } from '../attention';
import type { ClusterPlaneStatus, FleetCluster, Pool, RequirementStatus, Rollout, TriggerStatus } from '../types';

type Status = FleetCluster['status'];
const cluster = (name: string, status: Partial<Status> = {}, extra: Partial<FleetCluster> = {}): FleetCluster => ({
  metadata: { name },
  spec: { blueprintRef: { name: 'b' } },
  status: { connection: 'Connected', dispatchedRevision: 'b-v1.0.0', health: { status: 'Healthy' }, ...status },
  ...extra,
});
const rollout = (name: string, phase: Rollout['status']['phase'], message?: string): Rollout => ({
  metadata: { name },
  spec: {},
  status: { phase, message },
});
const pool = (members: Pool['status']['members']): Pool => ({
  metadata: { name: 'web' },
  spec: { template: { spec: {} } },
  status: { replicas: 1, readyReplicas: 0, desiredReplicas: 1, members },
});
const requirement = (revision: string): RequirementStatus => ({
  name: 'db',
  revision,
  blueprint: 'data',
  version: '^2.0',
  met: false,
});
const plane = (sources: ClusterPlaneStatus['sources']): ClusterPlaneStatus => ({
  name: 'ingress',
  phase: 'Healthy',
  sources,
});
const trigger = (extra: Partial<TriggerStatus>): TriggerStatus => ({
  plane: 'ingress',
  name: 'check',
  template: 'x',
  ...extra,
});

const issues = (all: Partial<Parameters<typeof attention>[0]>) =>
  attention({ clusters: [], shared: [], pools: [], rollouts: [], ...all });
const lines = (all: Partial<Parameters<typeof attention>[0]>) =>
  issues(all).map((x) => [x.name, x.label, x.message].filter(Boolean).join('|'));

describe('what needs attention', () => {
  it('has nothing to say of what is well, moving or not managed', () => {
    expect(
      lines({
        clusters: [
          cluster('good', { planes: [plane([{ name: 'list' }])], triggers: [trigger({})] }),
          cluster('joined', { connection: 'Disconnected' }, { unmanaged: true }),
        ],
        pools: [pool([{ name: 'web-1', phase: 'Ready' }])],
        rollouts: [rollout('r', 'Progressing'), rollout('done', 'Succeeded')],
      })
    ).to.eql([]);
  });

  it('puts the worst first, and keeps the order of those as bad as each other', () => {
    const found = issues({
      clusters: [
        cluster('ill', { health: { status: 'Degraded', message: 'no pods' } }),
        cluster('gone', {
          connection: 'Disconnected',
          conditions: [{ type: 'Connected', status: 'False', message: 'timed out' }],
        }),
      ],
      pools: [pool([{ name: 'web-1', phase: 'NotReady', message: 'no nodes' }])],
      rollouts: [rollout('waits', 'Paused', 'needs approval')],
    });
    expect(found.map((x) => `${x.name}|${x.message}`)).to.eql([
      'gone|timed out',
      'ill|no pods',
      'web|web-1: no nodes',
      'waits|needs approval',
    ]);
  });

  it('tells a requirement that was lost from one that an update waits for', () => {
    expect(lines({ clusters: [cluster('apps', { requirements: [requirement('b-v1.0.0')] })] })).to.eql([
      'apps|Requirement Not Met|data ^2.0',
    ]);
    expect(lines({ clusters: [cluster('apps', { requirements: [requirement('b-v2.0.0')] })] })).to.eql([
      'apps|Waiting|data ^2.0',
    ]);
  });

  it('names the plane of a source that could not be read, and of a trigger that failed', () => {
    const found = issues({
      clusters: [
        cluster('eu', {
          planes: [plane([{ name: 'list', message: 'not found' }])],
          triggers: [
            trigger({ history: [{ time: '', result: 'Failed', message: 'not allowed' }] }),
            trigger({
              name: 'fine-now',
              history: [
                { time: '', result: 'Started' },
                { time: '', result: 'Failed', message: 'before' },
              ],
            }),
            trigger({ name: 'broken', message: 'no such template' }),
          ],
        }),
      ],
    });
    expect(found.map((x) => `${x.label}|${x.message}|${x.to}`)).to.eql([
      'Source Not Readable|ingress/list: not found|/clusters/eu',
      'Trigger Failed|ingress/check: not allowed|/clusters/eu/triggers',
      'Trigger Failed|ingress/broken: no such template|/clusters/eu/triggers',
    ]);
  });

  it('leads to shared infrastructure as that', () => {
    const [found] = issues({
      shared: [cluster('vpc', { health: { status: 'Degraded' } }, { kind: 'SharedInfrastructure' })],
    });
    expect([found.type, found.to]).to.eql(['Shared Infrastructure', '/shared-infrastructure/vela-system/vpc']);
  });

  it('has the Operations of a pool that failed and hold a cluster', () => {
    const run = (result: 'Running' | 'Failed' | 'Refused', waits: boolean, message?: string) => ({
      when: 'beforeRemove' as const,
      template: 'drain',
      result,
      waits,
      message,
    });
    const member = (name: string, ...operations: Array<ReturnType<typeof run>>) => ({
      name,
      phase: 'Leaving' as const,
      operations,
    });
    expect(
      lines({
        pools: [
          pool([
            member('web-1', run('Failed', true, 'no answer')),
            member('web-2', run('Failed', false, 'called off')),
            member('web-3', run('Running', true)),
            member('web-4', run('Refused', true)),
          ]),
        ],
      })
    ).to.eql(['web|Operation Failed|web-1: drain: no answer', 'web|Operation Failed|web-4: drain']);
  });
});
