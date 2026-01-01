import { expect } from 'chai';

import { chainOf } from '../model';
import { childAt, nested, nestedSpec, passedOver, toCome, waitingStep, writtenStep } from '../nesting';
import type { Blueprint, Rollout, RolloutChild } from '../types';

const roll = { name: 'all', type: 'anything' };
const child = (name: string, step: string, blueprint: string): RolloutChild => ({
  name,
  step,
  blueprint,
  revision: `${blueprint}-v1.0.0`,
  phase: 'Progressing',
});
const rollout = (more: Partial<Rollout['status']>, rest: Partial<Rollout> = {}): Rollout => {
  const full = (c: RolloutChild): Rollout => ({
    metadata: { name: c.name },
    spec: { targetBlueprint: { name: c.blueprint } },
    status: { steps: [roll], parent: { name: 'r', step: c.step } },
  });
  return {
    metadata: { name: 'r' },
    spec: {},
    status: more,
    childRollouts: (more.children || []).map(full),
    ...rest,
  };
};

// shape is what the graph draws: each step by its id, and what is in it.
type Shape = string | [string, Shape[]];
const shape = (steps: any[]): Shape[] =>
  steps.map((s) => (s.type === 'step-group' || s.loop ? [s.id, shape(s.subSteps || [])] : s.id));

describe('a rollout of rollouts', () => {
  it('is drawn from the rollouts it started, whatever the type of the step', () => {
    const r = rollout({
      steps: [
        { name: 'data', type: 'my-own-step' },
        { name: 'llm', type: 'start-cluster-rollout' },
      ],
      children: [child('r-data', 'data', 'data')],
    });
    expect(shape(nested(r))).to.eql([['r-data', ['r-data/all']], 'llm']);
  });

  it('has a group of rollouts for a step that started several, in the order they started', () => {
    const r = rollout({
      steps: [{ name: 'tiers', type: 'x' }],
      children: [child('r-canary', 'tiers', 'llm'), child('r-prod', 'tiers', 'llm')],
    });
    expect(shape(nested(r))).to.eql([
      [
        'tiers',
        [
          ['r-canary', ['r-canary/all']],
          ['r-prod', ['r-prod/all']],
        ],
      ],
    ]);
  });

  it('finds them in groups, and in the passes of a step that repeats, which is drawn as a group of those', () => {
    const r = rollout({
      steps: [
        { name: 'g', type: 'step-group', subSteps: [{ name: 'data', type: 'x' }, roll] },
        { name: 'tier', type: 'x', forEach: { mode: 'DAG' } },
        { name: 'region', type: 'x', forEach: {} },
      ],
      workflow: {
        steps: [
          { name: 'tier', type: 'x', subSteps: ['canary', 'prod'].map((n) => ({ name: `tier-${n}`, type: 'x' })) },
        ],
      },
      children: [
        child('r-data', 'data', 'data'),
        child('r-llm-canary', 'tier-canary', 'llm'),
        child('r-llm-prod', 'tier-prod', 'llm'),
      ],
    });
    const written = (nested(r)[1] as any).written;
    expect(written).to.eql({ name: 'tier', mode: 'DAG', subSteps: [] });
    expect(nestedSpec(r).some((s) => 'forEach' in s)).to.eql(false);
    expect(shape(nested(r))).to.eql([
      ['g', [['r-data', ['r-data/all']], 'all']],
      [
        'tier',
        [
          ['r-llm-canary', ['r-llm-canary/all']],
          ['r-llm-prod', ['r-llm-prod/all']],
        ],
      ],
      'region',
    ]);
  });

  it('leaves a step as it is where the steps of what it started are not known', () => {
    const r = rollout(
      { steps: [{ name: 'data', type: 'x' }], children: [child('r-data', 'data', 'data')] },
      { childRollouts: undefined }
    );
    expect(shape(nested(r))).to.eql(['r-data']);
  });

  it('knows a step of the graph by the rollout it stands for or is in, though one name begins another', () => {
    const r = rollout({ children: [child('r', 'a', 'a'), child('r-2', 'b', 'b')] });
    expect(['r', 'r/all', 'r-2', 'r-2/all', 'b'].map((id) => childAt(r, id)?.name)).to.eql([
      'r',
      'r',
      'r-2',
      'r-2',
      undefined,
    ]);
  });
});

describe('what a rollout waits for', () => {
  const at = (steps: any[]) => waitingStep(rollout({ workflow: { steps } }))?.name;
  it('is the step in a group rather than the group', () => {
    const ask = { name: 'ask', type: 'suspend', phase: 'suspending' };
    expect(
      at([{ name: 'g', type: 'step-group', phase: 'suspending', subSteps: [{ name: 'a', type: 'x' }, ask] }])
    ).to.eql('ask');
    expect(at([{ name: 'a', type: 'x', phase: 'succeeded' }, ask])).to.eql('ask');
    expect(at([{ name: 'a', type: 'x', phase: 'running' }])).to.eql(undefined);
  });
});

describe('a step as it was written', () => {
  it('is that of the loop for a pass of one', () => {
    const loop = (name: string) => ({ name, type: 'x', forEach: { mode: 'DAG' } });
    const r = rollout({ steps: [loop('tier'), loop('tier-eu'), { name: 'tier-plain', type: 'y' }] });
    const of = (name: string) => writtenStep(r, name)?.name;
    expect(of('tier-canary')).to.eql('tier');
    expect(of('tier-eu-1')).to.eql('tier-eu');
    expect(of('tier-plain')).to.eql('tier-plain');
    expect(of('other')).to.eql(undefined);
  });
});

describe('the blueprints a rollout is for', () => {
  const targets = ['data', 'llm', 'apps'].map((name) => ({ name, revision: `${name}-v1.0.0` }));

  it('are still to come until one of each was started', () => {
    const r = rollout({ targetBlueprints: targets, children: [child('x', 's', 'data')] });
    expect(toCome(r).map((b) => b.name)).to.eql(['llm', 'apps']);
    expect(toCome(rollout({}, { spec: { targetBlueprints: [{ name: 'data' }] } })).map((b) => b.name)).to.eql(['data']);
  });

  it('are not known where it does not say', () => {
    expect(toCome(rollout({ steps: [{ name: 'data', type: 'start-cluster-rollout' }] }))).to.eql([]);
  });

  it('leave a step of another one with nothing to start, and the reason', () => {
    const ran = [
      { name: 'data', type: 'x', phase: 'succeeded', message: 'over' },
      { name: 'edge', type: 'x', phase: 'succeeded', message: 'nothing started: edge is not one' },
      { name: 'later', type: 'x', phase: 'running', message: 'waiting' },
      { name: 'quiet', type: 'x', phase: 'succeeded' },
    ];
    const status = { children: [child('r-data', 'data', 'data')], workflow: { steps: ran } };
    expect(passedOver(rollout({ ...status, targetBlueprints: targets })).map((s) => s.name)).to.eql(['edge']);
    expect(passedOver(rollout(status))).to.eql([]);
  });
});

describe('the steps of a rollout of several blueprints with no strategy', () => {
  const b = (name: string, ...requires: string[]): Blueprint => ({
    metadata: { name },
    latest: `${name}-v1.0.0`,
    revisions: [
      {
        name: `${name}-v1.0.0`,
        version: 'v1.0.0',
        created: '',
        spec: { planes: [], requires: requires.map((r) => ({ name: r, blueprint: r, version: '*' })) },
      },
    ],
    clusters: [],
  });

  it('go in the order they require each other, whatever order they were picked in', () => {
    const steps = chainOf([{ b: b('apps', 'llm', 'data') }, { b: b('llm', 'data') }, { b: b('data') }]);
    expect(steps.map((s) => s.name)).to.eql(['data', 'llm', 'apps']);
    expect(steps[1].properties).to.eql({ blueprint: 'llm' });
  });
});
