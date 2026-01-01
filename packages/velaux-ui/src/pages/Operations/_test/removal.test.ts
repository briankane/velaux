import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import { History, OperationView } from '../detail';
import { holding } from '../held';
import { Listed } from '../listed';
import { notDone, operationLink, targetWent } from '../model';
import { Skipping } from '../skip';
import type { Operation } from '../types';
import { operation } from './operation';

const none = () => undefined;
const acts = { ask: async () => true };
const template = [
  { name: 'export', type: 'x', meta: { alias: 'Export the data' } },
  { name: 'remove', type: 'remove-target', meta: { alias: 'Remove the Tenant' } },
  { name: 'tell', type: 'x' },
];
const steps = (...phases: string[]) => template.map((s, i) => ({ name: s.name, type: s.type, phase: phases[i] }));

const removal = (status: Partial<Operation['status']> = {}, phases = ['failed', 'skipped', 'skipped']) => {
  const op = operation({
    template,
    steps: steps(...phases),
    env: '',
    appName: undefined,
    targetAlias: 'Acme',
    may: ['restart', 'skip'],
    status: { phase: 'Failed', message: 'the bucket is full', ...status },
  });
  op.metadata = { ...op.metadata, name: 'remove-acme-1', namespace: 'vela-system' };
  op.spec = { ...op.spec, template: 'offboard', target: { kind: 'Tenant', name: 'acme' }, removal: { uid: 'u' } };
  return op;
};
const migration = (rest: Partial<Operation> = {}) => {
  const op = operation({
    template,
    steps: steps('failed'),
    may: ['restart', 'skip'],
    ...rest,
    status: { phase: 'Failed', ...rest.status },
  } as any);
  op.spec.migration = { from: 'aws/bucket', to: 'gcp/bucket', revision: 'v2' };
  return op;
};
const skipped = { by: 'niamh', time: '2026-12-23T13:59:00Z' };

const card = (op: Operation) => {
  const Held = holding(op);
  return Held ? markup(React.createElement(Held, { op, acts, onRestart: none, onSkip: none, onDue: none })) : '';
};
const view = (op: Operation) =>
  text(markup(React.createElement(OperationView, { op, acts, onRestart: none, onSkip: none, onDue: none })));
const buttons = (html: string) => Array.from(html.matchAll(/data-action="(\w+)"/g)).map((m) => m[1]);
const skipping = (op: Operation) => text(markup(React.createElement(Skipping, { op, sure: false, onSure: none })));

describe('the Operation that removes a Tenant', () => {
  it('is in no environment, at an address of its own', () => {
    expect(operationLink(removal(), 'remove-acme-1')).to.equal('/operations/-/remove-acme-1');
    const page = view(removal());
    expect(page).to.contain('Tenant|Acme').and.contain('because the Tenant was deleted');
    expect(page).not.to.contain('Environment').and.not.contain('Target');
    const project = removal();
    project.spec.target = { kind: 'Project', name: 'shop', tenant: 'acme' };
    project.targetAlias = undefined;
    expect(view(project)).to.contain('Project|shop|Tenant|acme');
  });

  it('says of an addon what is true of one', () => {
    const op = removal();
    op.spec.target = { kind: 'Addon', name: 'kafka' };
    op.targetAlias = undefined;
    expect(view(op)).to.contain('Addon|kafka').and.contain('because the addon was disabled');
    expect(text(card(op)))
      .to.contain('kafka|has not been removed')
      .and.contain('Nothing it installed has been taken down.|It goes once this Operation succeeds or is skipped.')
      .and.not.contain('People can still use it');
  });

  it('is listed with what it removes, and no environment to filter by', () => {
    const listed = { operations: [removal({ skipped })], unreadable: [] };
    const html = text(markup(React.createElement(Listed, { listed, showApplication: true, empty: '' })));
    expect(html).to.contain('remove-acme-1|-|Acme|Tenant|-|local|Failed|Hook Skipped');
  });

  it('says nothing was taken down where it failed or was cancelled before that', () => {
    (['Failed', 'Cancelled'] as const).forEach((phase) => {
      const html = card(removal({ phase }));
      expect(text(html)).to.contain(
        'Acme|has not been removed|The bucket is full|Nothing of|Acme|has been taken down.'
      );
      expect(buttons(html)).to.deep.equal(['restart', 'skip']);
    });
    expect(buttons(card({ ...removal(), may: [] }))).to.deep.equal([]);
  });

  it('has not let it go while its step waits for approval, nor where nobody approved it', () => {
    const at = removal({}, ['succeeded', 'running', '']);
    const w = at.status.workflows![0];
    const approval = { waitingFor: [{ cluster: w.cluster, step: w.steps[1].name }] };
    const held = { ...at, status: { ...at.status, approval } };
    expect([targetWent(at), targetWent(held)]).to.deep.equal([true, false]);
  });

  it('does not say so once the Tenant has gone', () => {
    const op = removal({}, ['succeeded', 'succeeded', 'failed']);
    expect(targetWent(op)).to.equal(true);
    expect(text(card(op)))
      .to.contain('was removed, but a step after it failed')
      .and.not.contain('Nothing of');
    expect(card(removal({ phase: 'Cancelled' }, ['succeeded', 'succeeded', 'pending']))).to.equal('');
    expect([targetWent(removal()), targetWent(removal({}, ['succeeded', 'pending', '']))]).to.deep.equal([
      false,
      false,
    ]);
  });
});

describe('skipping an Operation', () => {
  it('names the steps that are left out', () => {
    expect(notDone(removal())).to.deep.equal(['Export the data', 'tell']);
    expect(notDone(removal({}, ['succeeded', 'failed', '']))).to.deep.equal(['tell']);
    expect(skipping(removal())).to.contain(
      'Acme|is removed now|, without the steps that have not succeeded:|Export the data|tell|'
    );
    expect(skipping(removal())).to.contain("can't be restarted").and.contain('Remove|Acme|Without Them');
    expect(skipping(removal({}, ['succeeded', 'failed', 'succeeded'])))
      .to.contain('Without It')
      .and.not.contain('steps');
  });

  it('leaves out a step its own condition did, but not one a failure stopped', () => {
    const op = removal({}, ['skipped', 'skipped', 'failed']);
    op.status.template!.spec.workflow.steps = [{ ...template[0], if: 'false' }, ...template.slice(1)];
    expect(notDone(op)).to.deep.equal(['tell']);
    const stopped = removal();
    stopped.status.template!.spec.workflow.steps = [...template.slice(0, 2), { ...template[2], if: 'x' }];
    expect(notDone(stopped)).to.deep.equal(['Export the data', 'tell']);
  });

  it('does not name the change itself among them', () => {
    const op = migration();
    op.status.template!.spec.workflow.steps = [template[0], { name: 'switch', type: 'migrate-component' }];
    expect(notDone(op)).to.deep.equal(['Export the data']);
  });

  it('says a migration has moved already where a later step failed', () => {
    const op = migration();
    op.status.workflows![0].steps.push({ name: 'switch', type: 'migrate-component', phase: 'succeeded' });
    expect(text(card(op)))
      .to.contain('moved, but a step after it failed in|local')
      .and.contain('It runs as|gcp/bucket');
    expect(text(card(op))).not.to.contain('still runs as');
    expect(skipping(op)).to.contain('db|stays on|gcp/bucket|, without the steps').and.not.contain('now');
  });

  it('names the clusters where a step is left out of only some', () => {
    const op = migration();
    op.spec.clusters = ['eu', 'us'];
    op.status.workflows = [
      { cluster: 'eu', status: 'succeeded', steps: steps('succeeded', 'succeeded', 'succeeded') },
      { cluster: 'us', status: 'failed', steps: steps('failed') },
    ];
    expect(notDone(op)).to.deep.equal(['Export the data (us)', 'tell (us)']);
  });

  it('is offered for a failed or cancelled migration that something waits for', () => {
    expect(buttons(card(migration()))).to.deep.equal(['restart', 'skip']);
    expect(buttons(card(migration({ status: { phase: 'Cancelled' } })))).to.deep.equal(['restart', 'skip']);
    expect(card(migration({ dropped: true, status: { phase: 'Cancelled' } }))).to.equal('');
    expect(skipping(migration()))
      .to.contain('db|moves to|gcp/bucket|now')
      .and.contain('left for you to do')
      .and.contain('Migrate Without Them');
  });

  it('is kept on the page, with who did it', () => {
    const op = removal({ skipped });
    expect(text(card(op)))
      .to.contain('Skipped by|niamh')
      .and.contain('Acme|was removed without this Operation.');
    expect(buttons(card(op))).to.deep.equal([]);
    expect(view(op)).to.contain('Failed|Hook Skipped').and.contain('niamh|skipped it');
    expect(text(card(migration({ status: { skipped } })))).to.contain('db|moved to|gcp/bucket|without this Operation.');
  });

  it('is said once in the history, and is the timeout’s where nobody did it', () => {
    const history = (op: Operation) => text(markup(React.createElement(History, { op })));
    const attempts = [{ action: 'skip' as const, by: 'niamh', startTime: skipped.time }];
    expect(history(removal({ skipped, attempts })).split('skipped it')).to.have.length(2);
    expect(history(removal({ skipped, attempts: [{ ...attempts[0], refused: 'no' }] })))
      .to.contain('niamh|skipped it')
      .and.contain('asked to skip it');
    const late = removal({ skipped: { time: skipped.time } });
    expect(history(late)).to.contain('KubeVela|skipped it|because it ran past its timeout');
    expect(text(card(late))).to.contain('Skipped After Its Timeout');
  });
});
