import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { ShownLogs } from '../logs';
import { stepNamed, workflowState } from '../model';
import { clusterMessage } from '../restarts';
import { LoopItems, StepDetails, StepList } from '../steps';
import type { Operation, StepStatus, TemplateStep } from '../types';
import { markup, text } from '../../../utils/_test/render';

import { operation } from './operation';

const list = (op: Operation) => markup(React.createElement(StepList, { op, w: op.status.workflows![0] }));
const words = (op: Operation) => text(list(op));

const saves: TemplateStep = { name: 'save', type: 'dump', meta: { alias: 'Save each' }, forEach: { mode: 'DAG' } };

// looped is an Operation whose one step has run for items, each in the phase given.
const looped = (phases: Record<string, string | undefined>, more: Partial<StepStatus> = {}, template = saves) => {
  const labels = Object.keys(phases);
  const ran = labels.filter((l) => phases[l]);
  return operation({
    template: [template],
    steps: [
      {
        name: 'save',
        type: 'dump',
        phase: 'running',
        subSteps: ran.map((l) => ({ name: `save-${l}`, type: 'dump', phase: phases[l], message: `about ${l}` })),
        ...more,
      },
    ],
    loops: {
      local: {
        save: {
          mode: 'DAG',
          items: labels,
          labels,
          iterations: Object.fromEntries(ran.map((l) => [`save-${l}`, labels.indexOf(l)])),
        },
      },
    },
  });
};

describe("an Operation's steps", () => {
  it('show how each stands, and those not reached', () => {
    const op = operation({
      template: [
        { name: 'a', type: 'x', meta: { alias: 'Take a backup' } },
        { name: 'b', type: 'x', meta: { impact: 'Irreversible' } },
        { name: 'c', type: 'x', if: 'false' },
        { name: 'd', type: 'x' },
        { name: 'e', type: 'x' },
      ],
      steps: [
        { name: 'a', type: 'x', phase: 'succeeded' },
        { name: 'b', type: 'x', phase: 'running' },
        { name: 'c', type: 'x', phase: 'skipped' },
        { name: 'd', type: 'x', phase: 'failed', message: 'no such table' },
      ],
    });
    expect(words(op)).to.contain(
      'Take a backup|Succeeded|b|Irreversible|Running|c|Skipped|d|Failed|no such table|Step|d|·|Type|x|e|Not Started'
    );
  });

  it('say so before the template is read', () => {
    expect(words(operation({ workflows: [{ cluster: 'local', status: '', steps: [] }] }))).to.equal(
      'Its steps show here once it starts.'
    );
  });

  it('name what the run is held at', () => {
    const op = operation({
      template: [{ name: 'a', type: 'x' }],
      status: {
        approval: { waitingFor: [{ cluster: 'local', step: 'a' }], needed: 2, approvals: [{ by: 'oisin', time: '' }] },
      },
    });
    expect(words(op)).to.contain('a|Waiting for Approval|1|of|2|approvals given|: oisin');
    op.status.starting = [{ cluster: 'local', step: 'a' }];
    op.status.approval = undefined;
    op.status.phase = 'Running';
    expect(words(op)).to.contain('a|Running', 'KubeVela is still at it');
    expect(workflowState(op, { cluster: 'local', status: '', steps: [] }).label).to.equal('Running');
    expect(workflowState(op, { cluster: 'eu', status: '', steps: [] }).label).to.equal('Not Started');
    op.status.phase = 'Suspended';
    expect(words(op)).to.contain('a|Needs Checking');
    op.status.starting = [{ cluster: 'eu', step: 'a' }];
    expect(words(op)).to.contain('a|Not Started', 'another cluster is held, not this one');
  });

  it('say why a cluster was not run, once', () => {
    const op = operation({ status: { message: 'failed in eu' } });
    const down = { cluster: 'eu', status: 'failed', message: 'not run, since the cluster is disconnected', steps: [] };
    expect(clusterMessage(op, down)).to.equal('Not run, since the cluster is disconnected');
    expect(clusterMessage(op, { ...down, message: undefined })).to.equal('');
    op.status.message = down.message;
    expect(clusterMessage(op, down)).to.equal('', 'the page already says it for the Operation');
  });

  it('that run at once say what each waits for', () => {
    const template: TemplateStep[] = [
      { name: 'dbs', type: 'x', meta: { alias: 'Back up the databases' }, outputs: [{ name: 'list' }] },
      { name: 'files', type: 'x' },
      { name: 'upgrade', type: 'x', dependsOn: ['dbs', 'files'] },
      { name: 'each', type: 'x', forEach: { from: 'list' } },
    ];
    const steps = [
      { name: 'dbs', type: 'x', phase: 'running' },
      { name: 'files', type: 'x', phase: 'succeeded' },
    ];
    expect(words(operation({ template, steps, mode: 'DAG' }))).to.contain(
      'upgrade|Waits for|Back up the databases|Not Started|each|Loop|Waits for|Back up the databases ·|Items not known yet'
    );
    expect(words(operation({ template, steps }))).to.not.contain('Waits for', 'steps in order wait for the one before');
  });

  it('of a group sit under it, open while one of them runs', () => {
    const template: TemplateStep[] = [
      {
        name: 'g',
        type: 'step-group',
        subSteps: [
          { name: 'one', type: 'x' },
          { name: 'two', type: 'x' },
        ],
      },
    ];
    const at = (phase: string) =>
      words(
        operation({
          template,
          steps: [{ name: 'g', type: 'step-group', phase, subSteps: [{ name: 'one', type: 'x', phase }] }],
        })
      );
    expect(at('running')).to.equal('g|Group|2|steps|Running|one|Running|two|Not Started');
    expect(at('succeeded')).to.equal('g|Group|2|steps|Succeeded');
  });

  it('have the Operations they started under them, each a link', () => {
    const op = operation({
      template: [{ name: 'a', type: 'dispatch-operations' }],
      workflows: [
        {
          cluster: 'local',
          status: 'executing',
          steps: [{ name: 'a', type: 'dispatch-operations', phase: 'succeeded' }],
          children: [
            { name: 'dump-1', step: 'a', template: 'dump', component: 'db', cluster: 'local', phase: 'Succeeded' },
            {
              name: 'dump-2',
              step: 'a',
              template: 'dump',
              component: 'web',
              cluster: 'eu',
              phase: 'Failed',
              message: 'disk full',
            },
            { name: 'dump-3', step: 'b', template: 'dump', component: 'other', cluster: 'eu' },
          ],
        },
      ],
    });
    expect(words(op)).to.contain('dump|on|db|Succeeded|dump|on|web|in|eu|disk full|Failed').and.not.contain('other');
    expect(list(op)).to.contain('href="/applications/payments/operations/prod/dump-1"');
    op.appName = undefined;
    expect(list(op)).to.contain('href="/operations/prod/dump-1"');
  });
});

describe('a loop', () => {
  it('counts its items on its row, and shows first what needs looking at', () => {
    const op = looped({ a: 'succeeded', b: 'running', c: undefined, d: 'failed', e: 'skipped', f: 'succeeded' });
    expect(words(op)).to.contain('Save each|Loop|6|items|,|all at once|2|of|6|done|Running');
    const rows = words(op).split('done|Running|')[1];
    expect(rows).to.equal(
      'd|item| 3|Failed|b|item| 1|Running|c|item| 2|Not Started|e|item| 4|Skipped|2|succeeded|Show'.replace(/\| /g, '|')
    );
  });

  it('is closed once over', () => {
    expect(words(looped({ a: 'succeeded' }, { phase: 'succeeded' }))).to.equal(
      'Save each|Loop|1|item|,|all at once|1|of|1|done|Succeeded'
    );
  });

  it('is searched and shown ten at a time when it is long', () => {
    const phases = Object.fromEntries(
      Array.from({ length: 200 }, (_, i) => [`p${i}`, i < 150 ? 'succeeded' : i < 180 ? 'running' : undefined])
    );
    const html = list(looped(phases));
    expect(html).to.contain('Search Items');
    expect(text(html)).to.contain('p159|item|159').and.not.contain('p160|item');
    expect(text(html)).to.contain('20|more|running|Show 10 More').and.contain('10|more|not started|Show');
    expect(text(html)).to.contain('150|succeeded|Show');
    expect(list(looped({ a: 'running' }))).to.not.contain('Search Items');
  });

  it('says its items are not known before it starts', () => {
    const op = operation({ template: [saves], loops: { local: { save: { mode: 'DAG' } } } });
    expect(words(op)).to.equal('Save each|Loop|Items not known yet|Not Started');
  });

  it('has the message of its failure on top, and its passes numbered where its items are gone', () => {
    const op = looped({ '0': 'failed' }, { phase: 'failed', message: 'item 0 failed: disk full' });
    op.loops!.local.save = { mode: 'DAG', iterations: { 'save-0': 0 } };
    expect(words(op)).to.contain('item 0 failed: disk full|#0|item|0|Failed'.replace('#0', '#0'));
  });

  it('over a group opens each item to its own steps', () => {
    const template: TemplateStep = {
      name: 'save',
      type: 'step-group',
      forEach: { key: ['name'] },
      subSteps: [
        { name: 'dump', type: 'x', meta: { alias: 'Dump it' } },
        { name: 'check', type: 'x' },
      ],
    };
    const op = operation({
      template: [template],
      steps: [
        {
          name: 'save',
          type: 'step-group',
          phase: 'running',
          subSteps: [
            { name: 'save-orders-dump', type: 'x', phase: 'succeeded' },
            { name: 'save-orders-check', type: 'x', phase: 'running' },
          ],
        },
      ],
      loops: {
        local: {
          save: {
            mode: 'StepByStep',
            items: [{ name: 'orders' }, { name: 'users' }],
            labels: ['orders', 'users'],
            iterations: { 'save-orders-dump': 0, 'save-orders-check': 0 },
          },
        },
      },
    });
    expect(words(op)).to.contain('one at a time');
    expect(words(op)).to.contain('orders|item|0|Running|Dump it|Succeeded|check|Running|users|item|1|Not Started');
  });

  it('shows the Operations a pass started under its item', () => {
    const op = looped({ a: 'running', b: 'running' });
    op.status.workflows![0].children = [
      { name: 'dump-b', step: 'save-b', template: 'dump', component: 'db', cluster: 'local', phase: 'Running' },
    ];
    expect(words(op)).to.contain('b|item|1|Running|dump|on|db|Running');
    expect(words(op)).to.contain('a|item|0|Running|b|item');
  });
});

describe("a step's details", () => {
  it('are found by name as they are listed, for the graph to show the same', () => {
    const op = looped(
      { a: 'failed', b: undefined },
      {},
      { ...saves, meta: { alias: 'Save each', description: 'Copies it' } }
    );
    const w = op.status.workflows![0];
    const pass = stepNamed(op, w, 'save-a')!;
    const details = text(markup(React.createElement(StepDetails, { op, w, step: pass })));
    expect(details).to.equal('Copies it|about a|Step|save-a|·|Type|dump');
    expect(stepNamed(op, w, 'save-b')).to.contain({ name: 'save-b' }).and.not.have.property('phase');
    expect(stepNamed(op, w, 'gone')).to.equal(undefined);
    const items = markup(
      React.createElement(LoopItems, {
        op,
        w,
        step: stepNamed(op, w, 'save')!,
        template: op.status.template!.spec.workflow.steps[0],
      })
    );
    expect(list(op)).to.contain(items);
  });

  it('show why it was skipped, and each attempt', () => {
    const op = operation({
      template: [{ name: 'a', type: 'x', if: 'params.full' }],
      steps: [
        {
          name: 'a',
          type: 'x',
          phase: 'succeeded',
          attempts: [
            { attemptNumber: 1, phase: 'failed', startTime: '2026-12-23T10:00:00Z' },
            { attemptNumber: 2, phase: 'succeeded', startTime: '2026-12-23T10:05:00Z' },
          ],
        },
      ],
    });
    const w = op.status.workflows![0];
    const details = text(markup(React.createElement(StepDetails, { op, w, step: stepNamed(op, w, 'a')! })));
    expect(details).to.match(/Runs only if\|params.full.*Attempt\|2\|.*Succeeded\|Attempt\|1\|.*Failed$/);
  });
});

describe('the logs of a step', () => {
  const step = (name: string): StepStatus => ({ name, type: 'dump', phase: 'succeeded' });
  const op = operation({
    template: [{ name: 'dump', type: 'dump' }, { name: 'tell', type: 'notification' }],
    steps: [step('dump'), step('tell')],
  });
  const details = (name: string, logged?: Record<string, string[]>) =>
    markup(
      React.createElement(StepDetails, { op: { ...op, logged }, w: op.status.workflows![0], step: step(name) as any })
    );
  const shown = (logs: any) => markup(React.createElement(ShownLogs, { logs }));

  it('are offered where the step has any in that cluster', () => {
    expect(details('dump', { local: ['dump'] })).to.contain('data-action="logs"');
    expect(details('tell', { local: ['dump'] })).not.to.contain('data-action="logs"');
    expect(details('dump', { elsewhere: ['dump'] })).not.to.contain('data-action="logs"');
    expect(details('dump')).not.to.contain('data-action="logs"');
  });
  it('say which container each is of, and why one could not be read', () => {
    const got = text(
      shown({
        containers: [
          { pod: 'dump-1', container: 'main', cluster: 'eu', lines: ['took 4s'] },
          { pod: 'dump-0', lines: [], unread: 'niamh may not read it' },
          { pod: 'dump-2', lines: [] },
        ],
      })
    );
    expect(got).to.contain('dump-1 · main · eu');
    expect(got).to.contain('took 4s');
    expect(got).to.contain('niamh may not read it');
    expect(got.match(/Nothing logged/g)).to.have.length(1);
  });
  it('link to a web address only', () => {
    expect(shown({ containers: [], url: 'https://logs.example.com/1' })).to.contain('href="https://logs.example.com/1"');
    expect(shown({ containers: [], url: 'javascript:alert(1)' })).not.to.contain('href');
  });
});
