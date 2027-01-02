import { expect } from 'chai';

import {
  problemOf,
  readableSteps,
  stepsToCheck,
  suggestCondition,
  unfinished,
} from '../../components/WorkflowStudio/condition';

const steps = [
  { name: 'canary', type: 'roll-clusters', properties: { matchLabels: { tier: 'canary' }, token: 'secret' } },
  {
    name: 'the-rest',
    type: 'step-group',
    subSteps: [
      { name: 'eu', type: 'x' },
      { name: 'us', type: 'x' },
    ],
  },
  { name: 'undo', type: 'undo-rollout', if: 'failure()' },
  { name: 'tell', type: 'notification', properties: '{"name":"slack","url":"https://hook"}' },
];
const labels = (before: string, plane = false) =>
  suggestCondition(before, ['canary', 'the-rest'], plane ? variables : undefined).items.map((i) => i.label);
const variables = [
  {
    name: 'context',
    type: 'object',
    children: [{ name: 'cluster', type: 'object', children: [{ name: 'name', type: 'string' }] }],
  },
];

describe('what an if can read', () => {
  it('is the steps before it, or any other in a DAG', () => {
    expect(readableSteps(steps, 'undo')).to.deep.equal(['canary', 'the-rest', 'eu', 'us']);
    expect(readableSteps(steps, 'canary')).to.deep.equal([]);
    expect(readableSteps(steps, 'canary', 'DAG')).to.deep.equal(['the-rest', 'eu', 'us', 'undo', 'tell']);
    expect(readableSteps(steps, 'us')).to.deep.equal(['canary', 'eu']);
    expect(readableSteps(steps, 'one-being-added')).to.deep.equal(['canary', 'the-rest', 'eu', 'us', 'undo', 'tell']);
  });
});

describe('suggestCondition', () => {
  it('suggests nothing in a $( ) that is CEL, whose steps are read another way', () => {
    expect(suggestCondition('$(', ['canary']).items).deep.equal([]);
    expect(suggestCondition('$(steps.', ['canary']).items).deep.equal([]);
  });

  it('starts with always and whether each step failed', () => {
    expect(labels('')).to.deep.equal(['always', 'status', 'status.canary.failed', 'status["the-rest"].failed']);
    expect(labels('status.canary.failed || sta')).to.not.include('always');
    expect(labels('status.canary.failed || sta')).to.include('status["the-rest"].failed');
  });
  it('offers the steps after status, by index where a name has a hyphen', () => {
    const { items, replace } = suggestCondition('!status.ca', ['canary', 'the-rest']);
    expect(replace).to.equal(2);
    expect(items.map((i) => [i.insertText, i.replaceBefore])).to.deep.equal([
      ['canary', undefined],
      ['["the-rest"]', 1],
    ]);
  });
  it('offers the status of a step', () => {
    for (const before of ['status.canary.', 'status["the-rest"].', '(status.canary.fa']) {
      expect(labels(before)).to.include('failed').and.include('phase');
    }
    expect(labels('status.canary.failed.')).to.deep.equal([]);
  });
  it('offers the phases a step can be in', () => {
    expect(labels('status.canary.phase == "')).to.include('succeeded');
    expect(labels('context.x == "')).to.deep.equal([]);
  });
  it('offers what a plane reads inside $( ), with no functions, and only for a plane', () => {
    expect(labels('', true)).to.include('"$( )"');
    expect(labels('"$(', true)).to.deep.equal(['context']);
    expect(labels('"$(context.cluster.', true)).to.deep.equal(['name']);
    expect(labels('"$(')).to.deep.equal([]);
  });
});

describe('stepsToCheck', () => {
  it('says which steps wait for which', () => {
    expect(stepsToCheck([{ name: 'open', type: 'x', dependsOn: ['approve'] }])[0].dependsOn).deep.equal(['approve']);
  });

  it('keeps the if of a step written without a name', () => {
    expect(stepsToCheck([{ name: undefined as any, type: 'x', if: 'always' }])[0].if).equal('always');
  });

  it('sends what the check looks at and no other property', () => {
    expect(stepsToCheck(steps, 'undo', 'always')).to.deep.equal([
      { name: 'canary', type: 'roll-clusters' },
      {
        name: 'the-rest',
        type: 'step-group',
        subSteps: [
          { name: 'eu', type: 'x' },
          { name: 'us', type: 'x' },
        ],
      },
      { name: 'undo', type: 'undo-rollout', if: 'always' },
      { name: 'tell', type: 'notification', properties: { name: 'slack' } },
    ]);
    const added = stepsToCheck(steps, 'new', 'always');
    expect(added[added.length - 1]).to.deep.equal({ name: 'new', type: '', if: 'always' });
  });
  it('finds what is said of one step', () => {
    const problems = [{ step: 'undo', message: 'wrong' }];
    expect(problemOf(problems, 'undo')).to.equal('wrong');
    expect(problemOf(problems, 'canary')).to.equal(undefined);
  });
});

describe('unfinished', () => {
  it('is an if that stops where more has to follow', () => {
    ['status.', 'status.a.failed &&', '(', '!', 'status[', 'status.a.phase == '].forEach((v) =>
      expect(unfinished(v), v).equal(true)
    );
    ['always', 'status.a.failed', '!status.a.failed', '(true)', 'status["a"]'].forEach((v) =>
      expect(unfinished(v), v).equal(false)
    );
  });
});

describe('readableSteps in a DAG', () => {
  it('leaves out the steps that wait for it', () => {
    const steps = [
      { name: 'check' },
      { name: 'approve', dependsOn: ['check'] },
      { name: 'open', dependsOn: ['approve'], subSteps: [{ name: 'inner' }] },
      { name: 'after', dependsOn: ['open'] },
    ];
    expect(readableSteps(steps, 'approve', 'DAG')).deep.equal(['check']);
  });
});
