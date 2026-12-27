import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import { History } from '../detail';
import { mayGo, Verdict } from '../restart';
import type { Choice } from '../restarts';
import { clusterChoices, firstChoice, messageOf, needsApproval, partsOf, requestOf, stepsToRestart } from '../restarts';
import type { Operation, OperationWorkflow, RestartCheck, StepStatus } from '../types';
import { operation } from './operation';

const ran = (name: string, phase = 'succeeded', subSteps?: StepStatus[]): StepStatus => ({
  name,
  type: 'x',
  phase,
  subSteps,
});
const template = [
  { name: 'dump', type: 'x', meta: { alias: 'Dump it' } },
  {
    name: 'save',
    type: 'step-group',
    forEach: {},
    subSteps: [
      { name: 'read', type: 'x', meta: { alias: 'Read' } },
      { name: 'check', type: 'x', meta: { alias: 'Check' } },
    ],
  },
  { name: 'tell', type: 'x' },
];
const on = (cluster: string, status: string, steps: StepStatus[], more: Partial<OperationWorkflow> = {}) => ({
  cluster,
  status,
  steps,
  ...more,
});
const passes = [ran('save-0-read'), ran('save-0-check'), ran('save-1-read', 'failed'), ran('save-1-check', 'skipped')];
const loops = {
  eu: {
    save: {
      mode: 'StepByStep',
      items: ['orders', 'users'],
      iterations: { 'save-0-read': 0, 'save-0-check': 0, 'save-1-read': 1, 'save-1-check': 1 },
    },
  },
};
const failed = operation({
  template,
  loops,
  workflows: [on('eu', 'failed', [ran('dump'), ran('save', 'failed', passes), ran('tell', 'skipped')])],
  status: { phase: 'Failed' },
} as any);

describe('a restart', () => {
  const choice = (c: Partial<Choice>): Choice => ({
    scope: 'all',
    cluster: '',
    step: 'dump',
    part: '',
    refresh: false,
    sure: false,
    ...c,
  });
  const cases: Array<[string, Partial<Choice>, object]> = [
    ['everything', {}, {}],
    ['only what failed', { scope: 'failed' }, { failedOnly: true }],
    ['from a step onward', { scope: 'step' }, { step: 'dump' }],
    ['just one step', { scope: 'only' }, { step: 'dump', only: true }],
    ['one item of a loop', { scope: 'only', step: 'save', part: 'save-1-read' }, { step: 'save-1-read', only: true }],
    ['from one item onward', { scope: 'step', step: 'save', part: 'save-1-read' }, { step: 'save-1-read' }],
    ['one cluster', { cluster: 'eu' }, { cluster: 'eu' }],
    ['with its sources read again', { refresh: true }, { refreshInputs: true }],
    ['forced, once they are sure', { scope: 'step', sure: true }, { step: 'dump', force: true }],
    [
      'a step left over from another choice',
      { scope: 'failed', step: 'save', part: 'save-1-read' },
      { failedOnly: true },
    ],
  ];
  cases.forEach(([name, c, want]) => it(`asks for ${name}`, () => expect(requestOf(choice(c))).to.deep.equal(want)));
});

describe('what a restart starts as', () => {
  const first = (op: Operation) => {
    const { scope, cluster, step, part } = firstChoice(op);
    return [scope, cluster, step, part];
  };
  it('is from the item that failed', () => {
    expect(first(failed)).to.deep.equal(['step', '', 'save', 'save-1-read']);
  });
  it('is only what failed, where Operations it started did', () => {
    const child = { name: 'c', step: 'dump', template: 't', component: 'db', cluster: 'us', phase: 'Failed' as const };
    const op = operation({
      template,
      spec: { clusters: ['eu', 'us'] },
      workflows: [
        on('eu', 'succeeded', [ran('dump')]),
        on('us', 'failed', [ran('dump', 'failed')], { children: [child] }),
      ],
      status: { phase: 'Failed' },
    });
    expect(first(op)).to.deep.equal(['failed', 'us', 'dump', '']);
  });
  it('is everything, for a run that finished', () => {
    const op = operation({ template, steps: [ran('dump')], status: { phase: 'Succeeded' } });
    expect(first(op)).to.deep.equal(['all', '', 'dump', '']);
  });
});

describe('what may be picked', () => {
  it('is the steps that were reached, by their titles', () => {
    expect(stepsToRestart(failed, '')).to.deep.equal([
      { value: 'dump', label: 'Dump it' },
      { value: 'save', label: 'save' },
      { value: 'tell', label: 'tell' },
    ]);
    expect(stepsToRestart(operation({ template, steps: [ran('dump')] }), '')).to.have.length(1);
  });

  it('is an item of a loop, and the step of it where it has several', () => {
    expect(partsOf(failed, '', 'save')).to.deep.equal({
      label: 'Item',
      every: 'Every Item',
      parts: [
        { value: 'save-0-read', label: 'orders (item 0): Read' },
        { value: 'save-0-check', label: 'orders (item 0): Check' },
        { value: 'save-1-read', label: 'users (item 1): Read, failed' },
        { value: 'save-1-check', label: 'users (item 1): Check, skipped' },
      ],
    });
    expect(partsOf(failed, '', 'dump')).to.equal(undefined);
  });

  it('is a step of a group', () => {
    const op = operation({
      template: [{ ...template[1], forEach: undefined }],
      steps: [ran('save', 'failed', [ran('read'), ran('check', 'failed')])],
    });
    expect(partsOf(op, '', 'save')).to.deep.equal({
      label: 'Step in the Group',
      every: 'All of Them',
      parts: [
        { value: 'read', label: 'Read' },
        { value: 'check', label: 'Check, failed' },
      ],
    });
  });

  it('is a cluster, once a run in several is over', () => {
    const workflows = [on('eu', 'failed', []), on('us', 'succeeded', [])];
    const op = (phase: any) => operation({ spec: { clusters: ['eu', 'us'] }, workflows, status: { phase } });
    expect(clusterChoices(op('Failed'))).to.deep.equal(['eu', 'us']);
    expect(clusterChoices(op('Suspended'))).to.deep.equal([]);
    expect(clusterChoices(failed)).to.deep.equal([]);
  });
});

describe('a restart that was asked for', () => {
  const told = (attempts: any[]) =>
    text(
      markup(React.createElement(History, { op: { ...failed, status: { ...failed.status, attempts } } as Operation }))
    );

  it('names the item it was for as the steps do', () => {
    const at = { action: 'restart', by: 'niamh', startTime: '2026-12-23T10:05:00Z' };
    expect(told([{ ...at, step: 'save-1-read', only: true, cluster: 'eu' }])).to.contain(
      'just save: users, Read, in eu'
    );
    expect(told([{ ...at, step: 'dump' }])).to.contain('from Dump it');
    expect(told([{ ...at, step: 'gone-0' }])).to.contain('from gone-0');
  });

  it('is approved by somebody else only where the run needs approving', () => {
    expect(needsApproval(failed)).to.equal(false);
    const status = { ...failed.status, approval: { restartedBy: 'niamh' } };
    expect(needsApproval({ ...failed, status })).to.equal(false);
    expect(needsApproval({ ...failed, status: { ...status, approval: { needed: 1 } } })).to.equal(true);
    const spec = { ...status.template!.spec, approval: { before: 'dump' } };
    expect(needsApproval({ ...failed, status: { ...status, template: { ...status.template!, spec } } })).to.equal(true);
  });
});

it("KubeVela's word on a run is a sentence that leaves names as they are", () => {
  const says = (message?: string) => messageOf(operation({ status: { message } }));
  expect(says('failed in eu')).to.equal('Failed in eu');
  expect(says('db is not to be migrated')).to.equal('db is not to be migrated');
  expect(says()).to.equal('');
});

describe("KubeVela's word on a restart", () => {
  const says = (check: RestartCheck, op = failed) =>
    text(markup(React.createElement(Verdict, { op, check, sure: false, onSure: () => undefined })));

  it('stops one it refuses, and one that is not agreed to', () => {
    expect(mayGo(undefined, true)).to.equal(false);
    expect(mayGo({}, false)).to.equal(true);
    expect(mayGo({ refused: 'no' }, true)).to.equal(false);
    expect(mayGo({ needsForce: true }, false)).to.equal(false);
    expect(mayGo({ needsForce: true }, true)).to.equal(true);
  });

  const both = operation({
    template,
    spec: { clusters: ['eu', 'us'] },
    workflows: [on('eu', 'succeeded', [ran('dump')]), on('us', 'succeeded', [ran('dump')])],
    status: { phase: 'Succeeded' },
  });
  const unsafe = (step: string, cluster = 'eu') => ({ type: 'OperationStepNotRepeatable', cluster, step });
  const done = (cluster: string) => ({ type: 'OperationSucceeded', cluster });

  it('is told by step where the step can not run alone', () => {
    const alone = (step: string, message: string) => ({ type: 'OperationStepNotAlone', cluster: 'eu', step, message });
    expect(
      says({
        refused: 'x',
        causes: [
          alone('dump', 'dump has not finished'),
          alone('tell', 'tell was skipped when it failed'),
          { type: 'OperationStepNotAlone', cluster: 'eu', message: 'there is no step x' },
        ],
      })
    ).to.equal(
      "This step can't run alone:|Dump it has not finished|tell was skipped when it failed|There is no step x|Restart from it instead."
    );
  });

  it('is told by cluster and step where it needs force, with the box to go ahead', () => {
    expect(says({ needsForce: true, reason: 'x', causes: [done('eu'), unsafe('dump'), unsafe('check')] })).to.equal(
      'It has already succeeded.|These steps would run again, and are not marked safe to run twice:|Dump it|Check|Run Again Anyway'
    );
    const spread = [done('eu'), done('us'), unsafe('dump'), unsafe('dump', 'us'), unsafe('tell', 'us')];
    expect(says({ needsForce: true, causes: spread }, both)).to.equal(
      'It has already succeeded in|eu, us.|These steps would run again, and are not marked safe to run twice:|Dump it|tell (us)|Run Again Anyway'
    );
  });

  it("is KubeVela's sentence where it gives no causes, or one not known here", () => {
    expect(says({})).to.equal('');
    expect(says({ refused: 'you may not invoke rotate' })).to.equal('You may not invoke rotate');
    const reason = 'restarting operation a needs force: it has Succeeded';
    const told = 'Restarting operation a needs force: it has Succeeded|Run Again Anyway';
    expect(says({ needsForce: true, reason })).to.equal(told);
    expect(says({ needsForce: true, reason, causes: [done('eu'), { type: 'SomethingNew' }] })).to.equal(told);
  });
});
